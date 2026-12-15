package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildOCIImageLayoutDigestsAndTarExecutable(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "clusterium-core")
	binPayload := []byte("#!/bin/sh\necho clusterium-core\n")
	if err := os.WriteFile(binPath, binPayload, 0o755); err != nil {
		t.Fatalf("write dummy binary: %v", err)
	}

	outDir := filepath.Join(tmpDir, "oci-core")
	res, err := BuildOCIImage(context.Background(), ImageConfig{
		BinaryPath: binPath,
		OutputDir:  outDir,
		Entrypoint: "/clusterium-core",
		Arch:       "arm64",
		OS:         "linux",
		Tag:        "dev",
	})
	if err != nil {
		t.Fatalf("BuildOCIImage failed: %v", err)
	}

	// Verify oci-layout file.
	layoutRaw, err := os.ReadFile(filepath.Join(outDir, "oci-layout"))
	if err != nil {
		t.Fatalf("read oci-layout: %v", err)
	}
	var layout ociLayout
	if err := json.Unmarshal(layoutRaw, &layout); err != nil {
		t.Fatalf("unmarshal oci-layout: %v", err)
	}
	if layout.ImageLayoutVersion != "1.0.0" {
		t.Fatalf("unexpected imageLayoutVersion: got %q, want %q", layout.ImageLayoutVersion, "1.0.0")
	}

	// Verify index.json.
	indexRaw, err := os.ReadFile(filepath.Join(outDir, "index.json"))
	if err != nil {
		t.Fatalf("read index.json: %v", err)
	}
	var idx ociIndex
	if err := json.Unmarshal(indexRaw, &idx); err != nil {
		t.Fatalf("unmarshal index.json: %v", err)
	}
	if idx.SchemaVersion != 2 || idx.MediaType != ociIndexMediaType {
		t.Fatalf("unexpected index header: %+v", idx)
	}
	if len(idx.Manifests) != 1 {
		t.Fatalf("expected 1 manifest in index, got %d", len(idx.Manifests))
	}

	manifestDesc := idx.Manifests[0]
	if manifestDesc.Digest != res.ManifestDigest || manifestDesc.Size != res.ManifestSize {
		t.Fatalf("index manifest descriptor mismatch: got %s (%d), want %s (%d)",
			manifestDesc.Digest, manifestDesc.Size, res.ManifestDigest, res.ManifestSize)
	}
	if manifestDesc.Platform == nil || manifestDesc.Platform.Architecture != "arm64" || manifestDesc.Platform.OS != "linux" {
		t.Fatalf("unexpected platform: %+v", manifestDesc.Platform)
	}
	if got := manifestDesc.Annotations[ociRefNameAnnotation]; got != "dev" {
		t.Fatalf("unexpected ref annotation: got %q, want %q", got, "dev")
	}

	// Verify manifest blob digest and contents.
	manifestRaw := readAndVerifyBlob(t, outDir, manifestDesc.Digest, manifestDesc.Size)
	var manifest ociManifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatalf("unmarshal manifest blob: %v", err)
	}
	if manifest.SchemaVersion != 2 || manifest.MediaType != ociManifestMediaType {
		t.Fatalf("unexpected manifest header: %+v", manifest)
	}
	if manifest.Config.Digest != res.ConfigDigest || manifest.Config.Size != res.ConfigSize {
		t.Fatalf("config descriptor mismatch")
	}
	if len(manifest.Layers) != 1 {
		t.Fatalf("expected 1 layer, got %d", len(manifest.Layers))
	}
	if manifest.Layers[0].Digest != res.LayerDigest || manifest.Layers[0].Size != res.LayerSize {
		t.Fatalf("layer descriptor mismatch")
	}

	// Verify config blob digest and contents.
	configRaw := readAndVerifyBlob(t, outDir, manifest.Config.Digest, manifest.Config.Size)
	var imgCfg ociImageConfig
	if err := json.Unmarshal(configRaw, &imgCfg); err != nil {
		t.Fatalf("unmarshal config blob: %v", err)
	}
	if imgCfg.Architecture != "arm64" || imgCfg.OS != "linux" {
		t.Fatalf("unexpected config platform: arch=%q os=%q", imgCfg.Architecture, imgCfg.OS)
	}
	if len(imgCfg.Config.Entrypoint) != 1 || imgCfg.Config.Entrypoint[0] != "/clusterium-core" {
		t.Fatalf("unexpected entrypoint: %v", imgCfg.Config.Entrypoint)
	}
	if imgCfg.Config.Labels["org.opencontainers.image.source"] != "https://github.com/tnqbao/clusterium" ||
		imgCfg.Config.Labels["org.opencontainers.image.version"] != "dev" {
		t.Fatalf("missing image provenance: %v", imgCfg.Config.Labels)
	}
	if imgCfg.RootFS.Type != "layers" || len(imgCfg.RootFS.DiffIDs) != 1 {
		t.Fatalf("unexpected rootfs: %+v", imgCfg.RootFS)
	}

	// Verify layer blob digest, gunzipped diff_id, and executable tar entry.
	layerRaw := readAndVerifyBlob(t, outDir, manifest.Layers[0].Digest, manifest.Layers[0].Size)
	gr, err := gzip.NewReader(bytes.NewReader(layerRaw))
	if err != nil {
		t.Fatalf("open gzip reader: %v", err)
	}
	defer gr.Close()

	tarBytes, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("read uncompressed tar: %v", err)
	}

	sum := sha256.Sum256(tarBytes)
	gotDiffID := "sha256:" + hex.EncodeToString(sum[:])
	if gotDiffID != imgCfg.RootFS.DiffIDs[0] {
		t.Fatalf("diff_id mismatch: got %s, want %s", gotDiffID, imgCfg.RootFS.DiffIDs[0])
	}

	tr := tar.NewReader(bytes.NewReader(tarBytes))
	hdr, err := tr.Next()
	if err != nil {
		t.Fatalf("read tar entry: %v", err)
	}
	if hdr.Name != "clusterium-core" {
		t.Fatalf("unexpected tar entry name: got %q, want %q", hdr.Name, "clusterium-core")
	}
	if hdr.Typeflag != tar.TypeReg {
		t.Fatalf("unexpected tar typeflag: got %v, want %v", hdr.Typeflag, tar.TypeReg)
	}
	if hdr.Mode&0o111 != 0o111 {
		t.Fatalf("tar entry is not executable: mode=%o", hdr.Mode)
	}
	if hdr.Mode&0o777 != 0o755 {
		t.Fatalf("unexpected tar entry mode: got %o, want 0755", hdr.Mode&0o777)
	}

	entryData, err := io.ReadAll(tr)
	if err != nil {
		t.Fatalf("read tar entry content: %v", err)
	}
	if !bytes.Equal(entryData, binPayload) {
		t.Fatalf("tar entry content mismatch")
	}
	if _, err := tr.Next(); err != io.EOF {
		t.Fatalf("expected single tar entry, got err=%v", err)
	}
}

