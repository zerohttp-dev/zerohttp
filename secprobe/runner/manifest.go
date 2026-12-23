package runner

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Manifest describes a fixture adapter's capabilities and runtime conventions.
// It mirrors the manifest fields documented in spec/fixture.md.
type Manifest struct {
	Schema           string                   `json:"$schema,omitempty"`
	ContractVersion  int                      `json:"contractVersion"`
	Name             string                   `json:"name"`
	Framework        string                   `json:"framework,omitempty"`
	FrameworkVersion string                   `json:"frameworkVersion,omitempty"`
	AdapterVersion   string                   `json:"adapterVersion,omitempty"`
	Capabilities     []string                 `json:"capabilities"`
	Transports       []string                 `json:"transports,omitempty"`
	ErrorFormat      string                   `json:"errorFormat,omitempty"`
	DisableEnv       string                   `json:"disableEnv"`
	Middleware       map[string]string        `json:"middleware,omitempty"`
	Profiles         map[string]ProfileConfig `json:"profiles,omitempty"`
	Notes            string                   `json:"notes,omitempty"`

	dir string
}

// ProfileConfig describes one TLS transport profile. File paths are relative
// to the manifest.
type ProfileConfig struct {
	PortOffset            int    `json:"portOffset,omitempty"`
	CAFile                string `json:"caFile"`
	ServerName            string `json:"serverName,omitempty"`
	ClientCertificateFile string `json:"clientCertificateFile,omitempty"`
	ClientKeyFile         string `json:"clientKeyFile,omitempty"`
}

var (
	manifestNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	envNamePattern      = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
)

// LoadManifest reads and validates a fixture manifest.
func LoadManifest(path string) (*Manifest, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var m Manifest
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	m.dir = filepath.Dir(path)
	if err := m.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &m, nil
}

// Profile returns the configuration for a TLS profile and applies the default
// port offset. http is implicit and has no configuration.
func (m *Manifest) Profile(name string) (ProfileConfig, bool) {
	profile, ok := m.Profiles[name]
	if !ok {
		return ProfileConfig{}, false
	}
	if profile.PortOffset == 0 {
		switch name {
		case "tls":
			profile.PortOffset = 1
		case "mtls":
			profile.PortOffset = 2
		}
	}
	return profile, true
}

// resolve returns a manifest-relative file path.
func (m *Manifest) resolve(relative string) string {
	return filepath.Join(m.dir, filepath.FromSlash(relative))
}

