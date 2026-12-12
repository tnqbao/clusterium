package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	v1 "github.com/tnqbao/clusterium/api/proto/v1"
	"github.com/tnqbao/clusterium/assets"
	"github.com/tnqbao/clusterium/internal/auth"
	"github.com/tnqbao/clusterium/internal/classification"
	discengine "github.com/tnqbao/clusterium/internal/discovery"
	"github.com/tnqbao/clusterium/internal/httpapi"
	"github.com/tnqbao/clusterium/internal/identity"
	"github.com/tnqbao/clusterium/internal/ingest"
	"github.com/tnqbao/clusterium/internal/lifecycle"
	"github.com/tnqbao/clusterium/internal/model"
	"github.com/tnqbao/clusterium/internal/state"
	"github.com/tnqbao/clusterium/internal/topology"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	shutdownTimeout      = 10 * time.Second
	defaultPruneInterval = 30 * time.Second
	httpReadHeader       = 5 * time.Second
	httpReadTimeout      = 10 * time.Second
	httpWriteTimeout     = 10 * time.Second
	httpIdleTimeout      = 60 * time.Second
	identityHistoryLimit = 8
	maxGRPCStreams       = 1024
	maxGRPCMsgBytes      = 4 << 20 // 4 MiB
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		log.Error("invalid core configuration", "error", err)
		os.Exit(1)
	}

	overrides, err := loadAssetOverrides(cfg.AssetOverrides)
	if err != nil {
		log.Error("failed to load asset overrides", "path", cfg.AssetOverrides, "error", err)
		os.Exit(1)
	}

	classifier, err := classification.New(overrides)
	if err != nil {
		log.Error("failed to initialize classifier", "error", err)
		os.Exit(1)
	}

	restCfg, err := loadKubeConfig(cfg.Kubeconfig)
	if err != nil {
		log.Error("failed to load kubernetes configuration", "error", err)
		os.Exit(1)
	}

	dynClient, err := dynamic.NewForConfig(restCfg)
	if err != nil {
		log.Error("failed to create kubernetes dynamic client", "error", err)
		os.Exit(1)
	}

	discClient, err := discovery.NewDiscoveryClientForConfig(restCfg)
	if err != nil {
		log.Error("failed to create kubernetes discovery client", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg, restCfg, dynClient, discClient, classifier, log); err != nil {
		log.Error("core exited with error", "error", err)
		os.Exit(1)
	}
}

