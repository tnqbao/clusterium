package httpapi

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func newTestStaticFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html":                        {Data: []byte("<!doctype html><html><body>home</body></html>")},
		"topology.html":                     {Data: []byte("<!doctype html><html><body>topology</body></html>")},
		"sub/index.html":                    {Data: []byte("<!doctype html><html><body>sub</body></html>")},
		"_next/static/chunks/app-abc123.js": {Data: []byte("console.log('app');")},
		"_next/static/chunks/app.js":        {Data: []byte("console.log('unversioned');")},
		"_next/static/css/style-def456.css": {Data: []byte("body{margin:0}")},
		"assets/pod.glb":                    {Data: []byte("glTF-binary-payload")},
		".env":                              {Data: []byte("SECRET=nope")},
		".git/config":                       {Data: []byte("[core]")},
		"sub/.hidden":                       {Data: []byte("hidden")},
		"api/v1/cluster":                    {Data: []byte("shadowed")},
		"metrics":                           {Data: []byte("shadowed-metrics")},
		"metrics/extra":                     {Data: []byte("shadowed-metrics-extra")},
		"healthz":                           {Data: []byte("shadowed-healthz")},
		"readyz":                            {Data: []byte("shadowed-readyz")},
	}
}

func TestStaticServingRoutesAndSecurity(t *testing.T) {
	store := &fakeStore{snap: sampleSnapshot()}
	srv := NewWithStaticFS(
		store,
		func() map[string]bool { return map[string]bool{"pods": true} },
		[]byte(`{"version":"1"}`),
		nil,
		50*time.Millisecond,
		newTestStaticFS(),
	)

	cases := []struct {
		name        string
		method      string
		path        string
		wantCode    int
		wantType    string
		wantCache   string
		wantBody    string
		notWantBody string
	}{
		{
			name:      "root index GET",
			method:    http.MethodGet,
			path:      "/",
			wantCode:  http.StatusOK,
			wantType:  "text/html; charset=utf-8",
			wantCache: "no-cache",
			wantBody:  "home",
		},
		{
			name:      "root index HEAD",
			method:    http.MethodHead,
			path:      "/",
			wantCode:  http.StatusOK,
			wantType:  "text/html; charset=utf-8",
			wantCache: "no-cache",
		},
		{
			name:      "static export html route",
			method:    http.MethodGet,
			path:      "/topology",
			wantCode:  http.StatusOK,
			wantType:  "text/html; charset=utf-8",
			wantCache: "no-cache",
			wantBody:  "topology",
		},
		{
			name:      "subdir index",
			method:    http.MethodGet,
			path:      "/sub/",
			wantCode:  http.StatusOK,
			wantType:  "text/html; charset=utf-8",
			wantCache: "no-cache",
			wantBody:  "sub",
		},
		{
			name:      "next hashed js immutable",
			method:    http.MethodGet,
			path:      "/_next/static/chunks/app-abc123.js",
			wantCode:  http.StatusOK,
			wantType:  "application/javascript; charset=utf-8",
			wantCache: "public, max-age=31536000, immutable",
			wantBody:  "console.log('app');",
		},
		{
			name:      "next unversioned js no-cache",
			method:    http.MethodGet,
			path:      "/_next/static/chunks/app.js",
			wantCode:  http.StatusOK,
			wantType:  "application/javascript; charset=utf-8",
			wantCache: "no-cache",
			wantBody:  "console.log('unversioned');",
		},
		{
			name:      "next hashed css immutable",
			method:    http.MethodGet,
			path:      "/_next/static/css/style-def456.css",
			wantCode:  http.StatusOK,
			wantType:  "text/css; charset=utf-8",
			wantCache: "public, max-age=31536000, immutable",
			wantBody:  "body{margin:0}",
		},
		{
			name:      "glb mime and non-immutable cache",
			method:    http.MethodGet,
			path:      "/assets/pod.glb",
			wantCode:  http.StatusOK,
			wantType:  "model/gltf-binary",
			wantCache: "no-cache",
			wantBody:  "glTF-binary-payload",
		},
		{
			name:     "directory without index no-list 404",
			method:   http.MethodGet,
			path:     "/_next/",
			wantCode: http.StatusNotFound,
		},
		{
			name:     "directory without index no trailing slash 404",
			method:   http.MethodGet,
			path:     "/assets",
			wantCode: http.StatusNotFound,
		},
		{
			name:     "unknown path 404 no SPA fallback",
			method:   http.MethodGet,
			path:     "/does-not-exist",
			wantCode: http.StatusNotFound,
		},
		{
			name:     "dotfile root 404",
			method:   http.MethodGet,
			path:     "/.env",
			wantCode: http.StatusNotFound,
		},
		{
			name:     "dotfile nested dir 404",
			method:   http.MethodGet,
			path:     "/.git/config",
			wantCode: http.StatusNotFound,
		},
		{
			name:     "dotfile in subdir 404",
			method:   http.MethodGet,
			path:     "/sub/.hidden",
			wantCode: http.StatusNotFound,
		},
		{
			name:     "path traversal isolation not served",
			method:   http.MethodGet,
			path:     "/../etc/passwd",
			wantCode: http.StatusTemporaryRedirect,
		},
		{
			name:     "encoded path traversal isolation not served",
			method:   http.MethodGet,
			path:     "/%2e%2e/.env",
			wantCode: http.StatusNotFound,
		},
		{
			name:     "backslash path isolation 404",
			method:   http.MethodGet,
			path:     `/sub\.hidden`,
			wantCode: http.StatusNotFound,
		},
		{
			name:        "api route preserved over static",
			method:      http.MethodGet,
			path:        "/api/v1/cluster",
			wantCode:    http.StatusOK,
			wantType:    "application/json; charset=utf-8",
			wantBody:    `"epoch":"epoch-1"`,
			notWantBody: "shadowed",
		},
		{
			name:     "unknown api path reserved 404",
			method:   http.MethodGet,
			path:     "/api/v1/unknown",
			wantCode: http.StatusNotFound,
		},
		{
			name:     "api root reserved 404",
			method:   http.MethodGet,
			path:     "/api",
			wantCode: http.StatusNotFound,
		},
		{
			name:        "metrics preserved over static",
			method:      http.MethodGet,
			path:        "/metrics",
			wantCode:    http.StatusOK,
			wantBody:    "clusterium_entities_total",
			notWantBody: "shadowed-metrics",
		},
		{
			name:     "metrics subpath reserved 404",
			method:   http.MethodGet,
			path:     "/metrics/extra",
			wantCode: http.StatusNotFound,
		},
		{
			name:        "healthz preserved over static",
			method:      http.MethodGet,
			path:        "/healthz",
			wantCode:    http.StatusOK,
			wantBody:    `"status":"ok"`,
			notWantBody: "shadowed-healthz",
		},
		{
			name:        "readyz preserved over static",
			method:      http.MethodGet,
			path:        "/readyz",
			wantCode:    http.StatusOK,
			wantBody:    `"status":"ready"`,
			notWantBody: "shadowed-readyz",
		},
		{
			name:     "POST to static path rejected",
			method:   http.MethodPost,
			path:     "/",
			wantCode: http.StatusMethodNotAllowed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)

			res := rec.Result()
			defer func() { _ = res.Body.Close() }()
			bodyBytes, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatalf("read body: %v", err)
			}
			body := string(bodyBytes)

			if res.StatusCode != tc.wantCode {
				t.Fatalf("status = %d, want %d (body=%q)", res.StatusCode, tc.wantCode, body)
			}
			if tc.wantType != "" && res.Header.Get("Content-Type") != tc.wantType {
				t.Fatalf("Content-Type = %q, want %q", res.Header.Get("Content-Type"), tc.wantType)
			}
			if tc.wantCache != "" && res.Header.Get("Cache-Control") != tc.wantCache {
				t.Fatalf("Cache-Control = %q, want %q", res.Header.Get("Cache-Control"), tc.wantCache)
			}
			if tc.wantBody != "" && !strings.Contains(body, tc.wantBody) {
				t.Fatalf("body = %q, want substring %q", body, tc.wantBody)
			}
			if tc.notWantBody != "" && strings.Contains(body, tc.notWantBody) {
				t.Fatalf("body = %q, must not contain %q", body, tc.notWantBody)
			}
			if tc.method == http.MethodHead && len(bodyBytes) != 0 {
				t.Fatalf("HEAD response must have empty body, got %d bytes", len(bodyBytes))
			}
		})
	}
}

