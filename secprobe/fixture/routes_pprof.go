package fixture

import (
	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/pprof"
)

// Fixed pprof credentials. The values are obvious fakes for loopback tests.
const (
	pprofUsername = "secprobe-pprof"
	pprofPassword = "secprobe-pprof-password"
)

// registerPProf mounts several pprof configurations under distinct prefixes.
// The group is absent entirely when disabled for the negative control, which
// models an application that never exposes profiling endpoints.
func (s *State) registerPProf(app *zh.Server) {
	if s.groupDisabled("pprof") {
		return
	}

	auth := &pprof.AuthConfig{Username: pprofUsername, Password: pprofPassword}

	pprof.New(app, pprof.Config{
		Prefix: "/tests/pprof/protected",
		Auth:   auth,
	})
	pprof.New(app, pprof.Config{
		Prefix:        "/tests/pprof/disabled",
		Auth:          auth,
		EnableHeap:    new(false),
		EnableAllocs:  new(false),
		EnableMutex:   new(false),
		EnableProfile: new(false),
	})
	pprof.New(app, pprof.Config{
		Prefix:     "/tests/pprof/denied",
		Auth:       auth,
		AllowedIPs: []string{"203.0.113.0/24"},
	})
	pprof.New(app, pprof.Config{
		Prefix:     "/tests/pprof/trusted",
		Auth:       auth,
		AllowedIPs: []string{"203.0.113.0/24"},
		TrustProxy: true,
	})
}