func run(
	ctx context.Context,
	cfg Config,
	restCfg *rest.Config,
	dynClient dynamic.Interface,
	discClient discovery.DiscoveryInterface,
	classifier state.Classifier,
	log *slog.Logger,
) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	store := state.New(
		topology.New(),
		identity.New(identityHistoryLimit, cfg.FlowTTL),
		classifier,
		lifecycle.Changes,
		cfg.MaxEntities,
		cfg.MaxFlows,
		cfg.ReplaySize,
		cfg.FlowTTL,
	)

	engine := discengine.New(
		dynClient,
		discClient,
		cfg.WatchNamespace,
		store.Upsert,
		store.Delete,
		log,
	)

	var aggDurationNanos atomic.Uint64
	wrappedIngest := func(agent model.Agent, flows []model.Flow) {
		start := time.Now()
		store.Ingest(agent, flows)
		aggDurationNanos.Store(uint64(time.Since(start).Nanoseconds()))
	}

	var (
		grpcSrv     *grpc.Server
		grpcLis     net.Listener
		ingestSrv   *ingest.Server
		agentBinder *agentPodBinder
	)

	if cfg.GRPCAddr != "" {
		k8sHTTPClient, err := rest.HTTPClientFor(restCfg)
		if err != nil {
			return fmt.Errorf("create kubernetes http client for auth: %w", err)
		}

		bindFn := store.Bind
		if cfg.WatchNamespace != "" && cfg.WatchNamespace != cfg.AgentNamespace {
			agentBinder = newAgentPodBinder(dynClient, cfg.AgentNamespace, log)
			bindFn = agentBinder.Bind
			log.Info("watch namespace differs from agent namespace; using dedicated agent pod binder",
				"watch_namespace", cfg.WatchNamespace,
				"agent_namespace", cfg.AgentNamespace,
			)
		}

		verifier := auth.New(
			k8sHTTPClient,
			restCfg.Host,
			cfg.AgentNamespace,
			cfg.AgentServiceAccount,
			bindFn,
		)
		ingestSrv = ingest.New(verifier.Verify, wrappedIngest)

		cert, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
		if err != nil {
			return fmt.Errorf("load gRPC TLS key pair: %w", err)
		}
		tlsCfg := &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}

		grpcLis, err = net.Listen("tcp", cfg.GRPCAddr)
		if err != nil {
			return fmt.Errorf("listen gRPC %s: %w", cfg.GRPCAddr, err)
		}

		grpcSrv = grpc.NewServer(
			grpc.Creds(credentials.NewTLS(tlsCfg)),
			grpc.MaxConcurrentStreams(maxGRPCStreams),
			grpc.MaxRecvMsgSize(maxGRPCMsgBytes),
			grpc.MaxSendMsgSize(maxGRPCMsgBytes),
		)
		v1.RegisterTelemetryServer(grpcSrv, ingestSrv)
	}

	extraMetrics := func() string {
		return formatExtraMetrics(engine, store, ingestSrv, &aggDurationNanos)
	}

	apiSrv := httpapi.New(store, engine.Status, assets.Manifest(), extraMetrics, cfg.BatchInterval)
	httpSrv := newHTTPServer(ctx, cfg.HTTPAddr, apiSrv)
	httpLis, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		if grpcLis != nil {
			_ = grpcLis.Close()
		}
		return fmt.Errorf("listen HTTP %s: %w", cfg.HTTPAddr, err)
	}

	var (
		pprofSrv *http.Server
		pprofLis net.Listener
	)
	if cfg.PprofAddr != "" {
		pprofLis, err = net.Listen("tcp", cfg.PprofAddr)
		if err != nil {
			_ = httpLis.Close()
			if grpcLis != nil {
				_ = grpcLis.Close()
			}
			return fmt.Errorf("listen pprof %s: %w", cfg.PprofAddr, err)
		}
		pprofSrv = newHTTPServer(ctx, cfg.PprofAddr, newPprofMux())
	}

	errCh := make(chan error, 4)

	go func() {
		log.Info("core http server listening", "addr", httpLis.Addr().String())
		if err := httpSrv.Serve(httpLis); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()

	if pprofSrv != nil {
		go func() {
			log.Info("core pprof server listening", "addr", pprofLis.Addr().String())
			if err := pprofSrv.Serve(pprofLis); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("pprof server: %w", err)
			}
		}()
	}

	if grpcSrv != nil {
		go func() {
			log.Info("core grpc server listening", "addr", grpcLis.Addr().String())
			if err := grpcSrv.Serve(grpcLis); err != nil {
				errCh <- fmt.Errorf("grpc server: %w", err)
			}
		}()
	}

	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := engine.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			errCh <- fmt.Errorf("discovery engine: %w", err)
		}
	}()

	if agentBinder != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			agentBinder.Run(ctx)
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		runPruneLoop(ctx, store, cfg.FlowTTL)
	}()

	var runErr error
	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case err := <-errCh:
		runErr = err
		log.Error("fatal component error, shutting down", "error", err)
		cancel()
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer shutdownCancel()

	if err := httpSrv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.Canceled) {
		log.Warn("http server shutdown error", "error", err)
	}
	if pprofSrv != nil {
		if err := pprofSrv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.Canceled) {
			log.Warn("pprof server shutdown error", "error", err)
		}
	}
	if grpcSrv != nil {
		grpcDone := make(chan struct{})
		go func() {
			grpcSrv.GracefulStop()
			close(grpcDone)
		}()
		select {
		case <-grpcDone:
		case <-shutdownCtx.Done():
			log.Warn("grpc graceful stop timed out, forcing stop")
			grpcSrv.Stop()
		}
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		log.Info("core shutdown complete")
	case <-shutdownCtx.Done():
		log.Warn("core shutdown timed out waiting for workers")
	}

	return runErr
}

func loadAssetOverrides(path string) (map[string]string, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	var overrides map[string]string
	if err := json.Unmarshal(raw, &overrides); err != nil {
		return nil, fmt.Errorf("decode JSON: %w", err)
	}
	return overrides, nil
}

func loadKubeConfig(kubeconfigPath string) (*rest.Config, error) {
	if kubeconfigPath != "" {
		return clientcmd.BuildConfigFromFlags("", kubeconfigPath)
	}
	cfg, err := rest.InClusterConfig()
	if err == nil {
		return cfg, nil
	}
	if !errors.Is(err, rest.ErrNotInCluster) {
		return nil, err
	}
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		loadingRules,
		&clientcmd.ConfigOverrides{},
	).ClientConfig()
}

func runPruneLoop(ctx context.Context, store *state.Store, ttl time.Duration) {
	interval := defaultPruneInterval
	if ttl > 0 && ttl < interval {
		interval = ttl
	}
	if interval <= 0 {
		interval = time.Second
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			store.Prune(now.UTC())
		}
	}
}

