package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

type captureFixture struct {
	t             *testing.T
	cm            *core.ConfigMap
	gets, patches int
	afterGet      func()
	conflict      bool
}

func (f *captureFixture) Get(ctx context.Context, name string, _ meta.GetOptions) (*core.ConfigMap, error) {
	if name != f.cm.Name || ctx.Err() != nil {
		f.t.Fatal("wrong capture target or expired context")
	}
	f.gets++
	if f.afterGet != nil {
		f.afterGet()
	}

	return f.cm.DeepCopy(), nil
}

func (f *captureFixture) Patch(ctx context.Context, name string, kind types.PatchType, body []byte, _ meta.PatchOptions, sub ...string) (*core.ConfigMap, error) {
	f.patches++
	if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil || kind != types.MergePatchType || name != f.cm.Name || len(sub) > 0 {
		f.t.Fatal("unexpected write target")
	}
	var actual map[string]map[string]string
	want := map[string]map[string]string{
		"metadata": {"resourceVersion": "7", "uid": "uid-1"},
		"data":     {"enabled": "false"},
	}
	if json.Unmarshal(body, &actual) != nil || !reflect.DeepEqual(actual, want) {
		f.t.Fatalf("unexpected patch: %s", body)
	}
	if f.conflict {
		return nil, apierrors.NewConflict(schema.GroupResource{Resource: "configmaps"}, name, errors.New("stale"))
	}
	f.cm.ResourceVersion = "8"
	f.cm.Data["enabled"] = "false"

	return f.cm.DeepCopy(), nil
}

func TestCaptureControl(t *testing.T) {
	c := testConsole(&fakePods{}, "https", time.Now)
	c.web = &browserGate{}
	origin := c.origin.String()
	const path = "/ops/private-console/v1/traffic-capture"
	const body = `{"enabled":false,"resourceVersion":"7"}`

	key, digest := adminSample(t)
	c.web.admin.digest, c.web.admin.enabled = hex32(digest)
	signed := call(c, "POST", "/ops/auth/key", "", origin, `{"key":"`+key+`"}`, nil)
	if signed.Code != 204 {
		t.Fatal("sign in", signed.Code)
	}
	owner := signed.Result().Cookies()[0]
	if r := call(c, "GET", path, "", origin, "", owner); r.Code != 503 {
		t.Fatal("disabled control", r.Code)
	}
	f := &captureFixture{t: t, cm: &core.ConfigMap{
		ObjectMeta: meta.ObjectMeta{Name: "capture", Namespace: "clusterium", UID: "uid-1", ResourceVersion: "7", Labels: map[string]string{captureLabel: "true"}},
		Data:       map[string]string{"enabled": "true"},
	}}
	c.capture = &captureSwitch{f, "clusterium", "capture"}
	if err := c.web.view.set(filepath.Join(t.TempDir(), "view.json"), "viewer", "viewer test only"); err != nil {
		t.Fatal(err)
	}
	viewer := call(c, "POST", "/ops/auth/view", "", origin, `{"username":"viewer","password":"viewer test only"}`, nil)
	if viewer.Code != 204 {
		t.Fatal("viewer sign in", viewer.Code)
	}
	guest := viewer.Result().Cookies()[0]
	for _, tc := range []struct {
		method, origin, body string
		cookie               *http.Cookie
		code                 int
	}{
		{"PUT", origin, body, nil, 401},
		{"GET", origin, "", guest, 403},
		{"PUT", origin, body, guest, 403},
		{"POST", origin, body, owner, 405},
		{"PUT", "", body, owner, 403},
		{"PUT", "https://other.invalid", body, owner, 403},
		{"PUT", origin, `{"resourceVersion":"7"}`, owner, 400},
		{"PUT", origin, `{"resourceVersion":"7","enabled":true,"enabled":false}`, owner, 400},
		{"PUT", origin, `{"resourceVersion":"7","enabled":false,"name":"other"}`, owner, 400},
	} {
		if r := call(c, tc.method, path, "", tc.origin, tc.body, tc.cookie); r.Code != tc.code {
			t.Fatalf("%s: expected %d got %d", tc.method, tc.code, r.Code)
		}
	}
	if f.gets != 0 || f.patches != 0 {
		t.Fatal("denied requests reached Kubernetes")
	}
	get := call(c, "GET", path, "", "", "", owner)
	if get.Code != 200 || get.Body.String() != `{"enabled":true,"resourceVersion":"7"}`+"\n" {
		t.Fatal("unexpected state", get.Code, get.Body)
	}
	put := func() *httptest.ResponseRecorder { return call(c, "PUT", path, "", origin, body, owner) }
	f.cm.Data["extra"] = "invalid"
	if r := put(); r.Code != 503 || f.patches != 0 {
		t.Fatal("shared ConfigMap accepted")
	}
	delete(f.cm.Data, "extra")
	f.conflict = true
	if r := put(); r.Code != 409 || f.patches != 1 {
		t.Fatal("expected conflict", r.Code)
	}
	f.conflict = false
	if r := put(); r.Code != 200 || f.patches != 2 || r.Body.String() != `{"enabled":false,"resourceVersion":"8"}`+"\n" {
		t.Fatal("unexpected result", r.Code, r.Body)
	}
	if r := put(); r.Code != 409 || f.patches != 2 {
		t.Fatal("stale write accepted")
	}
	f.cm.ResourceVersion = "7"
	f.afterGet = func() {
		if r := call(c, "DELETE", "/ops/auth/key", "", origin, "", owner); r.Code != 204 {
			t.Fatal("logout", r.Code)
		}
	}
	if r := put(); r.Code != 403 || f.patches != 2 {
		t.Fatal("revoked while reading", r.Code)
	}
}

func TestCaptureTarget(t *testing.T) {
	if s, err := newCaptureSwitch(nil, ""); s != nil || err != nil {
		t.Fatal("runtime enabled by default")
	}
	for _, invalid := range []string{"missing-namespace", "ns/", "kube-system/capture", "clusterium/other/name"} {
		if _, err := newCaptureSwitch(nil, invalid); err == nil {
			t.Fatalf("accepted invalid target %q", invalid)
		}
	}
}
