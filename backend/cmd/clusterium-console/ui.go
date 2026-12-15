//go:build consoleui

package main

import (
	"crypto/x509"
	"embed"
	"errors"
	"io/fs"
	"net/http"
)

//go:embed web access-roots.pem
var assets embed.FS

func consoleUI() (http.Handler, error) {
	sub, err := fs.Sub(assets, "web")
	if err != nil {
		return nil, err
	}
	return http.FileServer(http.FS(sub)), nil
}

// The scratch image has no system root store. Keep the public roots outside web/.
func accessRoots() (*x509.CertPool, error) {
	pem, err := assets.ReadFile("access-roots.pem")
	pool := x509.NewCertPool()
	if err != nil || !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("no public roots for Cloudflare Access")
	}
	return pool, nil
}
