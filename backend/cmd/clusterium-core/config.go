package main

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPAddr      = "127.0.0.1:8080"
	defaultFlowTTL       = 5 * time.Minute
	defaultBatchInterval = 500 * time.Millisecond
	defaultMaxEntities   = 50000
	defaultMaxFlows      = 150000
	defaultReplaySize    = 8192
)

// Config holds validated configuration for clusterium-core.
type Config struct {
	HTTPAddr            string
	GRPCAddr            string
	TLSCertFile         string
	TLSKeyFile          string
	AgentNamespace      string
	AgentServiceAccount string
	WatchNamespace      string
	DiscoverGatewayAPI  bool
	DiscoverRollouts    bool
	FlowTTL             time.Duration
	BatchInterval       time.Duration
	Kubeconfig          string
	KubeContext         string
	AssetOverrides      string
	MaxEntities         int
	MaxFlows            int
	ReplaySize          int
	PprofAddr           string
}

func loadConfig(getenv func(string) string) (Config, error) {
	var errs []error
	appendErr := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}

	httpAddr, err := parseListenAddrOrDefault(getenv("HTTP_ADDR"), defaultHTTPAddr, "HTTP_ADDR")
	appendErr(err)

	grpcCfg, grpcErrs := loadGRPCConfig(getenv)
	errs = append(errs, grpcErrs...)

	flowTTL, err := parsePositiveDuration(getenv("FLOW_TTL"), defaultFlowTTL, "FLOW_TTL")
	appendErr(err)

	batchInterval, err := parsePositiveDuration(getenv("BATCH_INTERVAL"), defaultBatchInterval, "BATCH_INTERVAL")
	appendErr(err)

	maxEntities, err := parsePositiveInt(getenv("MAX_ENTITIES"), defaultMaxEntities, "MAX_ENTITIES")
	appendErr(err)

	maxFlows, err := parsePositiveInt(getenv("MAX_FLOWS"), defaultMaxFlows, "MAX_FLOWS")
	appendErr(err)

	replaySize, err := parsePositiveInt(getenv("REPLAY_SIZE"), defaultReplaySize, "REPLAY_SIZE")
	appendErr(err)

	pprofAddr, err := parseOptionalLoopbackAddr(getenv("PPROF_ADDR"), "PPROF_ADDR")
	appendErr(err)

	discoverGatewayAPI, err := parseOptionalBool(getenv("DISCOVER_GATEWAY_API"), "DISCOVER_GATEWAY_API")
	appendErr(err)
	discoverRollouts, err := parseOptionalBool(getenv("DISCOVER_ROLLOUTS"), "DISCOVER_ROLLOUTS")
	appendErr(err)

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}

	return Config{
		HTTPAddr:            httpAddr,
		GRPCAddr:            grpcCfg.addr,
		TLSCertFile:         grpcCfg.tlsCertFile,
		TLSKeyFile:          grpcCfg.tlsKeyFile,
		AgentNamespace:      grpcCfg.agentNamespace,
		AgentServiceAccount: grpcCfg.agentServiceAccount,
		WatchNamespace:      strings.TrimSpace(getenv("WATCH_NAMESPACE")),
		DiscoverGatewayAPI:  discoverGatewayAPI,
		DiscoverRollouts:    discoverRollouts,
		FlowTTL:             flowTTL,
		BatchInterval:       batchInterval,
		Kubeconfig:          strings.TrimSpace(getenv("KUBECONFIG")),
		KubeContext:         strings.TrimSpace(getenv("KUBE_CONTEXT")),
		AssetOverrides:      strings.TrimSpace(getenv("ASSET_OVERRIDES")),
		MaxEntities:         maxEntities,
		MaxFlows:            maxFlows,
		ReplaySize:          replaySize,
		PprofAddr:           pprofAddr,
	}, nil
}

type grpcConfig struct {
	addr                string
	tlsCertFile         string
	tlsKeyFile          string
	agentNamespace      string
	agentServiceAccount string
}

func loadGRPCConfig(getenv func(string) string) (grpcConfig, []error) {
	cfg := grpcConfig{
		addr:                strings.TrimSpace(getenv("GRPC_ADDR")),
		tlsCertFile:         strings.TrimSpace(getenv("TLS_CERT_FILE")),
		tlsKeyFile:          strings.TrimSpace(getenv("TLS_KEY_FILE")),
		agentNamespace:      strings.TrimSpace(getenv("AGENT_NAMESPACE")),
		agentServiceAccount: strings.TrimSpace(getenv("AGENT_SERVICE_ACCOUNT")),
	}

	var errs []error
	if cfg.addr == "" {
		if (cfg.tlsCertFile != "") != (cfg.tlsKeyFile != "") {
			errs = append(errs, errors.New("TLS_CERT_FILE and TLS_KEY_FILE must both be set when either is provided"))
		}
		return cfg, errs
	}

	if err := validateListenAddr(cfg.addr); err != nil {
		errs = append(errs, fmt.Errorf("GRPC_ADDR: %w", err))
	}
	if cfg.tlsCertFile == "" {
		errs = append(errs, errors.New("TLS_CERT_FILE is required when GRPC_ADDR is set"))
	}
	if cfg.tlsKeyFile == "" {
		errs = append(errs, errors.New("TLS_KEY_FILE is required when GRPC_ADDR is set"))
	}
	if cfg.agentNamespace == "" {
		errs = append(errs, errors.New("AGENT_NAMESPACE is required when GRPC_ADDR is set"))
	}
	if cfg.agentServiceAccount == "" {
		errs = append(errs, errors.New("AGENT_SERVICE_ACCOUNT is required when GRPC_ADDR is set"))
	}
	return cfg, errs
}

func parseListenAddrOrDefault(raw, fallback, name string) (string, error) {
	addr := strings.TrimSpace(raw)
	if addr == "" {
		return fallback, nil
	}
	if err := validateListenAddr(addr); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return addr, nil
}

func parseOptionalLoopbackAddr(raw, name string) (string, error) {
	addr := strings.TrimSpace(raw)
	if addr == "" {
		return "", nil
	}
	if err := validateLoopbackAddr(addr); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return addr, nil
}

func parsePositiveDuration(raw string, fallback time.Duration, name string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration, got %q", name, raw)
	}
	return d, nil
}

func parsePositiveInt(raw string, fallback int, name string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer, got %q", name, raw)
	}
	return v, nil
}

func validateListenAddr(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid host:port %q: %w", addr, err)
	}
	return validatePort(port)
}

func validateLoopbackAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid host:port %q: %w", addr, err)
	}
	if err := validatePort(port); err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("must bind to a loopback IP address, got %q", host)
	}
	return nil
}

func validatePort(port string) error {
	p, err := strconv.Atoi(port)
	if err != nil || p < 0 || p > 65535 {
		return fmt.Errorf("invalid port %q", port)
	}
	return nil
}

// parseOptionalBool treats an unset option as disabled.
func parseOptionalBool(raw, name string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	default:
		return false, fmt.Errorf("%s must be true or false", name)
	}
}
