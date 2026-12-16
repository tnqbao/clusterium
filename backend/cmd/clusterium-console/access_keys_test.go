package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	keysRoute    = "/ops/private-console/v1/keys"
	sessionRoute = "/ops/private-console/v1/session"
	podPath      = "/ops/private-console/v1/namespaces/production/pods"
	logPath      = podPath + "/app-0/logs?container=api&uid=id-1"
	podPolicy    = `{"name":"ops","namespaces":["production"],"permissions":["pods"],"ttlHours":1}`
)

type accessFixture struct {
	*console
	nowAt               time.Time
	verifier, file, key string
	owner               *http.Cookie
}

func accessSetup(t *testing.T) *accessFixture {
	t.Helper()
	dir := t.TempDir()
	f := &accessFixture{nowAt: time.Now(), file: filepath.Join(dir, "keys"), verifier: filepath.Join(dir, "owner")}
	f.console = testConsole(&fakePods{}, "https", func() time.Time { return f.nowAt })
	f.namespaces = []string{"production", "shop"}
	f.web = &browserGate{}
	f.scoped = newScopedFixture(t, scopeTestGrant).ops
	key, digest := adminSample(t)
	f.key = key
	if f.web.admin.install(f.verifier, "", digest) != 204 {
		t.Fatal("initial owner")
	}
	if err := f.web.admin.openAccess(t.Context(), f.file, f.namespaces, f.nowAt); err != nil {
		t.Fatal(err)
	}
	f.owner = f.signIn(t, key)

	return f
}

func (f *accessFixture) check(t *testing.T, method, path, body string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
	t.Helper()
	w := call(f.console, method, path, "", f.origin.String(), body, cookie)
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %s: got %d, want %d (no-store)", method, path, w.Code, status)
	}

	return w
}

func (f *accessFixture) signIn(t *testing.T, key string) *http.Cookie {
	t.Helper()
	w := f.check(t, "POST", "/ops/auth/key", `{"key":"`+key+`"}`, nil, 204)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Value == key {
		t.Fatal("insecure key session")
	}

	return cookies[0]
}

func (f *accessFixture) issue(t *testing.T, body string) (string, string) {
	t.Helper()
	w := f.check(t, "POST", keysRoute, body, f.owner, 200)
	var issued struct {
		Key  string
		Item accessGrant
	}
	if err := json.Unmarshal(w.Body.Bytes(), &issued); err != nil {
		t.Fatal(err)
	}
	if _, ok := hex32(issued.Key); !ok || len(issued.Item.ID) != 32 || !issued.Item.ExpiresAt.Equal(f.nowAt.Add(time.Hour)) {
		t.Fatal("invalid key issuance")
	}

	return issued.Key, issued.Item.ID
}

func TestScopedKeyAccessBoundaries(t *testing.T) {
	f := accessSetup(t)
	f.check(t, "GET", keysRoute, "", nil, 401)
	if err := f.web.view.set(filepath.Join(t.TempDir(), "view"), "viewer", "strong-view-password"); err != nil {
		t.Fatal(err)
	}
	viewer := f.check(t, "POST", "/ops/auth/view", `{"username":"viewer","password":"strong-view-password"}`, nil, 204).Result().Cookies()[0]
	f.check(t, "POST", keysRoute, podPolicy, viewer, 403)
	f.check(t, "GET", keysRoute, "", viewer, 403)
	if w := call(f.console, "POST", keysRoute, "", "", podPolicy, f.owner); w.Code != 403 {
		t.Fatal("missing origin", w.Code)
	}
	if w := f.check(t, "GET", sessionRoute, "", f.owner, 200); !strings.Contains(w.Body.String(), `"keyManagement":true`) {
		t.Fatal("owner controls missing")
	}

	secret, id := f.issue(t, podPolicy)
	digest := sha256.Sum256([]byte(secret))
	hash := hex.EncodeToString(digest[:])
	data, err := os.ReadFile(f.file)
	if err != nil || strings.Contains(string(data), secret) || !strings.Contains(string(data), hash) {
		t.Fatal("digest-only storage")
	}
	listed := f.check(t, "GET", keysRoute, "", f.owner, 200).Body.String()
	if !strings.Contains(listed, id) || strings.Contains(listed, secret) || strings.Contains(listed, hash) {
		t.Fatal("invalid key list")
	}

	f.check(t, "POST", "/ops/auth/key", `{"key":"`+hash+`"}`, nil, 401)
	user := f.signIn(t, secret)
	if f.web.admin.failures != 1 {
		t.Fatal("scoped login changed owner failure counter")
	}
	f.check(t, "GET", sessionRoute, "", f.owner, 200)
	session := f.check(t, "GET", sessionRoute, "", user, 200).Body.String()
	for _, expected := range []string{`"login":"scoped"`, `"admin":false`, `"logControls":[]`, `"namespaces":["production"]`, `"controlAvailable":false`} {
		if !strings.Contains(session, expected) {
			t.Fatal("incorrect delegated capabilities", expected)
		}
	}
	f.check(t, "GET", podPath, "", user, 200)
	for _, route := range []string{keysRoute, logPath, strings.Replace(podPath, "production", "shop", 1), strings.TrimSuffix(podPath, "pods") + "events"} {
		f.check(t, "GET", route, "", user, 403)
	}
	for _, route := range []string{keysRoute, "/ops/private-console/v1/control", "/ops/private-console/v1/actions/prepare", "/ops/private-console/v1/actions/confirm"} {
		f.check(t, "POST", route, restartAction, user, 403)
	}
	f.check(t, "DELETE", keysRoute, `{"id":"`+id+`"}`, user, 403)
	if f.src.(*fakePods).logCalls != 0 || f.scoped.src.(*fakeScoped).getCount != 0 {
		t.Fatal("denied operations reached Kubernetes")
	}
	r := httptest.NewRequest("GET", f.origin.String()+keysRoute, nil)
	r.Header.Set("X-Clusterium-Console", "1")
	r.AddCookie(user)
	r.AddCookie(f.owner)
	w := httptest.NewRecorder()
	f.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("ambiguous identity", w.Code)
	}

	replacement := f.signIn(t, secret)
	f.check(t, "GET", sessionRoute, "", user, 401)
	f.check(t, "DELETE", "/ops/auth/key", "", replacement, 204)
	f.check(t, "GET", sessionRoute, "", replacement, 401)
	f.check(t, "GET", keysRoute, "", f.owner, 200)
	f.check(t, "GET", sessionRoute, "", viewer, 200)
}

