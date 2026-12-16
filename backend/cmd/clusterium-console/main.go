package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
	client "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
)

func socket(path string) (net.Listener, error) {
	if stat, err := os.Lstat(path); err == nil {
		if stat.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("socket path is not a socket")
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = l.Close()
		return nil, err
	}
	return l, nil
}

func server(h http.Handler) *http.Server {
	return &http.Server{Handler: http.TimeoutHandler(h, 10*time.Second, "Timeout"), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 6 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8192}
}

func run(ctx context.Context) error {
	origin, err := url.Parse(os.Getenv("CONSOLE_ORIGIN"))
	login := os.Getenv("CONSOLE_LOGIN")
	if err != nil || origin.Host == "" || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" || (origin.Scheme != "https" && origin.Scheme != "http") || login == "" {
		return errors.New("invalid console identity or origin configuration")
	}
	mode := os.Getenv("CONSOLE_AUTH")
	var web *browserGate
	accessMode := mode
	if mode == "browser-password" {
		if origin.Scheme != "https" || login != "viewer" {
			return errors.New("invalid browser console origin")
		}
		web = &browserGate{}
		if err := web.admin.load(adminHashPath); err != nil {
			return err
		}
		if err := web.view.load(viewHashPath); err != nil {
			return err
		}
		accessMode = ""
	}
	access, err := newAccess(accessMode, origin, login, os.Getenv("CONSOLE_ACCESS_ISSUER"), os.Getenv("CONSOLE_ACCESS_AUDIENCE"), time.Now)
	if err != nil {
		return err
	}
	namespaces := strings.Split(os.Getenv("CONSOLE_NAMESPACES"), ",")
	if len(namespaces) > 12 {
		return errors.New("too many console namespaces")
	}
	for _, ns := range namespaces {
		if len(validation.IsDNS1123Label(ns)) != 0 {
			return errors.New("invalid namespace configuration")
		}
	}
	cfg, err := rest.InClusterConfig()
	if err != nil {
		return err
	}
	cfg.Timeout = 5 * time.Second
	cfg.QPS, cfg.Burst = 8, 12
	k, err := client.NewForConfig(cfg)
	if err != nil {
		return err
	}
	var ui http.Handler
	if web != nil {
		ui, err = consoleUI()
		if err != nil {
			return err
		}
	}
	ops := &console{web: web, origin: origin, login: login, access: access, namespaces: namespaces, src: kubePods{k}, ui: ui, now: time.Now, requests: make(chan struct{}, 8)}
	if web != nil {
		ops.capture, err = newCaptureSwitch(k, os.Getenv("CONSOLE_CAPTURE_CONFIGMAP"))
		if err != nil {
			return err
		}
		ops.scoped, err = newScopedOps(cfg, k, namespaces, os.Getenv("CONSOLE_WRITE_DEPLOYMENTS"), os.Getenv("CONSOLE_WRITE_WORKLOADS"), ops.now)
		if err != nil {
			return err
		}
		if os.Getenv("CONSOLE_NAMED_ACCOUNTS") == "true" {
			if err := web.admin.openNamed(ctx, namedAccountsPath, namespaces); err != nil {
				slog.Warn("named console accounts disabled: check private account store")
			}
		}
		if err := web.admin.openAccess(ctx, "/console/access-keys.json", namespaces, ops.now()); err != nil {
			slog.Warn("delegated console access disabled: check registry permissions and format")
		}
	}
	var view net.Listener
	if web != nil {
		view, err = net.Listen("tcp", ":8080")
	} else {
		view, err = socket(filepath.Join("/console", "view.sock"))
	}
	if err != nil {
		return err
	}
	defer view.Close()
	admin, err := socket(filepath.Join("/console", "admin.sock"))
	if err != nil {
		return err
	}
	defer admin.Close()
	const credentialsPath = "/console/control-credentials.json"
	if err := ops.step.load(credentialsPath); err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /credentials", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		input, ok := readLogin(w, r)
		if !ok {
			return
		}
		if len(input.Password) < 15 {
			problem(w, "Use at least 15 bytes", 400)
			return
		}
		if err := ops.step.set(credentialsPath, input.Username, input.Password); err != nil {
			problem(w, "Could not set credentials", 503)
			return
		}
		w.WriteHeader(204)
	})
	if web != nil {
		mux.HandleFunc("/admin-key", web.admin.localHandler(adminHashPath))
		mux.HandleFunc("POST /view-invite", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			link, err := web.issue(ops.now())
			if err != nil {
				problem(w, "Could not issue invite", 503)
				return
			}
			reply(w, map[string]string{"invite": origin.String() + "/sign-in#" + link})
		})
	}
	ws, as := server(ops), server(mux)
	errs := make(chan error, 2)
	go func() { errs <- ws.Serve(view) }()
	go func() { errs <- as.Serve(admin) }()
	var result error
	select {
	case <-ctx.Done():
	case result = <-errs:
	}
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_ = ws.Shutdown(stop)
	_ = as.Shutdown(stop)
	if errors.Is(result, http.ErrServerClosed) {
		return nil
	}
	return result
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		slog.Error("private console stopped", "error", err)
		os.Exit(1)
	}
}
