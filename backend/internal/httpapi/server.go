package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

const (
	defaultInterval       = 500 * time.Millisecond
	defaultMaxSubscribers = 64
	defaultSendBuffer     = 16
	defaultWriteWait      = 5 * time.Second
	defaultPongWait       = 30 * time.Second
	defaultPingPeriod     = 15 * time.Second
	defaultDeltaBatch     = 500
	maxWSReadBytes        = 4096
	maxSnapshotWork       = 4
)

// Store provides point-in-time snapshots and incremental deltas.
type Store interface {
	Snapshot() model.Snapshot
	Cursor() (string, uint64)
	Since(epoch string, after uint64, limit int) ([]model.Delta, bool)
}

// Server serves Clusterium's HTTP REST, Prometheus metrics, and WebSocket APIs.
type Server struct {
	store        Store
	status       func() map[string]bool
	manifest     []byte
	extraMetrics func() string
	interval     time.Duration
	staticFS     fs.FS
	staticMux    *http.ServeMux
	mux          *http.ServeMux

	wsSubscribers atomic.Int64
	wsDrops       atomic.Uint64
	workRejects   atomic.Uint64
	workSlots     chan struct{}

	maxSubscribers int64
	sendBuffer     int
	writeWait      time.Duration
	pongWait       time.Duration
	pingPeriod     time.Duration
	deltaBatch     int
}

// New constructs a Server implementing http.Handler.
func New(store Store, status func() map[string]bool, manifest []byte, extraMetrics func() string, interval time.Duration) *Server {
	return NewWithStaticFS(store, status, manifest, extraMetrics, interval, nil)
}

// NewWithStaticFS constructs a Server implementing http.Handler with optional static frontend serving.
func NewWithStaticFS(store Store, status func() map[string]bool, manifest []byte, extraMetrics func() string, interval time.Duration, staticFS fs.FS) *Server {
	if interval <= 0 {
		interval = defaultInterval
	}
	manifestCopy := make([]byte, len(manifest))
	copy(manifestCopy, manifest)

	s := &Server{
		store:          store,
		status:         status,
		manifest:       manifestCopy,
		extraMetrics:   extraMetrics,
		interval:       interval,
		staticFS:       staticFS,
		mux:            http.NewServeMux(),
		maxSubscribers: defaultMaxSubscribers,
		sendBuffer:     defaultSendBuffer,
		writeWait:      defaultWriteWait,
		pongWait:       defaultPongWait,
		pingPeriod:     defaultPingPeriod,
		deltaBatch:     defaultDeltaBatch,
		workSlots:      make(chan struct{}, maxSnapshotWork),
	}
	s.registerRoutes()
	if staticFS != nil {
		s.staticMux = http.NewServeMux()
		s.staticMux.HandleFunc("GET /", s.handleStatic)
	}
	return s
}

