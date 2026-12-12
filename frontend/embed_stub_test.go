//go:build !webui

package frontend

import "testing"

func TestDistFSStub(t *testing.T) {
	dist, err := DistFS()
	if err != nil {
		t.Fatalf("DistFS() error = %v", err)
	}
	if dist != nil {
		t.Fatalf("expected nil DistFS without webui tag, got %v", dist)
	}
}
