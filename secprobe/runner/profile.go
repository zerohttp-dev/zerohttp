package runner

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// ValidProfile reports whether name is a known transport profile.
func ValidProfile(name string) bool {
	switch name {
	case "http", "tls", "mtls":
		return true
	default:
		return false
	}
}

// configureProfile builds the client, base URL, and TLS config for a transport
// profile. http keeps the caller's client and URL. tls and mtls load the
// manifest's test CA (and client certificate) and move the URL to the profile's
// port. The TLS config is reused by the raw transport.
func configureProfile(
	profile string,
	baseURL string,
	manifest *Manifest,
	client *http.Client,
) (*http.Client, string, *tls.Config, error) {
	if profile == "" {
		profile = "http"
	}
	if !ValidProfile(profile) {
		return nil, "", nil, fmt.Errorf("unknown profile %q (want http, tls, or mtls)", profile)
	}
	if profile == "http" {
		if client == nil {
			client = &http.Client{Timeout: 10 * time.Second}
		}
		return client, baseURL, nil, nil
	}

	if manifest == nil {
		return nil, "", nil, fmt.Errorf("profile %s requires a manifest with a profiles entry", profile)
	}
	profileConfig, ok := manifest.Profile(profile)
	if !ok {
		return nil, "", nil, fmt.Errorf("manifest %s does not declare profile %q", manifest.Name, profile)
	}
	tlsConfig, err := profileTLSConfig(manifest, profile, profileConfig)
	if err != nil {
		return nil, "", nil, err
	}
	profileURL, err := profileBaseURL(baseURL, profile, profileConfig)
	if err != nil {
		return nil, "", nil, err
	}
	client, err = clientWithTLS(client, tlsConfig)
	if err != nil {
		return nil, "", nil, err
	}
	return client, profileURL, tlsConfig, nil
}

func profileTLSConfig(manifest *Manifest, name string, profile ProfileConfig) (*tls.Config, error) {
	caPEM, err := os.ReadFile(manifest.resolve(profile.CAFile))
	if err != nil {
		return nil, fmt.Errorf("profile %s CA: %w", name, err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("profile %s CA: no certificates in %s", name, profile.CAFile)
	}
	tlsConfig := &tls.Config{
		RootCAs:    roots,
		MinVersion: tls.VersionTLS12,
		NextProtos: []string{"http/1.1"},
	}
	if profile.ServerName != "" {
		tlsConfig.ServerName = profile.ServerName
	}
	if name == "mtls" {
		certificate, err := tls.LoadX509KeyPair(
			manifest.resolve(profile.ClientCertificateFile),
			manifest.resolve(profile.ClientKeyFile),
		)
		if err != nil {
			return nil, fmt.Errorf("profile mtls client certificate: %w", err)
		}
		tlsConfig.Certificates = []tls.Certificate{certificate}
	}
	return tlsConfig, nil
}

// profileBaseURL rewrites the scheme to https and adds the profile's port
// offset to the base URL port.
func profileBaseURL(baseURL, profile string, profileConfig ProfileConfig) (string, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("profile %s base URL: %w", profile, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("profile %s base URL must be http or https", profile)
	}
	host, portText, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		return "", fmt.Errorf("profile %s requires a base URL with an explicit port: %w", profile, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("profile %s has an invalid base URL port %q", profile, portText)
	}
	target := port + profileConfig.PortOffset
	if target < 1 || target > 65535 {
		return "", fmt.Errorf("profile %s port offset %d overflows the port range", profile, profileConfig.PortOffset)
	}
	parsed.Scheme = "https"
	parsed.Host = net.JoinHostPort(host, strconv.Itoa(target))
	return parsed.String(), nil
}

// clientWithTLS returns a client whose transport trusts the profile CA and
// presents the client certificate for mtls. A caller-supplied transport is
// cloned so its configuration is not mutated.
func clientWithTLS(client *http.Client, tlsConfig *tls.Config) (*http.Client, error) {
	if client == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		configureTLS1Transport(transport, tlsConfig)
		return &http.Client{Transport: transport, Timeout: 10 * time.Second}, nil
	}
	clone := *client
	switch transport := client.Transport.(type) {
	case nil:
		base := http.DefaultTransport.(*http.Transport).Clone()
		configureTLS1Transport(base, tlsConfig)
		clone.Transport = base
	case *http.Transport:
		base := transport.Clone()
		configureTLS1Transport(base, tlsConfig)
		clone.Transport = base
	default:
		return nil, fmt.Errorf("TLS profiles require an *http.Transport, got %T", client.Transport)
	}
	return &clone, nil
}

// configureTLS1Transport pins the TLS profile to HTTP/1.1 so header and
// framing behavior matches the http profile. HTTP/2 is out of scope for
// contract version 1.
func configureTLS1Transport(transport *http.Transport, tlsConfig *tls.Config) {
	transport.TLSClientConfig = tlsConfig
	transport.ForceAttemptHTTP2 = false
	transport.TLSNextProto = make(map[string]func(string, *tls.Conn) http.RoundTripper)
}

// casesForProfile removes cases that do not run under the selected profile.
func casesForProfile(cases []*Case, profile string) []*Case {
	filtered := make([]*Case, 0, len(cases))
	for _, c := range cases {
		if c.AllowsProfile(profile) {
			filtered = append(filtered, c)
		}
	}
	return filtered
}

// fixtureSupportsProfile reports whether meta.profiles declares a profile.
func fixtureSupportsProfile(meta *fixtureMetadata, profile string) bool {
	for _, declared := range meta.Profiles {
		if declared == profile {
			return true
		}
	}
	return false
}

func profileSummary(profiles []string) string {
	if len(profiles) == 0 {
		return "none"
	}
	return strings.Join(profiles, ", ")
}