func TestScopedKeyPermissionsAndRevoke(t *testing.T) {
	f := accessSetup(t)
	restricted, _ := f.issue(t, podPolicy)
	narrow := f.signIn(t, restricted)
	key, id := f.issue(t, `{"name":"diagnostics","namespaces":["production","shop"],"permissions":["pods","logs","deployments","services","events"],"ttlHours":1}`)
	user := f.signIn(t, key)
	f.check(t, "GET", logPath, "", user, 200)
	for _, resource := range []string{"events", "deployments", "services"} {
		body := f.check(t, "GET", "/ops/private-console/v1/namespaces/shop/"+resource, "", user, 200).Body.String()
		if strings.Contains(body, "DO-NOT-LEAK") || strings.Contains(body, `"canRestart":true`) || strings.Contains(body, `"canScale":true`) {
			t.Fatal("overbroad data", resource)
		}
	}
	f.check(t, "POST", "/ops/private-console/v1/actions/prepare", restartAction, user, 403)
	f.check(t, "DELETE", keysRoute, `{"id":"`+id+`"}`, f.owner, 204)
	f.check(t, "GET", sessionRoute, "", user, 401)
	f.check(t, "GET", sessionRoute, "", narrow, 200)
	f.check(t, "POST", "/ops/auth/key", `{"key":"`+key+`"}`, nil, 401)
}

func TestScopedKeyPolicyValidation(t *testing.T) {
	f := accessSetup(t)
	for _, policy := range []string{
		strings.Replace(podPolicy, "production", "unspecified", 1),
		strings.Replace(podPolicy, "pods", "logs", 1),
		strings.Replace(podPolicy, "pods", `pods","scale`, 1),
		strings.Replace(podPolicy, "pods", `pods","pods`, 1),
		strings.Replace(podPolicy, "1}", "0}", 1),
		strings.Replace(podPolicy, "1}", "721}", 1),
		strings.Replace(podPolicy, "1}", `1,"ttlHours":2}`, 1),
		strings.Replace(podPolicy, "1}", `1,"admin":true}`, 1),
	} {
		f.check(t, "POST", keysRoute, policy, f.owner, 400)
	}
	f.issue(t, podPolicy)
	f.check(t, "POST", keysRoute, podPolicy, f.owner, 409)
}

func TestScopedKeyExpiryAndOwnerRotation(t *testing.T) {
	f := accessSetup(t)
	secret, _ := f.issue(t, podPolicy)
	old := f.signIn(t, secret)
	restart := func() {
		f.web = &browserGate{}
		if err := f.web.admin.load(f.verifier); err != nil {
			t.Fatal(err)
		}
		if err := f.web.admin.openAccess(t.Context(), f.file, f.namespaces, f.nowAt); err != nil {
			t.Fatal(err)
		}
	}
	restart()
	f.check(t, "GET", sessionRoute, "", old, 401)
	other := f.signIn(t, secret)
	f.nowAt = f.nowAt.Add(controlTTL)
	f.check(t, "GET", sessionRoute, "", other, 401)
	f.nowAt = f.nowAt.Add(time.Hour - controlTTL - time.Minute)
	user := f.signIn(t, secret)
	if user.MaxAge != 60 {
		t.Fatal("session outlives key")
	}
	f.nowAt = f.nowAt.Add(time.Minute)
	f.check(t, "GET", sessionRoute, "", user, 401)
	f.check(t, "POST", "/ops/auth/key", `{"key":"`+secret+`"}`, nil, 401)
	f.owner = f.signIn(t, f.key)
	next, _ := f.issue(t, podPolicy)
	user = f.signIn(t, next)
	key, digest := adminSample(t)
	gate := &f.web.admin
	if gate.install(f.verifier, gate.versionLocked(), digest) != 204 {
		t.Fatal("rotation")
	}
	f.check(t, "GET", sessionRoute, "", user, 401)
	restart()
	f.check(t, "POST", "/ops/auth/key", `{"key":"`+next+`"}`, nil, 401)
	f.check(t, "GET", keysRoute, "", f.signIn(t, key), 200)
}

func TestInvalidRegistryDoesNotDisableOwner(t *testing.T) {
	f := accessSetup(t)
	secret, _ := f.issue(t, podPolicy)
	if err := os.Chmod(f.file, 0644); err != nil {
		t.Fatal(err)
	}
	f.web = &browserGate{}
	if err := f.web.admin.load(f.verifier); err != nil {
		t.Fatal(err)
	}
	if f.web.admin.openAccess(t.Context(), f.file, f.namespaces, f.nowAt) == nil {
		t.Fatal("unsafe key file")
	}
	f.check(t, "POST", "/ops/auth/key", `{"key":"`+secret+`"}`, nil, 401)
	owner := f.signIn(t, f.key)
	f.check(t, "GET", keysRoute, "", owner, 503)
	f.check(t, "GET", podPath, "", owner, 200)
}
