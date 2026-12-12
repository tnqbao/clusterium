package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func mustGenerateKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	return key
}

func jwkFromPublicKey(kid string, pub *rsa.PublicKey) jwkKey {
	return jwkKey{
		Kty: "RSA",
		Use: "sig",
		Alg: "RS256",
		Kid: kid,
		N:   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func signToken(t *testing.T, key *rsa.PrivateKey, kid string, claims k8sClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	if kid != "" {
		tok.Header["kid"] = kid
	}
	signed, err := tok.SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func validClaims(now time.Time) k8sClaims {
	var c k8sClaims
	c.Issuer = "https://kubernetes.default.svc"
	c.Subject = "system:serviceaccount:clusterium-system:clusterium-agent"
	c.Audience = jwt.ClaimStrings{"clusterium"}
	c.ExpiresAt = jwt.NewNumericDate(now.Add(10 * time.Minute))
	c.NotBefore = jwt.NewNumericDate(now.Add(-1 * time.Minute))
	c.IssuedAt = jwt.NewNumericDate(now.Add(-1 * time.Minute))
	c.KubernetesIO.Namespace = "clusterium-system"
	c.KubernetesIO.Pod.UID = "pod-uid-1"
	c.KubernetesIO.ServiceAccount.Name = "clusterium-agent"
	c.KubernetesIO.Node.Name = "node-1"
	return c
}

func newTestOIDCServer(t *testing.T, issuer string, keys []jwkKey, oidcHits, jwksHits *atomic.Int32) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		if oidcHits != nil {
			oidcHits.Add(1)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":   issuer,
			"jwks_uri": "https://untrusted.example.invalid/jwks",
		})
	})
	mux.HandleFunc("/openid/v1/jwks", func(w http.ResponseWriter, r *http.Request) {
		if jwksHits != nil {
			jwksHits.Add(1)
		}
		_ = json.NewEncoder(w).Encode(jwkSet{Keys: keys})
	})
	return httptest.NewServer(mux)
}