// ServeHTTP dispatches HTTP requests to the registered routes.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if requiresSnapshotWork(r.URL.Path) {
		if !s.acquireWork() {
			s.workRejects.Add(1)
			writeError(w, http.StatusServiceUnavailable, "snapshot capacity exceeded")
			return
		}
		defer s.releaseWork()
	}
	// Keep API and operational routing independent of the optional frontend.
	if s.staticMux != nil && !isReservedPath(path.Clean("/"+r.URL.Path)) {
		s.staticMux.ServeHTTP(w, r)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func requiresSnapshotWork(path string) bool {
	return path == "/metrics" || (strings.HasPrefix(path, "/api/v1/") && path != "/api/v1/stream" && path != "/api/v1/assets/manifest")
}

func (s *Server) acquireWork() bool {
	select {
	case s.workSlots <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *Server) releaseWork() { <-s.workSlots }

func (s *Server) ready(resources map[string]bool) bool {
	if !isPodsSynced(resources) {
		return false
	}
	for _, ok := range resources {
		if !ok {
			return false
		}
	}
	if h, ok := s.store.(interface{ Healthy() bool }); ok && !h.Healthy() {
		return false
	}
	return true
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /readyz", s.handleReadyz)
	s.mux.HandleFunc("GET /metrics", s.handleMetrics)
	s.mux.HandleFunc("GET /api/v1/cluster", s.handleCluster)
	s.mux.HandleFunc("GET /api/v1/nodes", s.handleNodes)
	s.mux.HandleFunc("GET /api/v1/namespaces", s.handleNamespaces)
	s.mux.HandleFunc("GET /api/v1/workloads", s.handleWorkloads)
	s.mux.HandleFunc("GET /api/v1/pods", s.handlePods)
	s.mux.HandleFunc("GET /api/v1/services", s.handleServices)
	s.mux.HandleFunc("GET /api/v1/topology", s.handleTopology)
	s.mux.HandleFunc("GET /api/v1/flows", s.handleFlows)
	s.mux.HandleFunc("GET /api/v1/agents", s.handleAgents)
	s.mux.HandleFunc("GET /api/v1/capabilities", s.handleCapabilities)
	s.mux.HandleFunc("GET /api/v1/assets/manifest", s.handleManifest)
	s.mux.HandleFunc("GET /api/v1/stream", s.handleStream)
}

// StatusResponse represents health or readiness status.
type StatusResponse struct {
	Status    string          `json:"status"`
	Ready     bool            `json:"ready"`
	Resources map[string]bool `json:"resources,omitempty"`
}

// ClusterCounts holds entity and graph counts for the cluster summary.
type ClusterCounts struct {
	Entities   int `json:"entities"`
	Nodes      int `json:"nodes"`
	Namespaces int `json:"namespaces"`
	Workloads  int `json:"workloads"`
	Pods       int `json:"pods"`
	Services   int `json:"services"`
	Edges      int `json:"edges"`
	Flows      int `json:"flows"`
	Agents     int `json:"agents"`
}

// ClusterSummary represents the /api/v1/cluster response DTO.
type ClusterSummary struct {
	Epoch    string        `json:"epoch"`
	Sequence uint64        `json:"sequence"`
	Ready    bool          `json:"ready"`
	Counts   ClusterCounts `json:"counts"`
}

// CapabilitiesResponse represents /api/v1/capabilities discovery state.
type CapabilitiesResponse struct {
	Ready     bool            `json:"ready"`
	Resources map[string]bool `json:"resources"`
	Agents    []model.Agent   `json:"agents"`
}

// ListResponse is the paginated envelope returned by list endpoints.
type ListResponse[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

// ErrorResponse represents a JSON error payload.
type ErrorResponse struct {
	Error string `json:"error"`
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, StatusResponse{
		Status: "ok",
		Ready:  true,
	})
}

func (s *Server) handleReadyz(w http.ResponseWriter, _ *http.Request) {
	res := s.getStatus()
	ready := s.ready(res)
	code := http.StatusOK
	statusText := "ready"
	if !ready {
		code = http.StatusServiceUnavailable
		statusText = "not_ready"
	}
	writeJSON(w, code, StatusResponse{
		Status:    statusText,
		Ready:     ready,
		Resources: res,
	})
}

func (s *Server) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	start := time.Now()
	snap := s.snapshot()
	snapDur := time.Since(start).Seconds()

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	var b strings.Builder
	writeGauge(&b, "clusterium_entities_total", "Current number of entities in snapshot.", float64(len(snap.Entities)))
	writeGauge(&b, "clusterium_edges_total", "Current number of edges in snapshot.", float64(len(snap.Edges)))
	writeGauge(&b, "clusterium_flows_total", "Current number of aggregated flows in snapshot.", float64(len(snap.Flows)))
	writeGauge(&b, "clusterium_agents_total", "Current number of reporting agents in snapshot.", float64(len(snap.Agents)))
	writeGauge(&b, "clusterium_snapshot_duration_seconds", "Time spent generating the snapshot in seconds.", snapDur)
	writeGauge(&b, "clusterium_ws_subscribers", "Current number of active WebSocket stream subscribers.", float64(s.wsSubscribers.Load()))
	writeCounter(&b, "clusterium_ws_drops_total", "Total number of dropped WebSocket messages due to slow consumers.", float64(s.wsDrops.Load()))
	writeCounter(&b, "clusterium_snapshot_work_rejected_total", "Total snapshot API requests rejected at capacity.", float64(s.workRejects.Load()))
	writeGauge(&b, "go_goroutines", "Number of goroutines that currently exist.", float64(runtime.NumGoroutine()))
	writeGauge(&b, "go_memstats_alloc_bytes", "Number of bytes allocated and still in use.", float64(ms.Alloc))
	writeGauge(&b, "go_memstats_heap_inuse_bytes", "Number of heap bytes that are in use.", float64(ms.HeapInuse))
	writeGauge(&b, "go_memstats_sys_bytes", "Number of bytes obtained from system.", float64(ms.Sys))

	if s.extraMetrics != nil {
		if extra := s.extraMetrics(); extra != "" {
			b.WriteString(extra)
			if !strings.HasSuffix(extra, "\n") {
				b.WriteByte('\n')
			}
		}
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func (s *Server) handleCluster(w http.ResponseWriter, _ *http.Request) {
	snap := s.snapshot()
	counts := ClusterCounts{
		Entities: len(snap.Entities),
		Edges:    len(snap.Edges),
		Flows:    len(snap.Flows),
		Agents:   len(snap.Agents),
	}
	for _, e := range snap.Entities {
		switch {
		case strings.EqualFold(e.Kind, "Node"):
			counts.Nodes++
		case strings.EqualFold(e.Kind, "Namespace"):
			counts.Namespaces++
		case strings.EqualFold(e.Kind, "Pod"):
			counts.Pods++
		case strings.EqualFold(e.Kind, "Service"):
			counts.Services++
		case isWorkloadKind(e.Kind):
			counts.Workloads++
		}
	}
	writeJSON(w, http.StatusOK, ClusterSummary{
		Epoch:    snap.Epoch,
		Sequence: snap.Sequence,
		Ready:    s.ready(s.getStatus()),
		Counts:   counts,
	})
}

func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	s.handleEntityList(w, r, func(e model.Entity) bool {
		return strings.EqualFold(e.Kind, "Node")
	})
}

func (s *Server) handleNamespaces(w http.ResponseWriter, r *http.Request) {
	s.handleEntityList(w, r, func(e model.Entity) bool {
		return strings.EqualFold(e.Kind, "Namespace")
	})
}

func (s *Server) handleWorkloads(w http.ResponseWriter, r *http.Request) {
	s.handleEntityList(w, r, func(e model.Entity) bool {
		return isWorkloadKind(e.Kind)
	})
}

func (s *Server) handlePods(w http.ResponseWriter, r *http.Request) {
	s.handleEntityList(w, r, func(e model.Entity) bool {
		return strings.EqualFold(e.Kind, "Pod")
	})
}

func (s *Server) handleServices(w http.ResponseWriter, r *http.Request) {
	s.handleEntityList(w, r, func(e model.Entity) bool {
		return strings.EqualFold(e.Kind, "Service")
	})
}

func (s *Server) handleEntityList(w http.ResponseWriter, r *http.Request, kindMatch func(model.Entity) bool) {
	params, err := parseFilterParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	snap := s.snapshot()
	filtered := filterEntities(snap.Entities, params, kindMatch)
	writeJSON(w, http.StatusOK, paginate(filtered, params.offset, params.limit))
}

func (s *Server) handleTopology(w http.ResponseWriter, r *http.Request) {
	params, err := parseFilterParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	snap := s.snapshot()
	filtered := filterTopology(snap, params)
	writeJSON(w, http.StatusOK, filtered)
}

func (s *Server) handleFlows(w http.ResponseWriter, r *http.Request) {
	params, err := parseFilterParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	snap := s.snapshot()
	filtered := filterFlows(snap, params)
	writeJSON(w, http.StatusOK, paginate(filtered, params.offset, params.limit))
}

func (s *Server) handleAgents(w http.ResponseWriter, r *http.Request) {
	params, err := parseFilterParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	snap := s.snapshot()
	filtered := filterAgents(snap.Agents, params)
	writeJSON(w, http.StatusOK, paginate(filtered, params.offset, params.limit))
}

func (s *Server) handleCapabilities(w http.ResponseWriter, _ *http.Request) {
	res := s.getStatus()
	snap := s.snapshot()
	agents := snap.Agents
	if agents == nil {
		agents = []model.Agent{}
	} else {
		sort.Slice(agents, func(i, j int) bool {
			return agents[i].ID < agents[j].ID
		})
	}
	writeJSON(w, http.StatusOK, CapabilitiesResponse{
		Ready:     s.ready(res),
		Resources: res,
		Agents:    agents,
	})
}

func (s *Server) handleManifest(w http.ResponseWriter, _ *http.Request) {
	payload := s.manifest
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func (s *Server) snapshot() model.Snapshot {
	if s.store == nil {
		return model.Snapshot{}
	}
	return s.store.Snapshot()
}

func (s *Server) getStatus() map[string]bool {
	if s.status == nil {
		return map[string]bool{}
	}
	raw := s.status()
	out := make(map[string]bool, len(raw))
	for k, v := range raw {
		out[k] = v
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"internal encoding error"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, ErrorResponse{Error: msg})
}

func writeGauge(b *strings.Builder, name, help string, val float64) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s gauge\n%s %g\n", name, help, name, name, val)
}

func writeCounter(b *strings.Builder, name, help string, val float64) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s counter\n%s %g\n", name, help, name, name, val)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	if strings.ContainsRune(r.URL.Path, '\\') {
		http.NotFound(w, r)
		return
	}
	clean := path.Clean("/" + r.URL.Path)
	if isReservedPath(clean) {
		http.NotFound(w, r)
		return
	}
	rel := strings.TrimPrefix(clean, "/")
	if hasDotSegment(rel) {
		http.NotFound(w, r)
		return
	}

	targetPath, file, info, ok := resolveStaticFile(s.staticFS, rel)
	if !ok {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = file.Close() }()

	rs, ok := file.(io.ReadSeeker)
	if !ok {
		// Embedded assets are seekable; reject unsupported files without buffering them.
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", staticContentType(targetPath))
	w.Header().Set("Cache-Control", staticCacheControl(targetPath))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, targetPath, info.ModTime(), rs)
}

