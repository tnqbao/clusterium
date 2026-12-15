package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const (
	maxBinaryBytes        int64 = 128 << 20
	ociLayoutVersion            = "1.0.0"
	ociIndexMediaType           = "application/vnd.oci.image.index.v1+json"
	ociManifestMediaType        = "application/vnd.oci.image.manifest.v1+json"
	ociConfigMediaType          = "application/vnd.oci.image.config.v1+json"
	ociLayerGzipMediaType       = "application/vnd.oci.image.layer.v1.tar+gzip"
	ociRefNameAnnotation        = "org.opencontainers.image.ref.name"
)

// ImageConfig defines the inputs for building a single-binary scratch OCI image layout.
type ImageConfig struct {
	BinaryPath string
	OutputDir  string
	Entrypoint string
	Arch       string
	OS         string
	Tag        string
}

// ImageResult reports the generated OCI layout digests and sizes.
type ImageResult struct {
	ManifestDigest string
	ManifestSize   int64
	ConfigDigest   string
	ConfigSize     int64
	LayerDigest    string
	LayerSize      int64
	DiffID         string
}

type ociLayout struct {
	ImageLayoutVersion string `json:"imageLayoutVersion"`
}

type ociPlatform struct {
	Architecture string `json:"architecture"`
	OS           string `json:"os"`
}

