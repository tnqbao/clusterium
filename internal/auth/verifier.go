package auth

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	defaultAudience            = "clusterium"
	cacheTTL                   = 5 * time.Minute
	httpTimeout                = 10 * time.Second
	maxResponseBytes           = 1 << 20 // 1 MiB
	maxJWKSKeys                = 64
	minRSAKeyBits              = 2048
	maxRSAKeyBits              = 8192
	maxTokenBytes              = 32 << 10
	maxIdentityBytes           = 1024
	maxConcurrentVerifications = 64
)

// Verifier validates Kubernetes ServiceAccount JWTs against the API server's
// OIDC discovery and JWKS endpoints and enforces live Pod/node/SA binding.
type Verifier struct {
	client         *http.Client
	apiURL         string
	namespace      string
	serviceAccount string
	bind           func(podName, uid, node, sa string) bool
	now            func() time.Time
	verifySlots    chan struct{}
	refresh        chan struct{}

	mu        sync.RWMutex
	issuer    string
	keys      map[string]*rsa.PublicKey
	expiresAt time.Time
}

// New creates a Verifier using a preconfigured HTTP client (such as from
// rest.HTTPClientFor) pointing at the fixed Kubernetes apiURL.
func New(client *http.Client, apiURL, namespace, serviceAccount string, bind func(podName, uid, node, sa string) bool) *Verifier {
	if client == nil {
		client = &http.Client{Timeout: httpTimeout}
	}
	// Kubernetes credentials must never follow redirects to another endpoint.
	fixedClient := *client
	fixedClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &Verifier{
		client:         &fixedClient,
		verifySlots:    make(chan struct{}, maxConcurrentVerifications),
		refresh:        make(chan struct{}, 1),
		apiURL:         strings.TrimRight(strings.TrimSpace(apiURL), "/"),
		namespace:      namespace,
		serviceAccount: serviceAccount,
		bind:           bind,
		now:            time.Now,
	}
}

type oidcConfig struct {
	Issuer string `json:"issuer"`
}

type jwkSet struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type k8sClaims struct {
	jwt.RegisteredClaims
	KubernetesIO struct {
		Namespace string `json:"namespace"`
		Pod       struct {
			Name string `json:"name"`
			UID  string `json:"uid"`
		} `json:"pod"`
		ServiceAccount struct {
			Name string `json:"name"`
			UID  string `json:"uid"`
		} `json:"serviceaccount"`
		Node struct {
			Name string `json:"name"`
			UID  string `json:"uid"`
		} `json:"node"`
	} `json:"kubernetes.io"`
}

// Verify validates the JWT signature, standard claims, Kubernetes claims, and
// live Pod UID, node, and ServiceAccount binding. It fails closed on any error.
func (v *Verifier) Verify(ctx context.Context, token, node, agentID string) error {
	_, err := v.Authorize(ctx, token, node, agentID)
	return err
}

// Authorize returns a local guard over already verified claims. It performs no
// network work when checked again after a queued batch acquires admission.
func (v *Verifier) Authorize(ctx context.Context, token, node, agentID string) (func() bool, error) {
	if err := v.validateVerifyInputs(ctx, token, node, agentID); err != nil {
		return nil, err
	}

	select {
	case v.verifySlots <- struct{}{}:
		defer func() { <-v.verifySlots }()
	default:
		return nil, withReason("capacity", errors.New("auth: verification capacity exceeded"))
	}
	issuer, keys, err := v.getMetadata(ctx)
	if err != nil {
		return nil, err
	}

	claims, err := v.parseToken(token, issuer, keys)
	if err != nil {
		return nil, err
	}

	if err := v.validateBinding(claims, node, agentID); err != nil {
		return nil, err
	}
	pod := claims.KubernetesIO.Pod
	sa := claims.KubernetesIO.ServiceAccount.Name
	expiry := claims.ExpiresAt.Time
	return func() bool {
		return v.now().Before(expiry) && v.bind(pod.Name, pod.UID, node, sa)
	}, nil
}

// FailureReason returns a safe, fixed allowlisted classification label for an
// error returned by Verify. It returns "" for a nil error and "unknown" for
// unclassified errors.
func FailureReason(err error) string {
	if err == nil {
		return ""
	}
	var re *reasonError
	if errors.As(err, &re) && re.reason != "" {
		return re.reason
	}
	return "unknown"
}

type reasonError struct {
	reason string
	err    error
}

func (e *reasonError) Error() string {
	if e.err == nil {
		return e.reason
	}
	return e.err.Error()
}

func (e *reasonError) Unwrap() error {
	return e.err
}

func withReason(reason string, err error) error {
	if err == nil {
		return nil
	}
	return &reasonError{reason: reason, err: err}
}

