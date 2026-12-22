package runner

import (
	"slices"
	"testing"
)

func TestManifestUnguardedCapabilities(t *testing.T) {
	manifest := &Manifest{Capabilities: []string{"cache", "sso", "cache.extra", "ghost"}}
	cases := []*Case{
		{ID: "a", Group: "cache"},
		{ID: "b", Group: "sso", Requires: []string{"sso"}, Negative: &Negative{Exempt: "asserts absence"}},
		{ID: "c", Group: "cors", Negative: &Negative{Guard: "cache.extra"}},
	}
	got := manifest.UnguardedCapabilities(cases)
	want := []string{"ghost", "sso"}
	if !slices.Equal(got, want) {
		t.Fatalf("UnguardedCapabilities() = %v, want %v", got, want)
	}
}

func TestManifestGroupsExcludeNonDisableableGroups(t *testing.T) {
	manifest := &Manifest{
		Capabilities: []string{
			"cache",
			"framing",
			"ordering",
			"jwtauth",
			"jwtauth.cookie",
			"requestid",
			"requestid.correlation",
		},
	}
	got := manifest.Groups()
	want := []string{"cache", "jwtauth", "requestid"}
	if !slices.Equal(got, want) {
		t.Fatalf("Groups() = %v, want %v", got, want)
	}
}
