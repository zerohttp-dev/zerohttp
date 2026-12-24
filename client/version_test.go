package client

import (
	"runtime/debug"
	"testing"
)

func TestVersionFromBuildInfo(t *testing.T) {
	tests := []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{name: "nil"},
		{
			name: "main module",
			info: &debug.BuildInfo{Main: debug.Module{Path: modulePath, Version: "v2.0.1"}},
			want: "v2.0.1",
		},
		{
			name: "main module development",
			info: &debug.BuildInfo{Main: debug.Module{Path: modulePath, Version: "(devel)"}},
		},
		{
			name: "dependency",
			info: &debug.BuildInfo{Deps: []*debug.Module{
				{Path: "example.com/other", Version: "v1.0.0"},
				{Path: modulePath, Version: "v2.0.1"},
			}},
			want: "v2.0.1",
		},
		{
			name: "dependency without version",
			info: &debug.BuildInfo{Deps: []*debug.Module{
				{Path: modulePath},
			}},
		},
		{
			name: "nil dependency",
			info: &debug.BuildInfo{Deps: []*debug.Module{nil}},
		},
		{
			name: "unrelated modules",
			info: &debug.BuildInfo{
				Main: debug.Module{Path: "example.com/app", Version: "v1.0.0"},
				Deps: []*debug.Module{{Path: "example.com/other", Version: "v1.0.0"}},
			},
		},
		{
			name: "main module wins",
			info: &debug.BuildInfo{
				Main: debug.Module{Path: modulePath, Version: "v2.0.1"},
				Deps: []*debug.Module{{Path: modulePath, Version: "v2.0.0"}},
			},
			want: "v2.0.1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := versionFromBuildInfo(tt.info); got != tt.want {
				t.Fatalf("versionFromBuildInfo() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDefaultUserAgentTracksVersion(t *testing.T) {
	if got, want := DefaultUserAgent, "zhclient/"+Version; got != want {
		t.Fatalf("DefaultUserAgent = %q, want %q", got, want)
	}
}
