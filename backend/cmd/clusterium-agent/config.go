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
	defaultHTTPAddr      = ":8081"
	defaultCgroupRoot    = "/sys/fs/cgroup"
	defaultSampleEvery   = uint32(1)
	defaultBatchInterval = 500 * time.Millisecond
	defaultMaxKeys       = 4096
)

// Config holds validated configuration for clusterium-agent.
type Config struct {
	HTTPAddr      string
	CoreAddr      string
	CAFile        string
	TokenFile     string
	PodUID        string
	NodeName      string
	CgroupRoot    string
	SampleEvery   uint32
	BatchInterval time.Duration
	MaxKeys       int
	PprofAddr     string
	ControlFile   string
}

func loadConfig(getenv func(string) string) (Config, error) {
	var errs []error

	cfg := Config{
		HTTPAddr:      optionalEnv(getenv, "HTTP_ADDR", defaultHTTPAddr, validateListenAddr, &errs),
		CoreAddr:      requiredEnv(getenv, "CORE_ADDR", validateDialAddr, &errs),
		CAFile:        requireEnv(getenv, "CA_FILE", &errs),
		TokenFile:     requireEnv(getenv, "TOKEN_FILE", &errs),
		PodUID:        requireEnv(getenv, "POD_UID", &errs),
		NodeName:      requireEnv(getenv, "NODE_NAME", &errs),
		CgroupRoot:    optionalEnv(getenv, "CGROUP_ROOT", defaultCgroupRoot, nil, &errs),
		SampleEvery:   parsePositiveSetting(getenv, "SAMPLE_EVERY", defaultSampleEvery, parseUint32, "a positive integer >= 1", &errs),
		BatchInterval: parsePositiveSetting(getenv, "BATCH_INTERVAL", defaultBatchInterval, time.ParseDuration, "a positive duration", &errs),
		MaxKeys:       parsePositiveSetting(getenv, "MAX_KEYS", defaultMaxKeys, strconv.Atoi, "a positive integer", &errs),
		PprofAddr:     optionalEnv(getenv, "PPROF_ADDR", "", validateLoopbackAddr, &errs),
		ControlFile:   optionalEnv(getenv, "CAPTURE_CONTROL_FILE", "", nil, &errs),
	}

	if cfg.MaxKeys > defaultMaxKeys {
		errs = append(errs, fmt.Errorf("MAX_KEYS exceeds %d", defaultMaxKeys))
	}
	if cfg.BatchInterval < 10*time.Millisecond || cfg.BatchInterval > time.Minute {
		errs = append(errs, errors.New("BATCH_INTERVAL must be between 10ms and 1m"))
	}
	for _, field := range []struct{ name, value string }{{"POD_UID", cfg.PodUID}, {"NODE_NAME", cfg.NodeName}} {
		if len(field.value) > 256 || strings.IndexFunc(field.value, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			errs = append(errs, fmt.Errorf("%s exceeds identity bounds", field.name))
		}
	}
	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}

	return cfg, nil
}

func requireEnv(getenv func(string) string, name string, errs *[]error) string {
	val := strings.TrimSpace(getenv(name))
	if val == "" {
		*errs = append(*errs, fmt.Errorf("%s is required", name))
	}
	return val
}

func requiredEnv(getenv func(string) string, name string, validate func(string) error, errs *[]error) string {
	val := requireEnv(getenv, name, errs)
	if val == "" || validate == nil {
		return val
	}
	if err := validate(val); err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %w", name, err))
	}
	return val
}

func optionalEnv(getenv func(string) string, name, fallback string, validate func(string) error, errs *[]error) string {
	val := strings.TrimSpace(getenv(name))
	if val == "" {
		return fallback
	}
	if validate != nil {
		if err := validate(val); err != nil {
			*errs = append(*errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	return val
}

func parsePositiveSetting[T ~int | ~uint32 | ~int64](
	getenv func(string) string,
	name string,
	fallback T,
	parse func(string) (T, error),
	label string,
	errs *[]error,
) T {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return fallback
	}
	v, err := parse(raw)
	if err != nil || v <= 0 {
		*errs = append(*errs, fmt.Errorf("%s must be %s, got %q", name, label, raw))
		return fallback
	}
	return v
}

func parseUint32(s string) (uint32, error) {
	v, err := strconv.ParseUint(s, 10, 32)
	return uint32(v), err
}

func validateListenAddr(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid host:port %q: %w", addr, err)
	}
	return validatePort(port)
}

func validateDialAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid host:port %q: %w", addr, err)
	}
	if strings.TrimSpace(host) == "" {
		return fmt.Errorf("host is required in %q", addr)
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
