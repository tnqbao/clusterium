package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNamedAccountUIContract(t *testing.T) {
	f := accessSetup(t)
	if err := f.web.admin.openNamed(t.Context(), t.TempDir()+"/accounts.json", f.namespaces); err != nil {
		t.Fatal(err)
	}
	t.Run("embedded routes", func(t *testing.T) {
		ui, err := consoleUI()
		if err != nil {
			t.Skip("build does not embed the Console UI")
		}
		f.ui = ui
		for route, id := range map[string]string{"/sign-in": "key-sign-in", "/settings?mode=private": "access-keys", "/?mode=guest": "terminal-tray"} {
			w := f.check(t, http.MethodGet, route, "", nil, 200)
			if !strings.Contains(w.Body.String(), id) {
				t.Fatalf("%s did not serve UI marker %q", route, id)
			}
		}
	})
	const users = "/ops/private-console/v1/users"
	const account = "/ops/auth/account"
	const selfTokens = "/ops/private-console/v1/account/tokens"
	type accountItem struct {
		ID, Username, Role      string
		Active                  bool
		Namespaces, Permissions []string
	}
	invite := func(body, role string) (accountItem, string) {
		t.Helper()
		w := f.check(t, http.MethodPost, users, body, f.owner, 200)
		var data struct {
			Item accountItem
			Code string
		}
		if json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Item.Role != role || data.Item.Active || len(data.Item.ID) != 64 || len(data.Code) != 64 {
			t.Fatal("bad pending account DTO")
		}
		return data.Item, data.Code
	}
	body := func(data map[string]string) string { encoded, _ := json.Marshal(data); return string(encoded) }
	checkCookie := func(w *httptest.ResponseRecorder) *http.Cookie {
		t.Helper()
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == adminCookie && cookie.Secure && cookie.HttpOnly && cookie.Path == "/ops/" && len(cookie.Value) == 64 {
				return cookie
			}
		}
		t.Fatal("no secure named session cookie")
		return nil
	}
	const pw = "synthetic member test password"
	member, memberCode := invite(`{"username":"fixture-member","owner":false,"namespaces":["production"],"permissions":["pods","logs"]}`, "member")
	memberPath := users + "/" + member.ID + "/tokens"
	f.check(t, "GET", memberPath, "", f.owner, 403)
	memberForm := body(map[string]string{"username": member.Username, "password": pw, "code": memberCode})
	memberCookie := checkCookie(f.check(t, "PUT", account, memberForm, nil, 204))
	f.check(t, "PUT", account, memberForm, nil, 401)
	session := f.check(t, "GET", sessionRoute, "", memberCookie, 200).Body.String()
	for _, claim := range []string{`"login":"scoped"`, `"accountManagement":true`, `"username":"fixture-member"`} {
		if !strings.Contains(session, claim) {
			t.Fatal("missing member session claim")
		}
	}
	w := f.check(t, "GET", users, "", f.owner, 200)
	if strings.Contains(w.Body.String(), memberCode) || !strings.Contains(w.Body.String(), `"active":true`) {
		t.Fatal("account metadata or code disclosure incorrect")
	}
	f.check(t, "GET", users, "", memberCookie, 403)
	f.check(t, "GET", logPath, "", memberCookie, 200)
	f.check(t, "GET", strings.Replace(podPath, "production", "shop", 1), "", memberCookie, 403)
	f.check(t, "GET", selfTokens, "", memberCookie, 200)
	f.check(t, "GET", memberPath, "", memberCookie, 403)
	f.check(t, "POST", memberPath, `{"name":"denied","ttlHours":1}`, memberCookie, 403)

	owner, ownerCode := invite(`{"username":"fixture-owner","owner":true,"namespaces":[],"permissions":[]}`, "owner")
	ownerCookie := checkCookie(f.check(t, "PUT", account, body(map[string]string{"username": owner.Username, "password": pw, "code": ownerCode}), nil, 204))
	f.check(t, "GET", users, "", ownerCookie, 200)
	f.check(t, "GET", selfTokens, "", ownerCookie, 403)
	f.check(t, "POST", selfTokens, `{"name":"denied","ttlHours":1}`, ownerCookie, 403)
	f.check(t, "GET", users+"/"+owner.ID+"/tokens", "", ownerCookie, 403)
	f.check(t, "DELETE", users, body(map[string]string{"id": owner.ID}), f.owner, 403)
	f.check(t, "POST", users+"/reset", body(map[string]string{"id": owner.ID}), ownerCookie, 403)

	f.check(t, "GET", memberPath, "", ownerCookie, 200)
	post := f.check(t, "POST", memberPath, `{"name":"read-monitor","ttlHours":2}`, ownerCookie, 200)
	var issued struct {
		Item accessGrant
		Key  string
	}
	if json.Unmarshal(post.Body.Bytes(), &issued) != nil || len(issued.Key) != 64 || len(issued.Item.ID) != 32 ||
		strings.Join(issued.Item.Namespaces, ",") != "production" || strings.Join(issued.Item.Permissions, ",") != "pods,logs" {
		t.Fatal("unexpected delegated key payload")
	}
	if strings.Contains(f.check(t, "GET", selfTokens, "", memberCookie, 200).Body.String(), issued.Key) {
		t.Fatal("raw key redisclosed")
	}
	delegated := f.signIn(t, issued.Key)
	f.check(t, "GET", logPath, "", delegated, 200)
	f.check(t, "GET", selfTokens, "", delegated, 403)
	f.check(t, "DELETE", memberPath, body(map[string]string{"id": issued.Item.ID}), ownerCookie, 204)
	f.check(t, "GET", sessionRoute, "", delegated, 401)

	f.check(t, "PUT", "/ops/private-console/v1/account/password", body(map[string]string{"currentPassword": pw, "password": "synthetic rotated fixture password"}), memberCookie, 204)
	f.check(t, "GET", sessionRoute, "", memberCookie, 401)
	f.check(t, "POST", account, body(map[string]string{"username": member.Username, "password": pw}), nil, 401)
	f.check(t, "POST", account, body(map[string]string{"username": member.Username, "password": "synthetic rotated fixture password"}), nil, 204)
	f.check(t, "POST", users+"/reset", body(map[string]string{"id": member.ID}), ownerCookie, 200)
	f.check(t, "DELETE", users, body(map[string]string{"id": member.ID}), ownerCookie, 204)
}