type ociDescriptor struct {
	MediaType   string            `json:"mediaType"`
	Digest      string            `json:"digest"`
	Size        int64             `json:"size"`
	Platform    *ociPlatform      `json:"platform,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

type ociIndex struct {
	SchemaVersion int             `json:"schemaVersion"`
	MediaType     string          `json:"mediaType"`
	Manifests     []ociDescriptor `json:"manifests"`
}

type ociManifest struct {
	SchemaVersion int             `json:"schemaVersion"`
	MediaType     string          `json:"mediaType"`
	Config        ociDescriptor   `json:"config"`
	Layers        []ociDescriptor `json:"layers"`
}

type ociImageConfigBody struct {
	Entrypoint []string          `json:"Entrypoint,omitempty"`
	Labels     map[string]string `json:"Labels,omitempty"`
}

type ociRootFS struct {
	Type    string   `json:"type"`
	DiffIDs []string `json:"diff_ids"`
}

type ociImageConfig struct {
	Architecture string             `json:"architecture"`
	OS           string             `json:"os"`
	Config       ociImageConfigBody `json:"config"`
	RootFS       ociRootFS          `json:"rootfs"`
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	var cfg ImageConfig
	flag.StringVar(&cfg.BinaryPath, "binary", "", "path to static binary")
	flag.StringVar(&cfg.OutputDir, "output", "", "output OCI layout directory")
	flag.StringVar(&cfg.Entrypoint, "entrypoint", "", "container entrypoint path (defaults to /<binary-name>)")
	flag.StringVar(&cfg.Arch, "arch", "", "target OCI architecture (defaults to GOARCH or runtime.GOARCH)")
	flag.StringVar(&cfg.OS, "os", "linux", "target OCI OS")
	flag.StringVar(&cfg.Tag, "tag", "dev", "OCI image reference tag annotation")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	res, err := BuildOCIImage(ctx, cfg)
	if err != nil {
		logger.Error("failed to build OCI image layout", slog.String("error", err.Error()))
		os.Exit(1)
	}

	logger.Info("built OCI image layout",
		slog.String("output", cfg.OutputDir),
		slog.String("arch", resolveArch(cfg.Arch)),
		slog.String("tag", resolveTag(cfg.Tag)),
		slog.String("manifest_digest", res.ManifestDigest),
		slog.String("layer_digest", res.LayerDigest),
	)
}

// BuildOCIImage packages a static binary into a standard OCI image layout directory.
func BuildOCIImage(ctx context.Context, cfg ImageConfig) (*ImageResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.BinaryPath) == "" {
		return nil, errors.New("binary path is required")
	}
	outputDir := filepath.Clean(strings.TrimSpace(cfg.OutputDir))
	if outputDir == "" || outputDir == "." || outputDir == string(filepath.Separator) {
		return nil, fmt.Errorf("invalid output directory %q", cfg.OutputDir)
	}

	entrypoint := resolveEntrypoint(cfg.Entrypoint, cfg.BinaryPath)
	if err := validateEntrypoint(entrypoint); err != nil {
		return nil, err
	}
	arch := resolveArch(cfg.Arch)
	targetOS := resolveOS(cfg.OS)
	tag := resolveTag(cfg.Tag)

	binData, err := readRegularBinary(cfg.BinaryPath)
	if err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	tarBytes, err := buildDeterministicTar(strings.TrimPrefix(entrypoint, "/"), binData)
	if err != nil {
		return nil, fmt.Errorf("build tar layer: %w", err)
	}
	diffID := sha256Digest(tarBytes)

	gzipBytes, err := compressGzip(tarBytes)
	if err != nil {
		return nil, fmt.Errorf("compress layer: %w", err)
	}

	if err := prepareOutputDir(outputDir); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(outputDir)
	if err != nil {
		return nil, fmt.Errorf("open output directory: %w", err)
	}
	defer root.Close()
	if err := ensureBlobDirectories(root); err != nil {
		return nil, err
	}

	layerDigest, layerSize, err := writeBlob(root, gzipBytes)
	if err != nil {
		return nil, fmt.Errorf("write layer blob: %w", err)
	}

	imgConfig := ociImageConfig{
		Architecture: arch,
		OS:           targetOS,
		Config: ociImageConfigBody{
			Entrypoint: []string{entrypoint},
			Labels: map[string]string{
				"org.opencontainers.image.source":  "https://github.com/tnqbao/clusterium",
				"org.opencontainers.image.version": tag,
			},
		},
		RootFS: ociRootFS{
			Type:    "layers",
			DiffIDs: []string{diffID},
		},
	}
	configBytes, err := json.Marshal(imgConfig)
	if err != nil {
		return nil, fmt.Errorf("marshal image config: %w", err)
	}
	configDigest, configSize, err := writeBlob(root, configBytes)
	if err != nil {
		return nil, fmt.Errorf("write config blob: %w", err)
	}

	manifest := ociManifest{
		SchemaVersion: 2,
		MediaType:     ociManifestMediaType,
		Config: ociDescriptor{
			MediaType: ociConfigMediaType,
			Digest:    configDigest,
			Size:      configSize,
		},
		Layers: []ociDescriptor{
			{
				MediaType: ociLayerGzipMediaType,
				Digest:    layerDigest,
				Size:      layerSize,
			},
		},
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("marshal manifest: %w", err)
	}
	manifestDigest, manifestSize, err := writeBlob(root, manifestBytes)
	if err != nil {
		return nil, fmt.Errorf("write manifest blob: %w", err)
	}

	layoutBytes, err := json.Marshal(ociLayout{ImageLayoutVersion: ociLayoutVersion})
	if err != nil {
		return nil, fmt.Errorf("marshal oci-layout: %w", err)
	}
	if err := writeFileAtomic(root, "oci-layout", layoutBytes, 0o644); err != nil {
		return nil, fmt.Errorf("write oci-layout: %w", err)
	}

	index := ociIndex{
		SchemaVersion: 2,
		MediaType:     ociIndexMediaType,
		Manifests: []ociDescriptor{
			{
				MediaType: ociManifestMediaType,
				Digest:    manifestDigest,
				Size:      manifestSize,
				Platform: &ociPlatform{
					Architecture: arch,
					OS:           targetOS,
				},
				Annotations: map[string]string{
					ociRefNameAnnotation: tag,
				},
			},
		},
	}
	indexBytes, err := json.Marshal(index)
	if err != nil {
		return nil, fmt.Errorf("marshal index.json: %w", err)
	}
	if err := writeFileAtomic(root, "index.json", indexBytes, 0o644); err != nil {
		return nil, fmt.Errorf("write index.json: %w", err)
	}

	return &ImageResult{
		ManifestDigest: manifestDigest,
		ManifestSize:   manifestSize,
		ConfigDigest:   configDigest,
		ConfigSize:     configSize,
		LayerDigest:    layerDigest,
		LayerSize:      layerSize,
		DiffID:         diffID,
	}, nil
}

func resolveEntrypoint(entrypoint, binaryPath string) string {
	ep := strings.TrimSpace(entrypoint)
	if ep == "" {
		ep = "/" + filepath.Base(binaryPath)
	}
	if !strings.HasPrefix(ep, "/") {
		ep = "/" + ep
	}
	return ep
}

func validateEntrypoint(entrypoint string) error {
	if entrypoint == "/" || path.Clean(entrypoint) != entrypoint || strings.Contains(entrypoint, "\\") {
		return errors.New("entrypoint must be a canonical absolute container file path")
	}
	for _, r := range entrypoint {
		if r < 32 || r == 127 {
			return errors.New("entrypoint contains a control character")
		}
	}
	return nil
}

func resolveArch(arch string) string {
	if a := strings.TrimSpace(arch); a != "" {
		return a
	}
	if a := strings.TrimSpace(os.Getenv("GOARCH")); a != "" {
		return a
	}
	return runtime.GOARCH
}

func resolveOS(targetOS string) string {
	if s := strings.TrimSpace(targetOS); s != "" {
		return s
	}
	return "linux"
}

func resolveTag(tag string) string {
	if t := strings.TrimSpace(tag); t != "" {
		return t
	}
	return "dev"
}

func readRegularBinary(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat binary %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("binary %q is not a regular file", path)
	}
	if info.Size() <= 0 || info.Size() > maxBinaryBytes {
		return nil, fmt.Errorf("binary %q must contain 1 to %d bytes", path, maxBinaryBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open binary %q: %w", path, err)
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat opened binary: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxBinaryBytes {
		return nil, errors.New("opened binary is not a regular file within the size limit")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBinaryBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read binary %q: %w", path, err)
	}
	if len(data) == 0 || int64(len(data)) > maxBinaryBytes {
		return nil, errors.New("binary content is outside size limit")
	}
	return data, nil
}

func buildDeterministicTar(entryName string, content []byte) ([]byte, error) {
	if entryName == "" {
		return nil, errors.New("tar entry name cannot be empty")
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	hdr := &tar.Header{
		Typeflag: tar.TypeReg,
		Name:     entryName,
		Size:     int64(len(content)),
		Mode:     0o755,
		Uid:      0,
		Gid:      0,
		ModTime:  time.Unix(0, 0).UTC(),
		Format:   tar.FormatPAX,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return nil, err
	}
	if _, err := tw.Write(content); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func compressGzip(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	gw.Header.ModTime = time.Unix(0, 0).UTC()
	gw.Header.OS = 255 // unknown / platform-independent
	if _, err := gw.Write(data); err != nil {
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sha256Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func prepareOutputDir(outputDir string) error {
	info, err := os.Lstat(outputDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(outputDir, 0o755); err != nil {
				return fmt.Errorf("create output directory: %w", err)
			}
			return nil
		}
		return fmt.Errorf("stat output directory %q: %w", outputDir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("output directory %q must not be a symlink", outputDir)
	}
	if !info.IsDir() {
		return fmt.Errorf("output path %q is not a directory", outputDir)
	}
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return fmt.Errorf("read output directory %q: %w", outputDir, err)
	}
	if len(entries) == 0 {
		return nil
	}
	layoutInfo, err := os.Lstat(filepath.Join(outputDir, "oci-layout"))
	if err != nil || !layoutInfo.Mode().IsRegular() {
		return fmt.Errorf("output directory %q is non-empty and not an existing OCI layout", outputDir)
	}
	return nil
}

// Reject symlinked blob directories in existing layouts, and confine all
// writes to the opened output root even if a directory is replaced.
func ensureBlobDirectories(root *os.Root) error {
	for _, dir := range []string{"blobs", "blobs/sha256"} {
		if err := root.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("create blob directory %s: %w", dir, err)
		}
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("invalid blob directory %s", dir)
		}
	}
	return nil
}

func writeFileAtomic(root *os.Root, name string, data []byte, perm os.FileMode) error {
	var suffix [16]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return err
	}
	tmpPath := filepath.Join(filepath.Dir(name), ".tmp-"+hex.EncodeToString(suffix[:]))
	tmp, err := root.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	defer root.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return root.Rename(tmpPath, name)
}

func writeBlob(root *os.Root, data []byte) (string, int64, error) {
	sum := sha256.Sum256(data)
	hexSum := hex.EncodeToString(sum[:])
	blobPath := filepath.Join("blobs", "sha256", hexSum)
	if err := writeFileAtomic(root, blobPath, data, 0o644); err != nil {
		return "", 0, err
	}
	return "sha256:" + hexSum, int64(len(data)), nil
}
