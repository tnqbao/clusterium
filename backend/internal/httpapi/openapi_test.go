package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	openapi "github.com/google/gnostic-models/openapiv3"
)

func TestOpenAPIContract(t *testing.T) {
	data, err := os.ReadFile("../../api/openapi/clusterium.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi.ParseDocument(data)
	if err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}

	server := New(&fakeStore{snap: sampleSnapshot()}, func() map[string]bool {
		return map[string]bool{"pods": true}
	}, nil, nil, 0)
	expected := []string{
		"/healthz", "/readyz", "/metrics", "/api/v1/cluster", "/api/v1/nodes",
		"/api/v1/namespaces", "/api/v1/workloads", "/api/v1/pods", "/api/v1/services",
		"/api/v1/topology", "/api/v1/flows", "/api/v1/agents", "/api/v1/capabilities",
		"/api/v1/assets/manifest", "/api/v1/stream",
	}
	paths := make(map[string]*openapi.Operation)
	for _, path := range doc.GetPaths().GetPath() {
		name := path.GetName()
		if _, duplicate := paths[name]; duplicate {
			t.Fatalf("duplicate route %s", name)
		}
		op := path.GetValue().GetGet()
		if op == nil {
			t.Fatalf("missing GET %s", name)
		}
		paths[name] = op
	}
	if len(paths) != len(expected) {
		t.Fatalf("documented routes=%d want=%d", len(paths), len(expected))
	}
	for _, path := range expected {
		t.Run(path, func(t *testing.T) {
			op := paths[path]
			if op == nil {
				t.Fatal("missing documented route")
			}
			statuses := make(map[string]bool)
			for _, response := range op.GetResponses().GetResponseOrReference() {
				statuses[response.GetName()] = true
			}
			success := "200"
			if path == "/api/v1/stream" {
				success = "101"
			}
			if !statuses[success] {
				t.Fatalf("missing success status %s", success)
			}
			// A non-upgrade stream request must fail before starting goroutines.
			rec := httptest.NewRecorder()
			server.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			want := http.StatusOK
			if path == "/api/v1/stream" {
				want = http.StatusBadRequest
			}
			if rec.Code != want || !statuses[strconv.Itoa(rec.Code)] {
				t.Fatalf("runtime status=%d want=%d; documented=%v", rec.Code, want, statuses)
			}
			if !requiresSnapshotWork(path) {
				return
			}
			for i := 0; i < cap(server.workSlots); i++ {
				if !server.acquireWork() {
					t.Fatal("reserve work")
				}
			}
			defer func() {
				for i := 0; i < cap(server.workSlots); i++ {
					server.releaseWork()
				}
			}()
			rec = httptest.NewRecorder()
			server.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != http.StatusServiceUnavailable || !statuses["503"] {
				t.Fatalf("undocumented capacity behavior: status=%d", rec.Code)
			}
		})
	}
}