func TestStaticHandlerPathIsolation(t *testing.T) {
	store := &fakeStore{snap: sampleSnapshot()}
	srv := NewWithStaticFS(
		store,
		func() map[string]bool { return map[string]bool{"pods": true} },
		nil,
		nil,
		50*time.Millisecond,
		newTestStaticFS(),
	)

	for _, rawPath := range []string{"/../.env", "/../../etc/passwd", "/sub/../../.env", `/sub\..\index.html`} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.URL.Path = rawPath
		rec := httptest.NewRecorder()
		srv.handleStatic(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("handleStatic(%q) status = %d, want 404", rawPath, rec.Code)
		}
	}
}

func TestStaticDoesNotChangeOperationalMethodHandling(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files fs.FS
	}{
		{name: "backend-only"},
		{name: "with-static", files: newTestStaticFS()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := NewWithStaticFS(nil, nil, nil, nil, 0, tc.files)
			for _, route := range []string{"/healthz", "/readyz", "/metrics", "/api/v1/cluster", "/api/v1/stream", "/api/v1/assets/manifest"} {
				rec := httptest.NewRecorder()
				srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, route, nil))
				if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
					t.Errorf("POST %s: status = %d, Allow = %q; want 405 and GET, HEAD", route, rec.Code, rec.Header().Get("Allow"))
				}
			}
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/unknown", nil))
			if rec.Code != http.StatusNotFound {
				t.Errorf("POST to unknown API route: status = %d, want 404", rec.Code)
			}
		})
	}
}

type nonSeekableStaticFS struct {
	fs.FS
	onRead func()
}

func (f nonSeekableStaticFS) Open(name string) (fs.File, error) {
	file, err := f.FS.Open(name)
	if err != nil {
		return nil, err
	}
	return nonSeekableStaticFile{File: file, onRead: f.onRead}, nil
}

type nonSeekableStaticFile struct {
	fs.File
	onRead func()
}

func (f nonSeekableStaticFile) Read(p []byte) (int, error) {
	f.onRead()
	return f.File.Read(p)
}

func TestStaticRejectsNonSeekableFileWithoutReading(t *testing.T) {
	files := nonSeekableStaticFS{FS: newTestStaticFS(), onRead: func() { t.Error("non-seekable asset should not be read") }}
	srv := NewWithStaticFS(nil, nil, nil, nil, 0, files)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}
