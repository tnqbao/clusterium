//go:build webui

package frontend

import (
	"io/fs"
	"testing"
)

func TestDistFSWebUI(t *testing.T) {
	dist, err := DistFS()
	if err != nil {
		t.Fatalf("DistFS() error = %v", err)
	}
	if dist == nil {
		t.Fatal("DistFS() returned nil with webui tag")
	}
	if _, err := fs.Stat(dist, "index.html"); err != nil {
		t.Fatalf("expected index.html in embedded dist: %v", err)
	}
}
