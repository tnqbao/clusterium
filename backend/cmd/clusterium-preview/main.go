//go:build webui

// clusterium-preview serves the static asset gallery without contacting Kubernetes.
package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/tnqbao/clusterium/internal/webui"
)

func main() {
	if err := serve(); err != nil {
		slog.Error("preview terminated", "error", err)
		os.Exit(1)
	}
}

func serve() error {
	dist, err := webui.DistFS()
	if err != nil {
		return err
	}
	if dist == nil {
		return errors.New("preview requires embedded frontend")
	}
	server := &http.Server{
		Addr: ":8080", Handler: previewHandler(dist), ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 8 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 40 * time.Second,
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- server.ListenAndServe() }()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
	}
	shutdown, finish := context.WithTimeout(context.Background(), 4*time.Second)
	defer finish()
	return server.Shutdown(shutdown)
}

func previewHandler(dist fs.FS) http.Handler {
	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		switch p := r.URL.Path; {
		case p == "/healthz":
			w.WriteHeader(http.StatusOK)
		case p == "/" || p == "/catalog.json" || p == "/clusterium-icon.png":
			files.ServeHTTP(w, r)
		case strings.HasPrefix(p, "/_next/static/") && !strings.HasSuffix(p, "/"):
			files.ServeHTTP(w, r)
		case strings.HasPrefix(p, "/models/") && strings.HasSuffix(p, ".glb"):
			w.Header().Set("Content-Type", "model/gltf-binary")
			files.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}