func (m *Manifest) validate() error {
	if m.ContractVersion != 1 {
		return fmt.Errorf("unsupported contractVersion %d", m.ContractVersion)
	}
	if !manifestNamePattern.MatchString(m.Name) {
		return fmt.Errorf("invalid name %q (want lowercase letters, digits, and hyphens)", m.Name)
	}
	if !envNamePattern.MatchString(m.DisableEnv) {
		return fmt.Errorf("invalid disableEnv %q", m.DisableEnv)
	}
	if len(m.Capabilities) == 0 {
		return fmt.Errorf("capabilities must not be empty")
	}
	seen := make(map[string]bool, len(m.Capabilities))
	for _, capability := range m.Capabilities {
		if !capabilityPattern.MatchString(capability) {
			return fmt.Errorf("invalid capability %q", capability)
		}
		if seen[capability] {
			return fmt.Errorf("duplicate capability %q", capability)
		}
		seen[capability] = true
	}
	for capability := range seen {
		root, _, ok := strings.Cut(capability, ".")
		if ok && !seen[root] {
			return fmt.Errorf("capability %q requires root capability %q", capability, root)
		}
	}

	if len(m.Transports) == 0 {
		m.Transports = []string{"http"}
	}
	transports := make(map[string]bool, len(m.Transports))
	for _, transport := range m.Transports {
		switch transport {
		case "http", "raw", "upgrade":
		default:
			return fmt.Errorf("unknown transport %q", transport)
		}
		if transports[transport] {
			return fmt.Errorf("duplicate transport %q", transport)
		}
		transports[transport] = true
	}

	switch m.ErrorFormat {
	case "", "problem+json":
	default:
		return fmt.Errorf("unknown errorFormat %q", m.ErrorFormat)
	}

	for name, profile := range m.Profiles {
		switch name {
		case "tls", "mtls":
		default:
			return fmt.Errorf("unknown profile %q", name)
		}
		if err := m.validateProfile(name, profile); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manifest) validateProfile(name string, profile ProfileConfig) error {
	if profile.PortOffset < 0 || profile.PortOffset > 65535 {
		return fmt.Errorf("profile %s: invalid portOffset %d", name, profile.PortOffset)
	}
	if !validRelativePath(profile.CAFile) {
		return fmt.Errorf("profile %s: caFile must be a relative path inside the repository", name)
	}
	if profile.ServerName != "" && strings.ContainsAny(profile.ServerName, "/\\ \t\r\n") {
		return fmt.Errorf("profile %s: invalid serverName %q", name, profile.ServerName)
	}
	if name == "mtls" {
		if !validRelativePath(profile.ClientCertificateFile) {
			return fmt.Errorf("profile mtls: clientCertificateFile must be a relative path inside the repository")
		}
		if !validRelativePath(profile.ClientKeyFile) {
			return fmt.Errorf("profile mtls: clientKeyFile must be a relative path inside the repository")
		}
	}
	for _, path := range []string{profile.CAFile, profile.ClientCertificateFile, profile.ClientKeyFile} {
		if path == "" {
			continue
		}
		if _, err := os.Stat(m.resolve(path)); err != nil {
			return fmt.Errorf("profile %s: %w", name, err)
		}
	}
	return nil
}

func validRelativePath(path string) bool {
	if path == "" || filepath.IsAbs(path) {
		return false
	}
	clean := filepath.Clean(filepath.FromSlash(path))
	return clean != "." && clean != ".." && !strings.HasPrefix(clean, ".."+string(filepath.Separator))
}

// HasCapability reports whether the manifest claims a capability.
func (m *Manifest) HasCapability(capability string) bool {
	for _, declared := range m.Capabilities {
		if declared == capability {
			return true
		}
	}
	return false
}

// SupportsTransport reports whether the manifest claims a transport. An empty
// transport list defaults to HTTP.
func (m *Manifest) SupportsTransport(transport string) bool {
	if len(m.Transports) == 0 {
		return transport == "http"
	}
	for _, declared := range m.Transports {
		if declared == transport {
			return true
		}
	}
	return false
}

// Groups returns the root capabilities used for the negative control. Framing
// tests the HTTP stack rather than a middleware that can be disabled, ordering
// attaches middleware unconditionally, and binding, static, and pagination
// routes are mounted without a middleware, so none of them is a disableable
// group.
func (m *Manifest) Groups() []string {
	var groups []string
	seen := make(map[string]bool)
	for _, capability := range m.Capabilities {
		root, _, _ := strings.Cut(capability, ".")
		if root == "binding" || root == "framing" || root == "ordering" || root == "pagination" || root == "static" || seen[root] {
			continue
		}
		seen[root] = true
		groups = append(groups, root)
	}
	return groups
}

// UnguardedCapabilities returns declared capabilities that no non-exempt case
// guards. Guard matching is by root capability, so a case that requires
// "cache.vary" guards "cache".
func (m *Manifest) UnguardedCapabilities(cases []*Case) []string {
	guarded := make(map[string]bool)
	for _, c := range cases {
		if c == nil {
			continue
		}
		for _, capability := range c.NegativeGuards() {
			guarded[capability] = true
		}
	}

	var unguarded []string
	seen := make(map[string]bool)
	for _, capability := range m.Capabilities {
		capability = strings.TrimSpace(capability)
		if capability == "" || guarded[capabilityRoot(capability)] || seen[capability] {
			continue
		}
		seen[capability] = true
		unguarded = append(unguarded, capability)
	}
	sort.Strings(unguarded)
	return unguarded
}

// MissingCapabilities returns the capabilities a case needs that the manifest
// does not claim. A raw transport requirement is reported as "raw".
func (m *Manifest) MissingCapabilities(c *Case) []string {
	var missing []string
	for _, capability := range c.RequiredCapabilities() {
		if !m.HasCapability(capability) {
			missing = append(missing, capability)
		}
	}
	if c.usesRawTransport() && !m.SupportsTransport("raw") {
		missing = append(missing, "raw")
	}
	return missing
}

// usesRawTransport reports whether any request in the case uses raw TCP.
func (c *Case) usesRawTransport() bool {
	if c.Request != nil && c.Request.Transport == "raw" {
		return true
	}
	for _, step := range c.Steps {
		if step.Request.Transport == "raw" {
			return true
		}
	}
	return false
}