func formatExtraMetrics(
	engine *discengine.Engine,
	store *state.Store,
	ingestSrv *ingest.Server,
	aggDurationNanos *atomic.Uint64,
) string {
	var b strings.Builder

	fmt.Fprintf(&b, "# HELP clusterium_discovery_errors_total Total discovery and watch/normalize errors.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_discovery_errors_total counter\n")
	fmt.Fprintf(&b, "clusterium_discovery_errors_total %d\n", engine.Errors())

	status := engine.Status()
	resources := make([]string, 0, len(status))
	for res := range status {
		resources = append(resources, res)
	}
	sort.Strings(resources)

	fmt.Fprintf(&b, "# HELP clusterium_discovery_resource_synced Whether each tracked Kubernetes resource informer has synced (1 = synced, 0 = not synced).\n")
	fmt.Fprintf(&b, "# TYPE clusterium_discovery_resource_synced gauge\n")
	for _, res := range resources {
		val := 0
		if status[res] {
			val = 1
		}
		fmt.Fprintf(&b, "clusterium_discovery_resource_synced{resource=%q} %d\n", escapePromLabel(res), val)
	}

	fmt.Fprintf(&b, "# HELP clusterium_store_dropped_total Total items dropped or evicted by the state store.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_store_dropped_total counter\n")
	fmt.Fprintf(&b, "clusterium_store_dropped_total %d\n", store.Dropped())

	var accepted, gaps uint64
	if ingestSrv != nil {
		accepted = ingestSrv.Accepted()
		gaps = ingestSrv.Gaps()
	}

	fmt.Fprintf(&b, "# HELP clusterium_ingest_accepted_total Total flow records accepted by gRPC ingest.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_ingest_accepted_total counter\n")
	fmt.Fprintf(&b, "clusterium_ingest_accepted_total %d\n", accepted)

	fmt.Fprintf(&b, "# HELP clusterium_ingest_gaps_total Total sequence gaps detected by gRPC ingest.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_ingest_gaps_total counter\n")
	fmt.Fprintf(&b, "clusterium_ingest_gaps_total %d\n", gaps)

	var aggSec float64
	if aggDurationNanos != nil {
		aggSec = float64(aggDurationNanos.Load()) / 1e9
	}
	fmt.Fprintf(&b, "# HELP clusterium_ingest_aggregation_duration_seconds Duration of the latest ingest aggregation call in seconds.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_ingest_aggregation_duration_seconds gauge\n")
	fmt.Fprintf(&b, "clusterium_ingest_aggregation_duration_seconds %g\n", aggSec)

	return b.String()
}

type agentPodBinding struct {
	nodeName       string
	serviceAccount string
	phase          string
	terminating    bool
}

type agentPodBinder struct {
	client    dynamic.Interface
	namespace string
	log       *slog.Logger

	mu   sync.RWMutex
	pods map[string]agentPodBinding
}

func newAgentPodBinder(client dynamic.Interface, namespace string, log *slog.Logger) *agentPodBinder {
	return &agentPodBinder{
		client:    client,
		namespace: namespace,
		log:       log,
		pods:      make(map[string]agentPodBinding),
	}
}

func (b *agentPodBinder) Run(ctx context.Context) {
	podsGVR := schema.GroupVersionResource{Group: "", Version: "v1", Resource: "pods"}
	lw := &cache.ListWatch{
		ListFunc: func(opts metav1.ListOptions) (runtime.Object, error) {
			return b.client.Resource(podsGVR).Namespace(b.namespace).List(ctx, opts)
		},
		WatchFunc: func(opts metav1.ListOptions) (watch.Interface, error) {
			return b.client.Resource(podsGVR).Namespace(b.namespace).Watch(ctx, opts)
		},
	}

	inf := cache.NewSharedIndexInformer(lw, &unstructured.Unstructured{}, 0, cache.Indexers{})
	if err := inf.SetWatchErrorHandler(func(_ *cache.Reflector, err error) {
		b.log.Warn("agent pod binder watch error", "namespace", b.namespace, "err", err)
	}); err != nil {
		b.log.Warn("failed to set agent pod binder watch error handler", "err", err)
	}

	if _, err := inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			b.upsert(obj)
		},
		UpdateFunc: func(_, newObj any) {
			b.upsert(newObj)
		},
		DeleteFunc: func(obj any) {
			b.delete(obj)
		},
	}); err != nil {
		b.log.Warn("failed to add agent pod binder event handler", "err", err)
	}

	inf.Run(ctx.Done())
}

func (b *agentPodBinder) upsert(obj any) {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok || u == nil {
		return
	}
	ent, err := discengine.Normalize(u)
	if err != nil || ent.UID == "" || ent.Kind != "Pod" {
		return
	}
	b.mu.Lock()
	b.pods[ent.UID] = agentPodBinding{
		nodeName:       ent.NodeName,
		serviceAccount: ent.ServiceAccount,
		phase:          ent.Phase,
		terminating:    ent.Terminating,
	}
	b.mu.Unlock()
}

func (b *agentPodBinder) delete(obj any) {
	if tombstone, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		obj = tombstone.Obj
	}
	u, ok := obj.(*unstructured.Unstructured)
	if !ok || u == nil {
		return
	}
	uid := string(u.GetUID())
	if uid == "" {
		return
	}
	b.mu.Lock()
	delete(b.pods, uid)
	b.mu.Unlock()
}

func (b *agentPodBinder) Bind(uid, node, sa string) bool {
	if uid == "" || node == "" || sa == "" {
		return false
	}
	b.mu.RLock()
	pod, ok := b.pods[uid]
	b.mu.RUnlock()
	if !ok {
		return false
	}
	return !pod.terminating &&
		pod.phase == "Running" &&
		pod.nodeName == node &&
		pod.serviceAccount == sa
}

func newHTTPServer(ctx context.Context, addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeader,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
}

func newPprofMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	return mux
}

func escapePromLabel(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return strings.ReplaceAll(v, `"`, `\"`)
}
