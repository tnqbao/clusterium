package main

import (
	"context"
	"crypto/rsa"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	accessMaxJWT       = 8 << 10
	accessMaxJWKS      = 64 << 10
	accessMaxKeys      = 8
	accessCacheTTL     = 5 * time.Minute
	accessRefreshDelay = 15 * time.Second
)

type accessVerifier struct {
	issuer, audience string
	client           *http.Client
	now              func() time.Time

	mu                  sync.Mutex
	keys                map[string]*rsa.PublicKey
	expires, retryAfter time.Time
}

func newAccess(mode string, origin *url.URL, login, issuer, audience string, now func() time.Time) (*accessVerifier, error) {
	if (mode == "" || mode == "tailscale") && issuer == "" && audience == "" {
		return nil, nil
	}
	team := strings.TrimSuffix(strings.TrimPrefix(issuer, "https://"), ".cloudflareaccess.com")
	owner, err := mail.ParseAddress(login)
	if mode != "cloudflare" || origin.Scheme != "https" || origin.Host == "" || origin.String() != "https://"+origin.Host ||
		err != nil || owner.Address != login || len(login) > 254 ||
		len(validation.IsDNS1123Label(team)) != 0 || issuer != "https://"+team+".cloudflareaccess.com" || len(audience) != 64 {
		return nil, errors.New("invalid private console authentication configuration")
	}
	if _, err := hex.DecodeString(audience); err != nil {
		return nil, errors.New("invalid Cloudflare Access application audience")
	}
	roots, err := accessRoots()
	if err != nil {
		return nil, err
	}
	// Dedicated transport: never send Kubernetes bearer tokens, proxy credentials,
	// request cookies or identity headers to the public signing-key endpoint.
	client := &http.Client{
		Timeout:       3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			DisableKeepAlives: true, DisableCompression: true,
			MaxConnsPerHost: 1, MaxResponseHeaderBytes: 16 << 10,
		},
	}
	return &accessVerifier{issuer: issuer, audience: audience, now: now, client: client}, nil
}

func (c *console) authorized(r *http.Request) bool {
	if c.web != nil {
		return c.web.authorized(r, c.now())
	}
	if c.access != nil {
		headers := r.Header.Values("Cf-Access-Jwt-Assertion")
		return len(headers) == 1 && c.access.verify(r.Context(), headers[0], c.login)
	}
	// A connector must never point to a Tailscale listener. Reject obvious
	// mismatches too, rather than trusting a forwarded Tailnet login header.
	if len(r.Header.Values("Cf-Access-Jwt-Assertion")) != 0 || len(r.Header.Values("Cf-Ray")) != 0 || len(r.Header.Values("Cf-Connecting-IP")) != 0 {
		return false
	}
	logins := r.Header.Values("Tailscale-User-Login")
	return len(logins) == 1 && logins[0] == c.login
}

type accessClaims struct {
	jwt.RegisteredClaims
	Type  string `json:"type"`
	Email string `json:"email"`
}

func (v *accessVerifier) verify(ctx context.Context, raw, login string) bool {
	if len(raw) == 0 || len(raw) > accessMaxJWT || strings.ContainsAny(raw, " ,\r\n\t") {
		return false
	}
	var claims accessClaims
	token, err := jwt.ParseWithClaims(raw, &claims, func(token *jwt.Token) (any, error) {
		kid, ok := token.Header["kid"].(string)
		if !ok || kid == "" || len(kid) > 128 || token.Method != jwt.SigningMethodRS256 || token.Header["crit"] != nil {
			return nil, errors.New("invalid Access JWT header")
		}
		return v.key(ctx, kid)
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithStrictDecoding(),
		jwt.WithIssuer(v.issuer), jwt.WithAudience(v.audience), jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(), jwt.WithTimeFunc(v.now))
	return err == nil && token.Valid && claims.IssuedAt != nil && len(claims.Audience) == 1 &&
		claims.Type == "app" && claims.Subject != "" && claims.Email == login && ctx.Err() == nil
}

// Only admitted requests may wait here. Coalesce key rotation and cap refreshes
// on unknown kid values. Never reuse an expired key set, even during an outage.
func (v *accessVerifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := v.now()
	if key := v.keys[kid]; key != nil && now.Before(v.expires) {
		return key, nil
	}
	if now.Before(v.retryAfter) {
		return nil, errors.New("Access signing key unavailable")
	}
	v.retryAfter = now.Add(accessRefreshDelay)
	keys, err := v.fetchKeys(ctx)
	if err != nil {
		return nil, err
	}
	v.keys = keys
	v.expires = now.Add(accessCacheTTL)
	if key := v.keys[kid]; key != nil {
		return key, nil
	}
	return nil, errors.New("unknown Access signing key")
}

func (v *accessVerifier) fetchKeys(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.issuer+"/cdn-cgi/access/certs", nil)
	if err != nil {
		return nil, err
	}
	res, err := v.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("Access signing keys unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, accessMaxJWKS+1))
	if err != nil || len(raw) > accessMaxJWKS {
		return nil, errors.New("invalid Access signing key response")
	}
	return parseAccessKeys(raw)
}

func parseAccessKeys(raw []byte) (map[string]*rsa.PublicKey, error) {
	var document struct {
		Keys []struct{ Kid, Kty, Alg, Use, E, N string }
	}
	if json.Unmarshal(raw, &document) != nil || len(document.Keys) == 0 || len(document.Keys) > accessMaxKeys {
		return nil, errors.New("invalid Access key set")
	}
	keys := make(map[string]*rsa.PublicKey, len(document.Keys))
	for _, jwk := range document.Keys {
		if jwk.Kid == "" || len(jwk.Kid) > 128 || keys[jwk.Kid] != nil || jwk.Kty != "RSA" || jwk.Alg != "RS256" || jwk.Use != "sig" || jwk.E != "AQAB" || len(jwk.N) > 683 {
			return nil, errors.New("invalid Access signing key")
		}
		raw, err := base64.RawURLEncoding.Strict().DecodeString(jwk.N)
		n := new(big.Int).SetBytes(raw)
		if err != nil || n.BitLen() < 2048 || n.BitLen() > 4096 || n.Bit(0) == 0 {
			return nil, errors.New("invalid Access RSA modulus")
		}
		keys[jwk.Kid] = &rsa.PublicKey{N: n, E: 65537}
	}
	return keys, nil
}
