package client

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/valyala/bytebufferpool"
	"github.com/zhaojh329/rtty-go/proto"
)

func proxyTestCertificate(t *testing.T, ip string, expired bool) (tls.Certificate, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "proxy test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP(ip)}, BasicConstraintsValid: true, IsCA: true,
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if expired {
		cert.NotAfter = time.Now().Add(-time.Minute)
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, path
}

func TestHTTPSProxyTrust(t *testing.T) {
	valid, ca := proxyTestCertificate(t, "127.0.0.1", false)
	derCA := filepath.Join(t.TempDir(), "ca.der")
	if err := os.WriteFile(derCA, valid.Certificate[0], 0600); err != nil {
		t.Fatal(err)
	}
	_, otherCA := proxyTestCertificate(t, "127.0.0.1", false)
	expired, expiredCA := proxyTestCertificate(t, "127.0.0.1", true)
	mismatch, mismatchCA := proxyTestCertificate(t, "127.0.0.2", false)
	tests := []struct {
		name       string
		cert       tls.Certificate
		ca, mainCA string
		want       bool
	}{
		{"system rejects self signed", valid, "", "", false},
		{"explicit proxy trust", valid, ca, otherCA, true},
		{"DER proxy trust", valid, derCA, otherCA, true},
		{"main trust is not proxy trust", valid, "", ca, false},
		{"wrong proxy trust", valid, otherCA, ca, false},
		{"expired trusted certificate", expired, expiredCA, "", false},
		{"wrong target IP", mismatch, mismatchCA, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, "proxy-ok")
			}))
			server.Config.ErrorLog = log.New(io.Discard, "", 0)
			server.TLS = &tls.Config{Certificates: []tls.Certificate{tt.cert}}
			server.StartTLS()
			defer server.Close()

			cli := New(Config{HTTPCACerts: func() []string {
				if tt.ca == "" {
					return nil
				}
				return []string{tt.ca}
			}(), CACert: tt.mainCA, HTTPTimeout: 30})
			if cli.httpTLSErr != nil {
				t.Fatal(cli.httpTLSErr)
			}
			clientConn, serverConn := net.Pipe()
			defer clientConn.Close()
			defer serverConn.Close()
			serverConn.SetDeadline(time.Now().Add(5 * time.Second))
			cli.msg = proto.NewMsgReaderWriter(proto.RoleRtty, clientConn)
			conn := &RttyHttpConn{data: make(chan *bytebufferpool.ByteBuffer, 1)}
			conn.ctx, conn.cancel = context.WithCancel(context.Background())
			defer conn.cancel()
			bb := bytebufferpool.Get()
			bb.WriteString("GET / HTTP/1.0\r\nHost: localhost\r\n\r\n")
			conn.data <- bb
			var addr [18]byte
			cli.httpCons.Store(addr, conn)
			done := make(chan struct{})
			go func() {
				conn.run(cli, true, addr, "127.0.0.1", uint16(server.Listener.Addr().(*net.TCPAddr).Port))
				close(done)
			}()
			defer func() {
				conn.cancel()
				serverConn.Close()
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Error("proxy did not stop")
				}
			}()
			reader := proto.NewMsgReaderWriter(proto.RoleRttys, serverConn)
			var response strings.Builder
			for {
				typ, data, err := reader.Read()
				if err != nil {
					t.Fatal(err)
				}
				if typ != proto.MsgTypeHttp || len(data) < len(addr) {
					t.Fatalf("unexpected message %d: %x", typ, data)
				}
				if len(data) == len(addr) {
					break
				}
				response.Write(data[len(addr):])
			}
			if got := strings.Contains(response.String(), "proxy-ok"); got != tt.want {
				t.Fatalf("forwarded = %v, want %v; response=%q", got, tt.want, response.String())
			}
		})
	}
}

func TestEmptyHTTPCACertListUsesSystemRoots(t *testing.T) {
	config, err := newHTTPTLSConfig([]string{""})
	if err != nil {
		t.Fatal(err)
	}
	if config.RootCAs != nil {
		t.Fatal("empty HTTP CA list should use system roots")
	}
}

func TestInvalidHTTPCACertFailsBeforeConnect(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "invalid.pem")
	if err := os.WriteFile(bad, []byte("not a certificate"), 0600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(t.TempDir(), "empty.pem")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bad, empty, filepath.Join(t.TempDir(), "missing.pem")} {
		cli := New(Config{HTTPCACerts: []string{path}, Reconnect: true})
		if err := cli.Run(); err == nil || !strings.Contains(err.Error(), "http-cacert") {
			t.Fatalf("Run error = %v", err)
		}
		if err := cli.Connect(); err == nil || !strings.Contains(err.Error(), "http-cacert") {
			t.Fatalf("Connect error = %v", err)
		}
	}
}

func TestProxyCAIsNotMainServerCA(t *testing.T) {
	cert, ca := proxyTestCertificate(t, "127.0.0.1", false)
	derCA := filepath.Join(t.TempDir(), "ca.der")
	if err := os.WriteFile(derCA, cert.Certificate[0], 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	defer server.Close()
	for _, mainCA := range []string{"", ca, derCA} {
		cli := New(Config{SSL: true, Host: "127.0.0.1", Port: uint16(server.Listener.Addr().(*net.TCPAddr).Port), HTTPCACerts: []string{ca}, CACert: mainCA})
		err := cli.Connect()
		if (err == nil) != (mainCA != "") {
			t.Fatalf("main CA %q: Connect error = %v", mainCA, err)
		}
		if cli.conn != nil {
			cli.Close()
		}
	}
}
