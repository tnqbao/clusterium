//go:build webui

package webui

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"
)

func TestDistFSWebUI(t *testing.T) {
	dist, err := DistFS()
	if err != nil || dist == nil {
		t.Fatalf("DistFS() returned %v, %v", dist, err)
	}
	index, err := fs.ReadFile(dist, "index.html")
	if err != nil || !bytes.Contains(index, []byte("Clusterium")) || !bytes.Contains(index, []byte("/_next/static/")) {
		t.Fatalf("expected the real dashboard and bundled resources: %v", err)
	}
	assertExportedFile(t, dist, "clusterium-icon.png", 0)
	raw, err := os.ReadFile("../../assets/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest []struct {
		File  string `json:"file"`
		Bytes int    `json:"bytes"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil || len(manifest) == 0 {
		t.Fatalf("expected a nonempty asset manifest: got %d entries (%v)", len(manifest), err)
	}
	sourceModels, err := os.ReadDir("../../../frontend/public/models")
	if err != nil || len(sourceModels) != len(manifest) {
		t.Fatalf("expected exactly %d source models: got %d (%v)", len(manifest), len(sourceModels), err)
	}
	models, err := fs.ReadDir(dist, "models")
	if err != nil || len(models) != len(manifest) {
		t.Fatalf("expected exactly %d models: got %d (%v)", len(manifest), len(models), err)
	}
	seenModels := make(map[string]bool, len(manifest))
	for _, model := range manifest {
		if model.File != path.Base(model.File) || !strings.HasSuffix(model.File, ".glb") || model.Bytes <= 0 || seenModels[model.File] {
			t.Fatalf("invalid manifest entry: %+v", model)
		}
		seenModels[model.File] = true
		assertExportedFile(t, dist, path.Join("models", model.File), model.Bytes)
	}
	var js, css bool
	err = fs.WalkDir(dist, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if name != "." && strings.HasPrefix(entry.Name(), ".") {
			t.Errorf("unexpected hidden dashboard export path %q", name)
		}
		if entry.IsDir() || !strings.HasPrefix(name, "_next/static/") {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() > 0 {
			js = js || strings.HasSuffix(name, ".js")
			css = css || strings.HasSuffix(name, ".css")
		}
		return nil
	})
	if err != nil || !js || !css {
		t.Fatalf("expected JS and CSS in _next/static: JS=%t CSS=%t (%v)", js, css, err)
	}
}

func assertExportedFile(t *testing.T, dist fs.FS, name string, size int) {
	t.Helper()
	exported, err := fs.ReadFile(dist, name)
	if err != nil {
		t.Fatalf("read embedded %s: %v", name, err)
	}
	source, err := os.ReadFile(path.Join("../../../frontend/public", name))
	if err != nil {
		t.Fatalf("read source %s: %v", name, err)
	}
	if len(exported) == 0 || (size > 0 && len(exported) != size) || !bytes.Equal(exported, source) {
		t.Fatalf("embedded %s differs from its source or manifest", name)
	}
}