func TestBuildOCIImageValidation(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	_, err := BuildOCIImage(context.Background(), ImageConfig{
		BinaryPath: filepath.Join(tmpDir, "missing"),
		OutputDir:  filepath.Join(tmpDir, "out"),
	})
	if err == nil {
		t.Fatal("expected error for missing binary, got nil")
	}

	emptyBin := filepath.Join(tmpDir, "empty")
	if err := os.WriteFile(emptyBin, nil, 0o755); err != nil {
		t.Fatalf("write empty binary: %v", err)
	}
	_, err = BuildOCIImage(context.Background(), ImageConfig{
		BinaryPath: emptyBin,
		OutputDir:  filepath.Join(tmpDir, "out"),
	})
	if err == nil {
		t.Fatal("expected error for empty binary, got nil")
	}

	validBin := filepath.Join(tmpDir, "valid-bin")
	if err := os.WriteFile(validBin, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatalf("write valid binary: %v", err)
	}

	unrelatedDir := filepath.Join(tmpDir, "unrelated")
	if err := os.MkdirAll(unrelatedDir, 0o755); err != nil {
		t.Fatalf("mkdir unrelated: %v", err)
	}
	if err := os.WriteFile(filepath.Join(unrelatedDir, "keep.txt"), []byte("important"), 0o644); err != nil {
		t.Fatalf("write unrelated file: %v", err)
	}
	if _, err := BuildOCIImage(context.Background(), ImageConfig{
		BinaryPath: validBin,
		OutputDir:  unrelatedDir,
	}); err == nil {
		t.Fatal("expected error for non-empty unrelated output directory, got nil")
	}

	symlinkTarget := filepath.Join(tmpDir, "symlink-target")
	if err := os.MkdirAll(symlinkTarget, 0o755); err != nil {
		t.Fatalf("mkdir symlink target: %v", err)
	}
	symlinkOut := filepath.Join(tmpDir, "symlink-out")
	if err := os.Symlink(symlinkTarget, symlinkOut); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	if _, err := BuildOCIImage(context.Background(), ImageConfig{
		BinaryPath: validBin,
		OutputDir:  symlinkOut,
	}); err == nil {
		t.Fatal("expected error for symlink output directory, got nil")
	}
}

