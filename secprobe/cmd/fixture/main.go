// Command fixture runs the zerohttp security testkit fixture.
//
// These routes are test fixtures, not a production service. The server binds
// loopback by default and refuses a non-loopback address unless
// SECPROBE_ALLOW_REMOTE=1.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"go.zerohttp.dev/secprobe/fixture"
)

func main() {
	addr := flag.String("addr", fixture.DefaultAddr, "HTTP listen address")
	tlsAddr := flag.String("tls-addr", "", "TLS listen address (default: HTTP port plus 1)")
	mtlsAddr := flag.String("mtls-addr", "", "mutual TLS listen address (default: HTTP port plus 2)")
	certFile := flag.String("cert", "", "TLS certificate PEM (default: built-in test certificate)")
	keyFile := flag.String("key", "", "TLS private key PEM (default: built-in test key)")
	clientCAFile := flag.String("client-ca", "", "client certificate CA PEM for mtls (default: built-in test CA)")
	flag.Parse()

	if os.Getenv("SECPROBE_ENABLE") != "1" {
		fmt.Fprintln(os.Stderr, "fixture: set SECPROBE_ENABLE=1 to enable the test routes")
		os.Exit(2)
	}
	tlsAddress, err := profileAddress(*addr, *tlsAddr, 1)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fixture:", err)
		os.Exit(2)
	}
	mtlsAddress, err := profileAddress(*addr, *mtlsAddr, 2)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fixture:", err)
		os.Exit(2)
	}
	for _, address := range []string{*addr, tlsAddress, mtlsAddress} {
		if !isLoopback(address) && os.Getenv("SECPROBE_ALLOW_REMOTE") != "1" {
			fmt.Fprintf(os.Stderr, "fixture: refusing non-loopback address %q; set SECPROBE_ALLOW_REMOTE=1 to override\n", address)
			os.Exit(2)
		}
	}

	certificate, err := loadServerCertificate(*certFile, *keyFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fixture:", err)
		os.Exit(2)
	}
	clientCAPool, err := loadClientCAPool(*clientCAFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fixture:", err)
		os.Exit(2)
	}

	fmt.Fprintln(os.Stderr, "zerohttp security test fixtures, do not deploy")

	app := fixture.New(fixture.Options{
		Addr:           *addr,
		DisabledGroups: envGroups(),
		Profiles:       []string{"http", "tls", "mtls"},
	})
	handler := app.Handler()

	serverTLS := &tls.Config{
		Certificates: []tls.Certificate{certificate},
		MinVersion:   tls.VersionTLS12,
		NextProtos:   []string{"http/1.1"},
	}
	clientTLS := serverTLS.Clone()
	clientTLS.ClientAuth = tls.RequireAndVerifyClientCert
	clientTLS.ClientCAs = clientCAPool

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	servers := []struct {
		name      string
		addr      string
		tlsConfig *tls.Config
	}{
		{name: "http", addr: *addr},
		{name: "tls", addr: tlsAddress, tlsConfig: serverTLS},
		{name: "mtls", addr: mtlsAddress, tlsConfig: clientTLS},
	}

	errCh := make(chan error, len(servers))
	for _, entry := range servers {
		go func() {
			errCh <- serve(ctx, entry.name, entry.addr, handler, entry.tlsConfig)
		}()
	}

	var firstErr error
	for range servers {
		err := <-errCh
		if err != nil && firstErr == nil {
			firstErr = err
			stop()
		}
	}
	if firstErr != nil && !errors.Is(firstErr, context.Canceled) {
		fmt.Fprintln(os.Stderr, "fixture:", firstErr)
		os.Exit(1)
	}
}

func serve(
	ctx context.Context,
	name string,
	address string,
	handler http.Handler,
	tlsConfig *tls.Config,
) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("%s listen: %w", name, err)
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		TLSConfig:         tlsConfig,
	}
	fmt.Fprintf(os.Stderr, "%s listening on %s\n", name, listener.Addr())

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	if tlsConfig != nil {
		err = server.ServeTLS(listener, "", "")
	} else {
		err = server.Serve(listener)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return fmt.Errorf("%s serve: %w", name, err)
}

func profileAddress(baseAddr, override string, offset int) (string, error) {
	if override != "" {
		return override, nil
	}
	host, portText, err := net.SplitHostPort(baseAddr)
	if err != nil {
		return "", fmt.Errorf("address %q must include a port: %w", baseAddr, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("address %q has an invalid port", baseAddr)
	}
	target := port + offset
	if target < 1 || target > 65535 {
		return "", fmt.Errorf("address %q plus offset %d overflows the port range", baseAddr, offset)
	}
	return net.JoinHostPort(host, strconv.Itoa(target)), nil
}

func loadServerCertificate(certFile, keyFile string) (tls.Certificate, error) {
	if certFile == "" && keyFile == "" {
		return fixture.TestServerCertificate()
	}
	if certFile == "" || keyFile == "" {
		return tls.Certificate{}, fmt.Errorf("--cert and --key must be set together")
	}
	certificate, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("server certificate: %w", err)
	}
	return certificate, nil
}

func loadClientCAPool(path string) (*x509.CertPool, error) {
	if path == "" {
		return fixture.TestClientCAPool()
	}
	pemBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("client CA: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("client CA: no certificates in %s", path)
	}
	return pool, nil
}

func envGroups() []string {
	raw := os.Getenv("SECPROBE_DISABLE_MIDDLEWARE")
	if raw == "" {
		return nil
	}
	var groups []string
	for part := range strings.SplitSeq(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			groups = append(groups, part)
		}
	}
	return groups
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