func (v *Verifier) validateVerifyInputs(ctx context.Context, token, node, agentID string) error {
	if v == nil || v.apiURL == "" || v.namespace == "" || v.serviceAccount == "" || v.bind == nil {
		return withReason("verifier_not_configured", errors.New("auth: verifier not configured"))
	}
	if ctx == nil {
		return withReason("nil_context", errors.New("auth: nil context"))
	}
	if err := ctx.Err(); err != nil {
		return withReason("context_canceled", err)
	}
	if token == "" || node == "" || agentID == "" {
		return withReason("missing_input", errors.New("auth: missing token, node, or agentID"))
	}
	if len(token) > maxTokenBytes || len(node) > maxIdentityBytes || len(agentID) > maxIdentityBytes {
		return withReason("input_size", errors.New("auth: verification input exceeds limit"))
	}
	return nil
}

func (v *Verifier) parseToken(token, issuer string, keys map[string]*rsa.PublicKey) (*k8sClaims, error) {
	expectedSubject := "system:serviceaccount:" + v.namespace + ":" + v.serviceAccount
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithAudience(defaultAudience),
		jwt.WithSubject(expectedSubject),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(v.now),
	)

	var claims k8sClaims
	parsed, err := parser.ParseWithClaims(token, &claims, func(t *jwt.Token) (any, error) {
		return resolveRS256Key(t, keys)
	})
	if err != nil {
		return nil, withReason(classifyTokenError(err), fmt.Errorf("auth: invalid token: %w", err))
	}
	if !parsed.Valid {
		return nil, withReason("malformed", errors.New("auth: invalid token"))
	}
	return &claims, nil
}

func classifyTokenError(err error) string {
	var re *reasonError
	if errors.As(err, &re) && re.reason != "" {
		return re.reason
	}
	switch {
	case errors.Is(err, jwt.ErrTokenSignatureInvalid):
		return "signature"
	case errors.Is(err, jwt.ErrTokenInvalidIssuer):
		return "issuer"
	case errors.Is(err, jwt.ErrTokenInvalidAudience):
		return "audience"
	case errors.Is(err, jwt.ErrTokenExpired):
		return "expired"
	case errors.Is(err, jwt.ErrTokenNotValidYet), errors.Is(err, jwt.ErrTokenUsedBeforeIssued):
		return "not_valid_yet"
	case errors.Is(err, jwt.ErrTokenInvalidSubject):
		return "subject"
	default:
		return "malformed"
	}
}

func resolveRS256Key(t *jwt.Token, keys map[string]*rsa.PublicKey) (*rsa.PublicKey, error) {
	if t.Method.Alg() != jwt.SigningMethodRS256.Alg() {
		return nil, withReason("bad_key", errors.New("auth: unexpected signing algorithm"))
	}
	kid, ok := t.Header["kid"].(string)
	if !ok || kid == "" {
		return nil, withReason("bad_key", errors.New("auth: missing kid header"))
	}
	key, ok := keys[kid]
	if !ok {
		return nil, withReason("bad_key", errors.New("auth: unknown key id"))
	}
	return key, nil
}

func (v *Verifier) validateBinding(claims *k8sClaims, node, agentID string) error {
	if claims.KubernetesIO.Namespace != v.namespace {
		return withReason("binding_namespace", errors.New("auth: namespace claim mismatch"))
	}
	if claims.KubernetesIO.ServiceAccount.Name != v.serviceAccount {
		return withReason("binding_sa", errors.New("auth: serviceaccount claim mismatch"))
	}
	if claims.KubernetesIO.Pod.Name == "" || claims.KubernetesIO.Pod.UID != agentID {
		return withReason("binding_pod_uid", errors.New("auth: pod uid claim mismatch"))
	}
	if claims.KubernetesIO.Node.Name != "" && claims.KubernetesIO.Node.Name != node {
		return withReason("binding_node", errors.New("auth: node name claim mismatch"))
	}
	if !v.bind(claims.KubernetesIO.Pod.Name, claims.KubernetesIO.Pod.UID, node, claims.KubernetesIO.ServiceAccount.Name) {
		return withReason("binding_live", errors.New("auth: live pod binding rejected"))
	}
	return nil
}

func (v *Verifier) cachedMetadata(now time.Time) (string, map[string]*rsa.PublicKey, bool) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.issuer, v.keys, v.issuer != "" && len(v.keys) > 0 && now.Before(v.expiresAt)
}

func (v *Verifier) getMetadata(ctx context.Context) (string, map[string]*rsa.PublicKey, error) {
	if issuer, keys, ok := v.cachedMetadata(v.now()); ok {
		return issuer, keys, nil
	}
	// Only one refresh performs network I/O; canceled callers do not wait
	// behind an uninterruptible mutex. Verify bounds the number of waiters.
	select {
	case v.refresh <- struct{}{}:
		defer func() { <-v.refresh }()
	case <-ctx.Done():
		return "", nil, withReason("context_canceled", ctx.Err())
	}
	if err := ctx.Err(); err != nil {
		return "", nil, withReason("context_canceled", err)
	}
	if issuer, keys, ok := v.cachedMetadata(v.now()); ok {
		return issuer, keys, nil
	}
	issuer, keys, err := v.fetchMetadata(ctx)
	if err != nil {
		return "", nil, err
	}
	v.mu.Lock()
	v.issuer = issuer
	v.keys = keys
	v.expiresAt = v.now().Add(cacheTTL)
	v.mu.Unlock()
	return issuer, keys, nil
}