func TestVerify_ValidAndCases(t *testing.T) {
	now := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)
	priv := mustGenerateKey(t)
	otherPriv := mustGenerateKey(t)
	const kid = "key-1"

	var oidcHits, jwksHits atomic.Int32
	srv := newTestOIDCServer(t, "https://kubernetes.default.svc", []jwkKey{jwkFromPublicKey(kid, &priv.PublicKey)}, &oidcHits, &jwksHits)
	defer srv.Close()

	var boundCalls atomic.Int32
	v := New(srv.Client(), srv.URL, "clusterium-system", "clusterium-agent", func(uid, node, sa string) bool {
		boundCalls.Add(1)
		return uid == "pod-uid-1" && node == "node-1" && sa == "clusterium-agent"
	})
	v.now = func() time.Time { return now }

	ctx := context.Background()

	// Valid token with node.name present.
	if err := v.Verify(ctx, signToken(t, priv, kid, validClaims(now)), "node-1", "pod-uid-1"); err != nil {
		t.Fatalf("expected valid token to pass, got: %v", err)
	}
	if boundCalls.Load() != 1 {
		t.Fatalf("expected bind to be called once, got %d", boundCalls.Load())
	}

	// Valid token with node.name omitted; still calls bind.
	noNodeClaims := validClaims(now)
	noNodeClaims.KubernetesIO.Node.Name = ""
	if err := v.Verify(ctx, signToken(t, priv, kid, noNodeClaims), "node-1", "pod-uid-1"); err != nil {
		t.Fatalf("expected valid token without node.name to pass, got: %v", err)
	}
	if boundCalls.Load() != 2 {
		t.Fatalf("expected bind to be called twice, got %d", boundCalls.Load())
	}

	// Verify OIDC/JWKS cache was used (only 1 hit each).
	if oidcHits.Load() != 1 || jwksHits.Load() != 1 {
		t.Fatalf("expected 1 oidc and 1 jwks hit, got %d and %d", oidcHits.Load(), jwksHits.Load())
	}

	// Forged: signed with different key.
	if err := v.Verify(ctx, signToken(t, otherPriv, kid, validClaims(now)), "node-1", "pod-uid-1"); err == nil {
		t.Fatal("expected forged key token to fail")
	}

	// Forged: unknown kid.
	if err := v.Verify(ctx, signToken(t, priv, "unknown-kid", validClaims(now)), "node-1", "pod-uid-1"); err == nil {
		t.Fatal("expected unknown kid token to fail")
	}

	// Forged: HS256 algorithm.
	hsTok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, validClaims(now)).SignedString([]byte("secret"))
	if err := v.Verify(ctx, hsTok, "node-1", "pod-uid-1"); err == nil {
		t.Fatal("expected HS256 token to fail")
	}

	// Wrong audience.
	wrongAud := validClaims(now)
	wrongAud.Audience = jwt.ClaimStrings{"other-aud"}
	if err := v.Verify(ctx, signToken(t, priv, kid, wrongAud), "node-1", "pod-uid-1"); err == nil {
		t.Fatal("expected wrong audience to fail")
	}

	// Expired token.
	expired := validClaims(now)
	expired.ExpiresAt = jwt.NewNumericDate(now.Add(-1 * time.Second))
	if err := v.Verify(ctx, signToken(t, priv, kid, expired), "node-1", "pod-uid-1"); err == nil {
		t.Fatal("expected expired token to fail")
	}

	// Not-before in future.
	notYet := validClaims(now)
	notYet.NotBefore = jwt.NewNumericDate(now.Add(2 * time.Minute))
	if err := v.Verify(ctx, signToken(t, priv, kid, notYet), "node-1", "pod-uid-1"); err == nil {
		t.Fatal("expected future nbf token to fail")
	}

	// Wrong binding: pod.uid != agentID.
	if err := v.Verify(ctx, signToken(t, priv, kid, validClaims(now)), "node-1", "other-pod-uid"); err == nil {
		t.Fatal("expected pod.uid mismatch to fail")
	}

	// Wrong binding: node.name != node.
	if err := v.Verify(ctx, signToken(t, priv, kid, validClaims(now)), "node-2", "pod-uid-1"); err == nil {
		t.Fatal("expected node.name mismatch to fail")
	}

	// Wrong binding: namespace mismatch.
	wrongNS := validClaims(now)
	wrongNS.KubernetesIO.Namespace = "default"
	if err := v.Verify(ctx, signToken(t, priv, kid, wrongNS), "node-1", "pod-uid-1"); err == nil {
		t.Fatal("expected namespace mismatch to fail")
	}

	// Wrong binding: serviceaccount mismatch.
	wrongSA := validClaims(now)
	wrongSA.KubernetesIO.ServiceAccount.Name = "other-sa"
	if err := v.Verify(ctx, signToken(t, priv, kid, wrongSA), "node-1", "pod-uid-1"); err == nil {
		t.Fatal("expected serviceaccount mismatch to fail")
	}

	// Wrong binding: subject mismatch.
	wrongSub := validClaims(now)
	wrongSub.Subject = "system:serviceaccount:clusterium-system:other"
	if err := v.Verify(ctx, signToken(t, priv, kid, wrongSub), "node-1", "pod-uid-1"); err == nil {
		t.Fatal("expected subject mismatch to fail")
	}

	// Wrong binding: bind returns false.
	vReject := New(srv.Client(), srv.URL, "clusterium-system", "clusterium-agent", func(uid, node, sa string) bool {
		return false
	})
	vReject.now = func() time.Time { return now }
	if err := vReject.Verify(ctx, signToken(t, priv, kid, validClaims(now)), "node-1", "pod-uid-1"); err == nil {
		t.Fatal("expected bind rejection to fail")
	}
}

func TestVerify_CacheExpiryAndFailClosed(t *testing.T) {
	now := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)
	priv := mustGenerateKey(t)
	const kid = "key-1"

	var oidcHits, jwksHits atomic.Int32
	srv := newTestOIDCServer(t, "https://kubernetes.default.svc", []jwkKey{jwkFromPublicKey(kid, &priv.PublicKey)}, &oidcHits, &jwksHits)
	defer srv.Close()

	v := New(srv.Client(), srv.URL, "clusterium-system", "clusterium-agent", func(uid, node, sa string) bool {
		return true
	})
	v.now = func() time.Time { return now }

	ctx := context.Background()
	tok := signToken(t, priv, kid, validClaims(now))

	if err := v.Verify(ctx, tok, "node-1", "pod-uid-1"); err != nil {
		t.Fatalf("initial verify failed: %v", err)
	}
	now = now.Add(6 * time.Minute)
	tok2 := signToken(t, priv, kid, validClaims(now))
	if err := v.Verify(ctx, tok2, "node-1", "pod-uid-1"); err != nil {
		t.Fatalf("verify after cache expiry failed: %v", err)
	}
	if oidcHits.Load() != 2 || jwksHits.Load() != 2 {
		t.Fatalf("expected cache refresh after 5m, got oidc=%d jwks=%d", oidcHits.Load(), jwksHits.Load())
	}

	// Oversized response must fail closed.
	bigSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"issuer":"` + strings.Repeat("a", maxResponseBytes+10) + `"}`))
	}))
	defer bigSrv.Close()

	vBig := New(bigSrv.Client(), bigSrv.URL, "clusterium-system", "clusterium-agent", func(uid, node, sa string) bool {
		return true
	})
	if err := vBig.Verify(ctx, tok, "node-1", "pod-uid-1"); err == nil {
		t.Fatal("expected oversized response to fail closed")
	}
}
