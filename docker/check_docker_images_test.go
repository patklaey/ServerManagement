package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseVersion(t *testing.T) {
	tests := []struct {
		input string
		want  version
	}{
		{"1.2.3", version{1, 2, 3}},
		{"v1.2.3", version{1, 2, 3}},
		{"10.20.30", version{10, 20, 30}},
		{"invalid", version{}},
	}

	for _, tt := range tests {
		got := parseVersion(tt.input)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("parseVersion(%q) = %+v, want %+v", tt.input, got, tt.want)
		}
	}
}

func TestIsPatchDiffOnly(t *testing.T) {
	tests := []struct {
		current string
		latest  string
		want    bool
	}{
		{"1.2.3", "1.2.4", true},
		{"v1.2.3", "1.2.9", true},
		{"1.2.3", "1.3.0", false},
		{"1.2.3", "2.0.0", false},
	}

	for _, tt := range tests {
		got := isPatchDiffOnly(tt.current, tt.latest)
		if got != tt.want {
			t.Errorf("isPatchDiffOnly(%q, %q) = %v, want %v",
				tt.current, tt.latest, got, tt.want)
		}
	}
}

func TestVersionSortDescending(t *testing.T) {
	input := []string{
		"1.2.3",
		"1.10.1",
		"v2.0.0",
		"1.9.9",
		"v1.10.2",
	}

	expected := []string{
		"v2.0.0",
		"v1.10.2",
		"1.10.1",
		"1.9.9",
		"1.2.3",
	}

	input = sortSematic(input)

	if !reflect.DeepEqual(input, expected) {
		t.Errorf("version sort result = %v, want %v", input, expected)
	}
}

