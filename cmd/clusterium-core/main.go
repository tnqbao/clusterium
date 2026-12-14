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
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	v1 "github.com/tnqbao/clusterium/api/proto/v1"
	"github.com/tnqbao/clusterium/assets"
	"github.com/tnqbao/clusterium/frontend"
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
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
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

	restCfg, err := loadKubeConfig(cfg.Kubeconfig, cfg.KubeContext)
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

type coreServers struct {
	httpSrv  *http.Server
	httpLis  net.Listener
	pprofSrv *http.Server
	pprofLis net.Listener
	grpcSrv  *grpc.Server
	grpcLis  net.Listener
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

	store, engine := buildCoreState(cfg, dynClient, discClient, classifier, log)

	var aggDurationNanos atomic.Uint64
	wrappedIngest := func(agent model.Agent, flows []model.Flow) {
		start := time.Now()
		store.Ingest(agent, flows)
		aggDurationNanos.Store(uint64(time.Since(start).Nanoseconds()))
	}

	servers, agentBinder, err := listenCoreServers(
		ctx, cfg, restCfg, dynClient, store, engine, wrappedIngest, &aggDurationNanos, log,
	)
	if err != nil {
		return err
	}

	errCh := make(chan error, 4)
	startServers(servers, errCh, log)

	var wg sync.WaitGroup
	startWorkers(ctx, &wg, errCh, engine, agentBinder, store, cfg.FlowTTL)

	return waitAndShutdown(ctx, cancel, errCh, servers, &wg, log)
}

func buildCoreState(
	cfg Config,
	dynClient dynamic.Interface,
	discClient discovery.DiscoveryInterface,
	classifier state.Classifier,
	log *slog.Logger,
) (*state.Store, *discengine.Engine) {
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
	engine := discengine.NewWithOptionalAPIs(
		dynClient,
		discClient,
		cfg.WatchNamespace,
		store.Upsert,
		store.Delete,
		log,
		discengine.OptionalAPIs{Gateway: cfg.DiscoverGatewayAPI, Rollouts: cfg.DiscoverRollouts},
	)
	return store, engine
}

func listenCoreServers(
	ctx context.Context,
	cfg Config,
	restCfg *rest.Config,
	dynClient dynamic.Interface,
	store *state.Store,
	engine *discengine.Engine,
	ingestFn func(model.Agent, []model.Flow),
	aggDurationNanos *atomic.Uint64,
	log *slog.Logger,
) (*coreServers, *agentPodBinder, error) {
	servers := &coreServers{}

	var (
		ingestSrv   *ingest.Server
		agentBinder *agentPodBinder
	)
	if cfg.GRPCAddr != "" {
		var err error
		servers.grpcSrv, servers.grpcLis, ingestSrv, agentBinder, err = setupGRPC(
			cfg, restCfg, dynClient, store, ingestFn, log,
		)
		if err != nil {
			return nil, nil, err
		}
	}

	extraMetrics := func() string {
		return formatExtraMetrics(engine, store, ingestSrv, aggDurationNanos)
	}
	staticFS, err := frontend.DistFS()
	if err != nil {
		closeListeners(servers.grpcLis)
		return nil, nil, fmt.Errorf("load embedded frontend: %w", err)
	}
	apiSrv := httpapi.NewWithStaticFS(store, engine.Status, assets.Manifest(), extraMetrics, cfg.BatchInterval, staticFS)

	servers.httpLis, err = net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		closeListeners(servers.grpcLis)
		return nil, nil, fmt.Errorf("listen HTTP %s: %w", cfg.HTTPAddr, err)
	}
	servers.httpSrv = newHTTPServer(ctx, cfg.HTTPAddr, apiSrv)

	if cfg.PprofAddr != "" {
		servers.pprofLis, err = net.Listen("tcp", cfg.PprofAddr)
		if err != nil {
			closeListeners(servers.httpLis, servers.grpcLis)
			return nil, nil, fmt.Errorf("listen pprof %s: %w", cfg.PprofAddr, err)
		}
		servers.pprofSrv = newHTTPServer(ctx, cfg.PprofAddr, newPprofMux())
	}

	return servers, agentBinder, nil
}

