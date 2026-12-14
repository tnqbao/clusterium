package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVerifyBoundsBeforeNetwork(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	v := New(srv.Client(), srv.URL, "ns", "sa", func(string, string, string, string) bool { return true })
	if got := FailureReason(v.Verify(context.Background(), strings.Repeat("x", maxTokenBytes+1), "node", "pod")); got != "input_size" {
		t.Fatalf("oversized token: %q", got)
	}
	for i := 0; i < cap(v.verifySlots); i++ {
		v.verifySlots <- struct{}{}
	}
	if got := FailureReason(v.Verify(context.Background(), "token", "node", "pod")); got != "capacity" {
		t.Fatalf("capacity: %q", got)
	}
	if requests.Load() != 0 {
		t.Fatal("rejected requests performed network I/O")
	}
}

func TestMetadataRefreshWaitHonorsCancellation(t *testing.T) {
	v := New(nil, "https://localhost", "ns", "sa", func(string, string, string, string) bool { return true })
	v.refresh <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, _, err := v.getMetadata(ctx)
	if !errors.Is(err, context.DeadlineExceeded) || FailureReason(err) != "context_canceled" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMetadataRejectsHTTPAndRedirects(t *testing.T) {
	var requests atomic.Int32
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }))
	defer target.Close()
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	client := origin.Client()
	v := New(client, origin.URL, "ns", "sa", func(string, string, string, string) bool { return true })
	if got := FailureReason(v.Verify(context.Background(), "token", "node", "pod")); got != "metadata_oidc_http_307" {
		t.Fatalf("redirect: %q", got)
	}
	if requests.Load() != 0 {
		t.Fatal("redirect target was contacted")
	}
	if client.CheckRedirect != nil {
		t.Fatal("injected client was mutated")
	}
	plain := New(client, "http://localhost", "ns", "sa", func(string, string, string, string) bool { return true })
	if got := FailureReason(plain.Verify(context.Background(), "token", "node", "pod")); got != "metadata_request" {
		t.Fatalf("HTTP: %q", got)
	}
}

func TestJWKSRejectsDuplicateAndOversizedKeys(t *testing.T) {
	key := mustGenerateKey(t)
	jwk := jwkFromPublicKey("same", &key.PublicKey)
	if _, err := parseJWKS(jwkSet{Keys: []jwkKey{jwk, jwk}}); err == nil {
		t.Fatal("duplicate key accepted")
	}
	jwk.N = base64.RawURLEncoding.EncodeToString(make([]byte, maxRSAKeyBits/8+1))
	if _, err := parseRSAJWK(jwk); err == nil {
		t.Fatal("oversized modulus accepted")
	}
}