func TestIsValidVersion(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"1.2.3", true},
		{"v1.2.3", true},
		{"1.2", false},
		{"1.2.3.4", false},
		{"latest", false},
		{"1.2.x", false},
	}

	for _, tt := range tests {
		got := isValidVersion(tt.input)
		if got != tt.want {
			t.Errorf("isValidVersion(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

func TestCanonicalLocalRepo(t *testing.T) {
	tests := []struct {
		input         string
		wantLocal     string
		wantSelfBuilt bool
	}{
		{"wordpress", "patklaey/wordpress", true},
		{"library/wordpress", "patklaey/wordpress", true},
		{"nginx", "patklaey/nginx", true},
		{"library/nginx", "patklaey/nginx", true},
		{"owncloud/server", "owncloud/server", false},
		{"library/busybox", "busybox", false},
	}

	for _, tt := range tests {
		gotLocal, gotSelfBuilt := canonicalLocalRepo(tt.input)
		if gotLocal != tt.wantLocal || gotSelfBuilt != tt.wantSelfBuilt {
			t.Errorf("canonicalLocalRepo(%q) = (%q, %v), want (%q, %v)",
				tt.input, gotLocal, gotSelfBuilt, tt.wantLocal, tt.wantSelfBuilt)
		}
	}
}

func TestHandleSameTagSameDigestDoesNotAlert(t *testing.T) {
	mailMessage.Reset()
	defer mailMessage.Reset()

	repo := &ImageConfig{Name: "library/nginx", AlertOnDigestDiff: true, UpgradeOnDigestDiff: true}
	got := handleSameTag(repo, "1.2.3", "sha256:same", "sha256:same")

	if mailMessage.Len() != 0 {
		t.Errorf("expected no mail message for matching digests, got %q", mailMessage.String())
	}
	if got != "sha256:same" {
		t.Errorf("handleSameTag() = %q, want sha256:same", got)
	}
}

func TestHandleSameTagDigestDiffAlertsWhenConfigured(t *testing.T) {
	mailMessage.Reset()
	defer mailMessage.Reset()

	repo := &ImageConfig{Name: "library/nginx", AlertOnDigestDiff: true}
	got := handleSameTag(repo, "1.2.3", "sha256:old", "sha256:new")

	msg := mailMessage.String()
	if !strings.Contains(msg, "library/nginx") || !strings.Contains(msg, "sha256:old") || !strings.Contains(msg, "sha256:new") {
		t.Errorf("expected mail message to mention repo and both digests, got %q", msg)
	}
	// Alert-only: nothing was actually installed, so the baseline to
	// persist must stay the old digest, not jump to latestDigest.
	if got != "sha256:old" {
		t.Errorf("handleSameTag() = %q, want sha256:old (alert-only, nothing installed)", got)
	}
}

func TestHandleSameTagDigestDiffWithoutAlertOrUpgradeIsSilent(t *testing.T) {
	mailMessage.Reset()
	defer mailMessage.Reset()

	repo := &ImageConfig{Name: "library/nginx"}
	got := handleSameTag(repo, "1.2.3", "sha256:old", "sha256:new")

	if mailMessage.Len() != 0 {
		t.Errorf("expected no mail message when digest checking is not configured, got %q", mailMessage.String())
	}
	if got != "sha256:old" {
		t.Errorf("handleSameTag() = %q, want sha256:old (nothing installed)", got)
	}
}

func TestHandleSameTagDigestDiffRunsRebuildScript(t *testing.T) {
	mailMessage.Reset()
	defer mailMessage.Reset()

	repo := &ImageConfig{
		Name:                "library/nginx",
		UpgradeOnDigestDiff: true,
		RebuildScript:       "echo rebuilding fromVersionNumber toVersionNumber",
	}
	got := handleSameTag(repo, "1.2.3", "sha256:old", "sha256:new")

	msg := mailMessage.String()
	if !strings.Contains(msg, "Successfully upgraded from 1.2.3 to 1.2.3") {
		t.Errorf("expected mail message to record the rebuild as an upgrade, got %q", msg)
	}
	// The rebuild succeeded, so the caller must persist latestDigest as
	// the new baseline right away, not the stale pre-rebuild digest.
	if got != "sha256:new" {
		t.Errorf("handleSameTag() = %q, want sha256:new (rebuild succeeded)", got)
	}
}

func TestHandleSameTagDigestDiffFailedRebuildKeepsOldBaseline(t *testing.T) {
	mailMessage.Reset()
	defer mailMessage.Reset()

	repo := &ImageConfig{
		Name:                "library/nginx",
		UpgradeOnDigestDiff: true,
		RebuildScript:       "exit 1",
	}
	got := handleSameTag(repo, "1.2.3", "sha256:old", "sha256:new")

	msg := mailMessage.String()
	if !strings.Contains(msg, "Error occurred while upgrading") {
		t.Errorf("expected mail message to record the failure, got %q", msg)
	}
	// The rebuild failed, so the image on disk is still sha256:old: the
	// caller must not persist latestDigest as if it had been installed.
	if got != "sha256:old" {
		t.Errorf("handleSameTag() = %q, want sha256:old (rebuild failed, nothing installed)", got)
	}
}

// A digest-diff rebuild must use RebuildScript, not UpgradeScript: they are
// deliberately separate fields/procedures, see the ImageConfig doc comment.
func TestHandleSameTagDigestDiffIgnoresUpgradeScript(t *testing.T) {
	mailMessage.Reset()
	defer mailMessage.Reset()

	repo := &ImageConfig{
		Name:                "library/nginx",
		UpgradeOnDigestDiff: true,
		UpgradeScript:       "echo should-not-run",
	}
	handleSameTag(repo, "1.2.3", "sha256:old", "sha256:new")

	msg := mailMessage.String()
	if strings.Contains(msg, "should-not-run") || strings.Contains(msg, "Successfully upgraded") {
		t.Errorf("expected no script to run when only UpgradeScript (not RebuildScript) is set, got %q", msg)
	}
}

func TestRunUpgradeScriptRecordsFailure(t *testing.T) {
	mailMessage.Reset()
	defer mailMessage.Reset()

	repo := &ImageConfig{Name: "library/nginx"}
	ok := runUpgradeScript(repo, "exit 1", "1.2.3", "1.2.4")

	msg := mailMessage.String()
	if !strings.Contains(msg, "Error occurred while upgrading") {
		t.Errorf("expected mail message to record the failure, got %q", msg)
	}
	if ok {
		t.Error("runUpgradeScript() = true, want false for a failing script")
	}
}

func TestRunUpgradeScriptSubstitutesFromAndTo(t *testing.T) {
	mailMessage.Reset()
	defer mailMessage.Reset()

	repo := &ImageConfig{Name: "library/nginx"}
	ok := runUpgradeScript(repo, "echo from=fromVersionNumber to=toVersionNumber", "1.2.3", "1.3.0")

	msg := mailMessage.String()
	if !strings.Contains(msg, "Successfully upgraded from 1.2.3 to 1.3.0") {
		t.Errorf("expected mail message to record the version change, got %q", msg)
	}
	if !ok {
		t.Error("runUpgradeScript() = false, want true for a succeeding script")
	}
}
