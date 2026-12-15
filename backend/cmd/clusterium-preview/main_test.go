//go:build webui

package main

import (
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestPreviewOnlyServesStaticGallery(t *testing.T) {
	h := previewHandler(fstest.MapFS{
		"index.html":   &fstest.MapFile{Data: []byte("gallery")},
		"catalog.json": &fstest.MapFile{Data: []byte("[]")},
		"models/a.glb": &fstest.MapFile{Data: []byte("glTF")},
	})
	for _, tc := range []struct {
		method, path string
		code         int
	}{
		{"GET", "/", 200}, {"GET", "/healthz", 200}, {"GET", "/catalog.json", 200},
		{"HEAD", "/models/a.glb", 200}, {"GET", "/models/", 404},
		{"GET", "/api/v1/topology", 404}, {"GET", "/api/v1/stream", 404},
		{"GET", "/ops/private-console/v1/session", 404}, {"POST", "/", 405},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.code {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.path, w.Code, tc.code)
		}
	}
}
