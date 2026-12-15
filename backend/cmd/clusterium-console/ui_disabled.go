//go:build !consoleui

package main

import (
	"crypto/x509"
	"errors"
	"net/http"
)

func consoleUI() (http.Handler, error) {
	return nil, errors.New("console UI not embedded: use deploy/private-console/build.sh")
}

func accessRoots() (*x509.CertPool, error) { return x509.SystemCertPool() }
