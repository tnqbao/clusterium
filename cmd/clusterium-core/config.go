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
	FlowTTL             time.Duration
	BatchInterval       time.Duration
	Kubeconfig          string
	AssetOverrides      string
	MaxEntities         int
	MaxFlows            int
	ReplaySize          int
	PprofAddr           string
}

func loadConfig(getenv func(string) string) (Config, error) {
	var errs []error

	httpAddr := strings.TrimSpace(getenv("HTTP_ADDR"))
	if httpAddr == "" {
		httpAddr = defaultHTTPAddr
	} else if err := validateListenAddr(httpAddr); err != nil {
		errs = append(errs, fmt.Errorf("HTTP_ADDR: %w", err))
	}

	grpcAddr := strings.TrimSpace(getenv("GRPC_ADDR"))
	if grpcAddr != "" {
		if err := validateListenAddr(grpcAddr); err != nil {
			errs = append(errs, fmt.Errorf("GRPC_ADDR: %w", err))
		}
	}

	tlsCertFile := strings.TrimSpace(getenv("TLS_CERT_FILE"))
	tlsKeyFile := strings.TrimSpace(getenv("TLS_KEY_FILE"))
	agentNamespace := strings.TrimSpace(getenv("AGENT_NAMESPACE"))
	agentServiceAccount := strings.TrimSpace(getenv("AGENT_SERVICE_ACCOUNT"))

	if grpcAddr != "" {
		if tlsCertFile == "" {
			errs = append(errs, errors.New("TLS_CERT_FILE is required when GRPC_ADDR is set"))
		}
		if tlsKeyFile == "" {
			errs = append(errs, errors.New("TLS_KEY_FILE is required when GRPC_ADDR is set"))
		}
		if agentNamespace == "" {
			errs = append(errs, errors.New("AGENT_NAMESPACE is required when GRPC_ADDR is set"))
		}
		if agentServiceAccount == "" {
			errs = append(errs, errors.New("AGENT_SERVICE_ACCOUNT is required when GRPC_ADDR is set"))
		}
	} else if (tlsCertFile != "") != (tlsKeyFile != "") {
		errs = append(errs, errors.New("TLS_CERT_FILE and TLS_KEY_FILE must both be set when either is provided"))
	}

	watchNamespace := strings.TrimSpace(getenv("WATCH_NAMESPACE"))

	flowTTL, err := parsePositiveDuration(getenv("FLOW_TTL"), defaultFlowTTL, "FLOW_TTL")
	if err != nil {
		errs = append(errs, err)
	}

	batchInterval, err := parsePositiveDuration(getenv("BATCH_INTERVAL"), defaultBatchInterval, "BATCH_INTERVAL")
	if err != nil {
		errs = append(errs, err)
	}

	kubeconfig := strings.TrimSpace(getenv("KUBECONFIG"))
	assetOverrides := strings.TrimSpace(getenv("ASSET_OVERRIDES"))

	maxEntities, err := parsePositiveInt(getenv("MAX_ENTITIES"), defaultMaxEntities, "MAX_ENTITIES")
	if err != nil {
		errs = append(errs, err)
	}

	maxFlows, err := parsePositiveInt(getenv("MAX_FLOWS"), defaultMaxFlows, "MAX_FLOWS")
	if err != nil {
		errs = append(errs, err)
	}

	replaySize, err := parsePositiveInt(getenv("REPLAY_SIZE"), defaultReplaySize, "REPLAY_SIZE")
	if err != nil {
		errs = append(errs, err)
	}

	pprofAddr := strings.TrimSpace(getenv("PPROF_ADDR"))
	if pprofAddr != "" {
		if err := validateLoopbackAddr(pprofAddr); err != nil {
			errs = append(errs, fmt.Errorf("PPROF_ADDR: %w", err))
		}
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}

	return Config{
		HTTPAddr:            httpAddr,
		GRPCAddr:            grpcAddr,
		TLSCertFile:         tlsCertFile,
		TLSKeyFile:          tlsKeyFile,
		AgentNamespace:      agentNamespace,
		AgentServiceAccount: agentServiceAccount,
		WatchNamespace:      watchNamespace,
		FlowTTL:             flowTTL,
		BatchInterval:       batchInterval,
		Kubeconfig:          kubeconfig,
		AssetOverrides:      assetOverrides,
		MaxEntities:         maxEntities,
		MaxFlows:            maxFlows,
		ReplaySize:          replaySize,
		PprofAddr:           pprofAddr,
	}, nil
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
