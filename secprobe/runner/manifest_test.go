package runner

import (
	"slices"
	"testing"
)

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