func TestBuildOCIImageRebuildPreservesSentinel(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "clusterium-core")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\necho v1\n"), 0o755); err != nil {
		t.Fatalf("write binary v1: %v", err)
	}

	outDir := filepath.Join(tmpDir, "oci-core")
	cfg := ImageConfig{
		BinaryPath: binPath,
		OutputDir:  outDir,
		Entrypoint: "/clusterium-core",
		Arch:       "amd64",
		OS:         "linux",
		Tag:        "v1",
	}
	if _, err := BuildOCIImage(context.Background(), cfg); err != nil {
		t.Fatalf("initial BuildOCIImage failed: %v", err)
	}

	sentinelPath := filepath.Join(outDir, "sentinel.txt")
	sentinelContent := []byte("do-not-delete")
	if err := os.WriteFile(sentinelPath, sentinelContent, 0o644); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}

	if err := os.WriteFile(binPath, []byte("#!/bin/sh\necho v2\n"), 0o755); err != nil {
		t.Fatalf("write binary v2: %v", err)
	}
	cfg.Tag = "v2"
	res2, err := BuildOCIImage(context.Background(), cfg)
	if err != nil {
		t.Fatalf("rebuild BuildOCIImage failed: %v", err)
	}

	gotSentinel, err := os.ReadFile(sentinelPath)
	if err != nil {
		t.Fatalf("read sentinel after rebuild: %v", err)
	}
	if !bytes.Equal(gotSentinel, sentinelContent) {
		t.Fatalf("sentinel content mismatch: got %q, want %q", gotSentinel, sentinelContent)
	}
	readAndVerifyBlob(t, outDir, res2.ManifestDigest, res2.ManifestSize)
}

func readAndVerifyBlob(t *testing.T, outDir, digest string, expectedSize int64) []byte {
	t.Helper()
	if !strings.HasPrefix(digest, "sha256:") {
		t.Fatalf("unsupported digest format: %q", digest)
	}
	hexSum := strings.TrimPrefix(digest, "sha256:")
	blobPath := filepath.Join(outDir, "blobs", "sha256", hexSum)
	data, err := os.ReadFile(blobPath)
	if err != nil {
		t.Fatalf("read blob %s: %v", blobPath, err)
	}
	if int64(len(data)) != expectedSize {
		t.Fatalf("blob %s size mismatch: got %d, want %d", digest, len(data), expectedSize)
	}
	actual := sha256.Sum256(data)
	actualHex := hex.EncodeToString(actual[:])
	if actualHex != hexSum {
		t.Fatalf("blob %s sha256 mismatch: got %s", digest, actualHex)
	}
	return data
}

func TestRejectUnsafeEntrypoint(t *testing.T) {
	for _, entry := range []string{"/", "/../escape", "/bin/../agent", "//agent", "/agent/", "/bin/./agent", "/bin\\agent", "/agent\n"} {
		if err := validateEntrypoint(entry); err == nil {
			t.Errorf("accepted unsafe entrypoint %q", entry)
		}
	}
	for _, entry := range []string{"/agent", "/bin/agent"} {
		if err := validateEntrypoint(entry); err != nil {
			t.Errorf("rejected %q: %v", entry, err)
		}
	}
}

func TestRejectOversizedBinary(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "binary"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(maxBinaryBytes + 1); err != nil {
		t.Fatal(err)
	}
	if _, err := readRegularBinary(f.Name()); err == nil {
		t.Fatal("oversized binary accepted")
	}
}

func TestRejectSymlinkedBlobDirectory(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "binary")
	if err := os.WriteFile(binary, []byte("test"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, nested := range []bool{false, true} {
		out := t.TempDir()
		outside := t.TempDir()
		if err := os.WriteFile(filepath.Join(out, "oci-layout"), []byte(`{"imageLayoutVersion":"1.0.0"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(out, "blobs")
		if nested {
			if err := os.Mkdir(link, 0o755); err != nil {
				t.Fatal(err)
			}
			link = filepath.Join(link, "sha256")
		}
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		if _, err := BuildOCIImage(context.Background(), ImageConfig{BinaryPath: binary, OutputDir: out}); err == nil {
			t.Fatal("symlinked blob directory accepted")
		}
		entries, err := os.ReadDir(outside)
		if err != nil || len(entries) != 0 {
			t.Fatalf("outside directory modified: %v %v", entries, err)
		}
	}
}