func (v *Verifier) fetchMetadata(ctx context.Context) (string, map[string]*rsa.PublicKey, error) {
	baseURL, err := validateAPIBaseURL(v.apiURL)
	if err != nil {
		return "", nil, withReason("metadata_request", err)
	}

	var cfg oidcConfig
	if err := v.fetchJSON(ctx, endpointURL(baseURL, "/.well-known/openid-configuration"), "application/json", "metadata_oidc_http", &cfg); err != nil {
		return "", nil, err
	}
	if cfg.Issuer == "" {
		return "", nil, withReason("metadata_parse", errors.New("auth: empty issuer in openid-configuration"))
	}

	var jwks jwkSet
	if err := v.fetchJSON(ctx, endpointURL(baseURL, "/openid/v1/jwks"), "application/jwk-set+json, application/json", "metadata_jwks_http", &jwks); err != nil {
		return "", nil, err
	}

	keys, err := parseJWKS(jwks)
	if err != nil {
		return "", nil, withReason("metadata_parse", err)
	}
	return cfg.Issuer, keys, nil
}

func validateAPIBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("auth: invalid apiURL")
	}
	return u, nil
}

func endpointURL(base *url.URL, suffix string) string {
	u := *base
	u.Path = strings.TrimRight(base.Path, "/") + suffix
	u.RawPath = ""
	return u.String()
}

func parseJWKS(jwks jwkSet) (map[string]*rsa.PublicKey, error) {
	if len(jwks.Keys) > maxJWKSKeys {
		return nil, errors.New("auth: jwks key count exceeds limit")
	}

	keys := make(map[string]*rsa.PublicKey, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if !isEligibleRS256JWK(k) {
			continue
		}
		if len(k.Kid) > maxIdentityBytes {
			return nil, errors.New("auth: jwk kid exceeds limit")
		}
		if _, exists := keys[k.Kid]; exists {
			return nil, errors.New("auth: duplicate jwk key id")
		}
		pub, err := parseRSAJWK(k)
		if err != nil {
			return nil, err
		}
		keys[k.Kid] = pub
	}
	if len(keys) == 0 {
		return nil, errors.New("auth: no valid RS256 keys in jwks")
	}
	return keys, nil
}

func isEligibleRS256JWK(k jwkKey) bool {
	if k.Kty != "RSA" || k.Kid == "" {
		return false
	}
	if k.Use != "" && k.Use != "sig" {
		return false
	}
	return k.Alg == "" || k.Alg == jwt.SigningMethodRS256.Alg()
}

func (v *Verifier) fetchJSON(ctx context.Context, targetURL, accept, httpReasonPrefix string, dst any) error {
	reqCtx, cancel := context.WithTimeout(ctx, httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return withReason("metadata_request", fmt.Errorf("auth: build request: %w", err))
	}
	req.Header.Set("Accept", accept)

	resp, err := v.client.Do(req)
	if err != nil {
		return withReason("metadata_network", fmt.Errorf("auth: request %s: %w", targetURL, err))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		reason := httpReasonPrefix
		if resp.StatusCode > 0 {
			reason = fmt.Sprintf("%s_%d", httpReasonPrefix, resp.StatusCode)
		}
		return withReason(reason, fmt.Errorf("auth: unexpected status %d from %s", resp.StatusCode, targetURL))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return withReason("metadata_network", fmt.Errorf("auth: read response from %s: %w", targetURL, err))
	}
	if len(body) > maxResponseBytes {
		return withReason("metadata_parse", fmt.Errorf("auth: response from %s exceeds limit", targetURL))
	}

	if err := json.Unmarshal(body, dst); err != nil {
		return withReason("metadata_parse", fmt.Errorf("auth: decode response from %s: %w", targetURL, err))
	}
	return nil
}

func parseRSAJWK(k jwkKey) (*rsa.PublicKey, error) {
	if len(k.N) > base64.RawURLEncoding.EncodedLen(maxRSAKeyBits/8) {
		return nil, errors.New("auth: rsa key size exceeds maximum")
	}
	nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
	if err != nil || len(nBytes) == 0 {
		return nil, errors.New("auth: invalid jwk modulus")
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
	if err != nil || len(eBytes) == 0 || len(eBytes) > 8 {
		return nil, errors.New("auth: invalid jwk exponent")
	}

	n := new(big.Int).SetBytes(nBytes)
	if n.BitLen() < minRSAKeyBits || n.BitLen() > maxRSAKeyBits || n.Bit(0) == 0 {
		return nil, errors.New("auth: invalid rsa key size or modulus")
	}
	eBig := new(big.Int).SetBytes(eBytes)
	if !eBig.IsInt64() {
		return nil, errors.New("auth: invalid jwk exponent")
	}
	exponent := eBig.Int64()
	if exponent < 3 || exponent > 1<<31-1 || exponent%2 == 0 {
		return nil, errors.New("auth: invalid jwk exponent")
	}
	return &rsa.PublicKey{N: n, E: int(exponent)}, nil
}
