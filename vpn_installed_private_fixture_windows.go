//go:build windows && nexus_installed_private_fixture

package main

// Only the disposable installed-UI test compiles this file.
import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"strings"
)
var installedFixtureDER, installedFixtureHealthPath string

func installedFixtureTLS() *tls.Config {
	roots := x509.NewCertPool()
	if raw, err := base64.StdEncoding.DecodeString(installedFixtureDER); err == nil {
		if cert, err := x509.ParseCertificate(raw); err == nil {
			roots.AddCert(cert)
		}
	}
	return &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
}

func installedFixtureHealth(ctx context.Context, session *tunSession) (int, error) {
	if !strings.HasPrefix(installedFixtureHealthPath, "/health/") || len(installedFixtureHealthPath) != 40 {
		return 0, errors.New("missing isolated Windows fixture parameters")
	}
	return probeTunURL(ctx, session, "https://198.18.253.17"+installedFixtureHealthPath)
}
