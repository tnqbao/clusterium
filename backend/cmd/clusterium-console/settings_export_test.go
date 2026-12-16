package main

import (
	"crypto/sha256"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSettingsExportOwnerOnlyAndRedacted(t *testing.T) {
	now := time.Now()
	c := testConsole(&fakePods{}, "https", func() time.Time { return now })
	c.login = "excluded-identity"
	c.namespaces = []string{"production", "default"}
	c.web = &browserGate{}
	c.scoped = &scopedOps{grants: map[workloadGrant]bool{
		{"deployment", "production", "app", "restart"}: true,
		{"deployment", "default", "web", "scale"}:      true,
	}}
	secret, _ := adminSample(t)
	c.web.admin.digest, c.web.admin.enabled = sha256.Sum256([]byte(secret)), true
	token, _, status := c.web.admin.exchange(now, secret)
	if status != http.StatusNoContent {
		t.Fatalf("owner session: %d", status)
	}
	owner := &http.Cookie{Name: adminCookie, Value: token}

	const route = "/ops/private-console/v1/settings-export"
	do := func(method, url string, cookie *http.Cookie) (int, string, http.Header) {
		r := call(c, method, url, "", "", "", cookie)
		return r.Code, strings.TrimSpace(r.Body.String()), r.Header()
	}
	if code, _, _ := do("GET", route, nil); code != http.StatusUnauthorized {
		t.Fatalf("guest status = %d", code)
	}
	if err := c.web.view.set(t.TempDir()+"/viewer.json", "viewer", "only-a-test-password"); err != nil {
		t.Fatal(err)
	}
	viewerToken, _, status := c.web.view.exchange(now.Add(time.Second), "viewer", "only-a-test-password")
	if status != http.StatusOK {
		t.Fatalf("viewer session: %d", status)
	}
	if code, _, _ := do("GET", route, &http.Cookie{Name: viewCookie, Value: viewerToken}); code != http.StatusForbidden {
		t.Fatalf("viewer status = %d", code)
	}
	code, body, headers := do("GET", route, owner)
	want := `{"version":1,"namespaces":["default","production"],"viewerLogSupport":true,"controlConfigured":false,"scopedReadsEnabled":true,"workloadGrants":[{"kind":"deployment","namespace":"default","name":"web","action":"scale"},{"kind":"deployment","namespace":"production","name":"app","action":"restart"}]}`
	if code != http.StatusOK || headers.Get("Cache-Control") != "no-store" || body != want {
		t.Fatalf("unexpected settings projection status=%d: %s", code, body)
	}
	if !reflect.DeepEqual(c.namespaces, []string{"production", "default"}) {
		t.Fatal("console namespaces mutated")
	}
	if code, _, _ := do("POST", route, owner); code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d", code)
	}
	if code, _, _ := do("GET", route+"?secrets=1", owner); code != http.StatusBadRequest {
		t.Fatalf("query status = %d", code)
	}
	now = now.Add(11 * time.Minute)
	if code, _, _ := do("GET", route, owner); code != http.StatusUnauthorized {
		t.Fatalf("expired owner status = %d", code)
	}
}
