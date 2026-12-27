package client

import (
	"crypto/x509"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadCACertFile(t *testing.T) {
	first, firstPath := proxyTestCertificate(t, "127.0.0.1", false)
	second, secondPath := proxyTestCertificate(t, "127.0.0.1", false)
	firstPEM, err := os.ReadFile(firstPath)
	if err != nil {
		t.Fatal(err)
	}
	secondPEM, err := os.ReadFile(secondPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name      string
		data      []byte
		wantError bool
	}{
		{"PEM", firstPEM, false},
		{"DER", first.Certificate[0], false},
		{"bundle", append(append([]byte{}, secondPEM...), firstPEM...), false},
		{"empty", nil, true},
		{"invalid", []byte("not a certificate"), true},
		{"truncated DER", first.Certificate[0][:32], true},
		{"invalid PEM", []byte("-----BEGIN CERTIFICATE-----\ninvalid\n-----END CERTIFICATE-----\n"), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ca.crt")
			if err := os.WriteFile(path, tt.data, 0600); err != nil {
				t.Fatal(err)
			}
			roots := x509.NewCertPool()
			if err := loadCACertFile(roots, path); (err != nil) != tt.wantError {
				t.Fatalf("load error = %v", err)
			}
			if tt.wantError {
				cli := New(Config{SSL: true, CACert: path})
				if err := cli.Connect(); err == nil || !strings.Contains(err.Error(), "load cacert") {
					t.Fatalf("Connect error = %v", err)
				}
				if _, err := newHTTPTLSConfig([]string{path}); err == nil {
					t.Fatal("invalid HTTP CA accepted")
				}
				return
			}
			// Load a second CA and repeat the first without losing either root.
			for _, file := range []string{secondPath, path} {
				if err := loadCACertFile(roots, file); err != nil {
					t.Fatal(err)
				}
			}
			for _, der := range [][]byte{first.Certificate[0], second.Certificate[0]} {
				cert, err := x509.ParseCertificate(der)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, DNSName: "127.0.0.1"}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	if err := loadCACertFile(x509.NewCertPool(), filepath.Join(t.TempDir(), "missing.crt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file error = %v", err)
	}
}
