package client

import (
	"strings"
	"testing"
)

func TestRefreshAuthPaths(t *testing.T) {
	tests := []struct {
		name      string
		cfg       RefreshConfig
		authPaths []string
		other     []string
	}{
		{
			name:      "default excludes only the refresh endpoint",
			cfg:       RefreshConfig{Path: "/api/refresh"},
			authPaths: []string{"/api/refresh", "/api/refresh/extra"},
			other:     []string{"/api/users", "/api", "/"},
		},
		{
			name: "exact endpoint and children",
			cfg: RefreshConfig{
				Path:      "/api/auth/refresh",
				AuthPaths: []string{"/api/auth/login"},
			},
			authPaths: []string{"/api/auth/login", "/api/auth/login/extra", "/api/auth/refresh"},
			other:     []string{"/api/auth/loginx", "/api/auth", "/api/users"},
		},
		{
			name: "trailing slash and root",
			cfg: RefreshConfig{
				Path:      "/refresh",
				AuthPaths: []string{"/api/auth/", "/"},
			},
			authPaths: []string{"/api/auth/login", "/anything"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manager, err := newRefreshManager(&Client{}, tt.cfg)
			if err != nil {
				t.Fatalf("newRefreshManager() error = %v", err)
			}
			for _, path := range tt.authPaths {
				if !manager.isAuthPath(path) {
					t.Errorf("isAuthPath(%q) = false, want true", path)
				}
			}
			for _, path := range tt.other {
				if manager.isAuthPath(path) {
					t.Errorf("isAuthPath(%q) = true, want false", path)
				}
			}
		})
	}
}

func TestRefreshAuthPathValidation(t *testing.T) {
	if _, err := newRefreshManager(&Client{}, RefreshConfig{
		Path:      "/api/refresh",
		AuthPaths: []string{"login"},
	}); err == nil || !strings.Contains(err.Error(), "must start with /") {
		t.Fatalf("newRefreshManager() error = %v", err)
	}
}
