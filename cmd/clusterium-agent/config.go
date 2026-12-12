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
}

func loadConfig(getenv func(string) string) (Config, error) {
	var errs []error

	httpAddr := strings.TrimSpace(getenv("HTTP_ADDR"))
	if httpAddr == "" {
		httpAddr = defaultHTTPAddr
	} else if err := validateListenAddr(httpAddr); err != nil {
		errs = append(errs, fmt.Errorf("HTTP_ADDR: %w", err))
	}

	coreAddr := strings.TrimSpace(getenv("CORE_ADDR"))
	if coreAddr == "" {
		errs = append(errs, errors.New("CORE_ADDR is required"))
	} else if err := validateDialAddr(coreAddr); err != nil {
		errs = append(errs, fmt.Errorf("CORE_ADDR: %w", err))
	}

	caFile := strings.TrimSpace(getenv("CA_FILE"))
	if caFile == "" {
		errs = append(errs, errors.New("CA_FILE is required"))
	}

	tokenFile := strings.TrimSpace(getenv("TOKEN_FILE"))
	if tokenFile == "" {
		errs = append(errs, errors.New("TOKEN_FILE is required"))
	}

	podUID := strings.TrimSpace(getenv("POD_UID"))
	if podUID == "" {
		errs = append(errs, errors.New("POD_UID is required"))
	}

	nodeName := strings.TrimSpace(getenv("NODE_NAME"))
	if nodeName == "" {
		errs = append(errs, errors.New("NODE_NAME is required"))
	}

	cgroupRoot := strings.TrimSpace(getenv("CGROUP_ROOT"))
	if cgroupRoot == "" {
		cgroupRoot = defaultCgroupRoot
	}

	sampleEvery := defaultSampleEvery
	if raw := strings.TrimSpace(getenv("SAMPLE_EVERY")); raw != "" {
		v, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || v == 0 {
			errs = append(errs, fmt.Errorf("SAMPLE_EVERY must be a positive integer >= 1, got %q", raw))
		} else {
			sampleEvery = uint32(v)
		}
	}

	batchInterval := defaultBatchInterval
	if raw := strings.TrimSpace(getenv("BATCH_INTERVAL")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("BATCH_INTERVAL must be a positive duration, got %q", raw))
		} else {
			batchInterval = d
		}
	}

	maxKeys := defaultMaxKeys
	if raw := strings.TrimSpace(getenv("MAX_KEYS")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			errs = append(errs, fmt.Errorf("MAX_KEYS must be a positive integer, got %q", raw))
		} else {
			maxKeys = v
		}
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
		HTTPAddr:      httpAddr,
		CoreAddr:      coreAddr,
		CAFile:        caFile,
		TokenFile:     tokenFile,
		PodUID:        podUID,
		NodeName:      nodeName,
		CgroupRoot:    cgroupRoot,
		SampleEvery:   sampleEvery,
		BatchInterval: batchInterval,
		MaxKeys:       maxKeys,
		PprofAddr:     pprofAddr,
	}, nil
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