func setupGRPC(
	cfg Config,
	restCfg *rest.Config,
	dynClient dynamic.Interface,
	store *state.Store,
	ingestFn func(model.Agent, []model.Flow),
	log *slog.Logger,
) (*grpc.Server, net.Listener, *ingest.Server, *agentPodBinder, error) {
	k8sHTTPClient, err := rest.HTTPClientFor(restCfg)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("create kubernetes http client for auth: %w", err)
	}

	bindFn := store.Bind
	var agentBinder *agentPodBinder
	if cfg.WatchNamespace != "" && cfg.WatchNamespace != cfg.AgentNamespace {
		agentBinder = newAgentPodBinderWithLimit(dynClient, cfg.AgentNamespace, cfg.MaxEntities, log)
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
	ingestSrv := ingest.New(verifier.Verify, ingestFn)

	cert, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("load gRPC TLS key pair: %w", err)
	}
	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}

	grpcLis, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("listen gRPC %s: %w", cfg.GRPCAddr, err)
	}

	grpcSrv := grpc.NewServer(
		grpc.Creds(credentials.NewTLS(tlsCfg)),
		grpc.MaxConcurrentStreams(maxGRPCStreams),
		grpc.MaxRecvMsgSize(maxGRPCMsgBytes),
		grpc.MaxSendMsgSize(maxGRPCMsgBytes),
	)
	v1.RegisterTelemetryServer(grpcSrv, ingestSrv)
	return grpcSrv, grpcLis, ingestSrv, agentBinder, nil
}

func closeListeners(listeners ...net.Listener) {
	for _, lis := range listeners {
		if lis != nil {
			_ = lis.Close()
		}
	}
}

func startServers(s *coreServers, errCh chan<- error, log *slog.Logger) {
	go func() {
		log.Info("core http server listening", "addr", s.httpLis.Addr().String())
		if err := s.httpSrv.Serve(s.httpLis); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()

	if s.pprofSrv != nil {
		go func() {
			log.Info("core pprof server listening", "addr", s.pprofLis.Addr().String())
			if err := s.pprofSrv.Serve(s.pprofLis); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("pprof server: %w", err)
			}
		}()
	}

	if s.grpcSrv != nil {
		go func() {
			log.Info("core grpc server listening", "addr", s.grpcLis.Addr().String())
			if err := s.grpcSrv.Serve(s.grpcLis); err != nil {
				errCh <- fmt.Errorf("grpc server: %w", err)
			}
		}()
	}
}

func startWorkers(
	ctx context.Context,
	wg *sync.WaitGroup,
	errCh chan<- error,
	engine *discengine.Engine,
	agentBinder *agentPodBinder,
	store *state.Store,
	flowTTL time.Duration,
) {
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
		runPruneLoop(ctx, store, flowTTL)
	}()
}

func waitAndShutdown(
	ctx context.Context,
	cancel context.CancelFunc,
	errCh <-chan error,
	s *coreServers,
	wg *sync.WaitGroup,
	log *slog.Logger,
) error {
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

	shutdownHTTP(shutdownCtx, "http", s.httpSrv, log)
	shutdownHTTP(shutdownCtx, "pprof", s.pprofSrv, log)
	shutdownGRPC(shutdownCtx, s.grpcSrv, log)
	waitForWorkers(shutdownCtx, wg, log)

	return runErr
}

func shutdownHTTP(ctx context.Context, name string, srv *http.Server, log *slog.Logger) {
	if srv == nil {
		return
	}
	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Warn(name+" server shutdown error", "error", err)
	}
}

func shutdownGRPC(ctx context.Context, srv *grpc.Server, log *slog.Logger) {
	if srv == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		srv.GracefulStop()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		log.Warn("grpc graceful stop timed out, forcing stop")
		srv.Stop()
	}
}

func waitForWorkers(ctx context.Context, wg *sync.WaitGroup, log *slog.Logger) {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		log.Info("core shutdown complete")
	case <-ctx.Done():
		log.Warn("core shutdown timed out waiting for workers")
	}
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

func loadKubeConfig(kubeconfigPath, contextName string) (*rest.Config, error) {
	if contextName != "" {
		rules := clientcmd.NewDefaultClientConfigLoadingRules()
		// A read-only context selection must not copy legacy kubeconfig files.
		rules.MigrationRules = nil
		if kubeconfigPath != "" {
			rules.Precedence = filepath.SplitList(kubeconfigPath)
		}
		overrides := &clientcmd.ConfigOverrides{CurrentContext: contextName}
		raw, err := rules.Load()
		if err != nil {
			return nil, fmt.Errorf("load kubeconfig for context %q: %w", contextName, err)
		}
		selected, ok := raw.Contexts[contextName]
		if !ok || selected == nil || selected.Cluster == "" {
			return nil, fmt.Errorf("kubeconfig context %q is missing or has no cluster", contextName)
		}
		cluster, ok := raw.Clusters[selected.Cluster]
		if !ok || cluster == nil || cluster.Server == "" {
			return nil, fmt.Errorf("kubeconfig context %q has no API server", contextName)
		}
		return clientcmd.NewNonInteractiveClientConfig(*raw, contextName, overrides, rules).ClientConfig()
	}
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