func isReservedPath(cleanPath string) bool {
	for _, prefix := range []string{"/api", "/metrics", "/healthz", "/readyz"} {
		if cleanPath == prefix || strings.HasPrefix(cleanPath, prefix+"/") {
			return true
		}
	}
	return false
}

func hasDotSegment(rel string) bool {
	if rel == "" {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

func resolveStaticFile(staticFS fs.FS, rel string) (string, fs.File, fs.FileInfo, bool) {
	if rel == "" {
		return openRegularFile(staticFS, "index.html")
	}
	info, err := fs.Stat(staticFS, rel)
	if err == nil {
		if !info.IsDir() {
			return openRegularFile(staticFS, rel)
		}
		return openRegularFile(staticFS, path.Join(rel, "index.html"))
	}
	if path.Ext(rel) == "" {
		return openRegularFile(staticFS, rel+".html")
	}
	return "", nil, nil, false
}

func openRegularFile(staticFS fs.FS, target string) (string, fs.File, fs.FileInfo, bool) {
	f, err := staticFS.Open(target)
	if err != nil {
		return "", nil, nil, false
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return "", nil, nil, false
	}
	return target, f, info, true
}

func staticCacheControl(targetPath string) string {
	if !strings.HasPrefix(targetPath, "_next/static/") {
		return "no-cache"
	}
	if isVersionedNextStatic(targetPath) {
		return "public, max-age=31536000, immutable"
	}
	return "no-cache"
}

func isVersionedNextStatic(targetPath string) bool {
	rel := strings.TrimPrefix(targetPath, "_next/static/")
	base := path.Base(rel)
	if (base == "_buildManifest.js" || base == "_ssgManifest.js") && strings.Count(rel, "/") == 1 {
		return true
	}

	stem := strings.TrimSuffix(base, path.Ext(base))
	if isHexHash(stem) {
		return true
	}
	if idx := strings.LastIndexAny(stem, "-."); idx >= 0 {
		return isHexHash(stem[idx+1:])
	}
	return false
}

func isHexHash(s string) bool {
	if len(s) < 6 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func staticContentType(targetPath string) string {
	ext := strings.ToLower(path.Ext(targetPath))
	switch ext {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json", ".map":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".glb":
		return "model/gltf-binary"
	case ".gltf":
		return "model/gltf+json"
	case ".txt":
		return "text/plain; charset=utf-8"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}
