package smap

import (
	"os"
	"strings"
	"testing"
)

func TestReleaseChangesAreOrdered(t *testing.T) {
	previous := "v0.1.1"
	for _, release := range releaseChanges {
		if !releaseVersion.MatchString(release.version) || compareReleases(previous, release.version) >= 0 {
			t.Fatalf("release %q must be stable and strictly after %s", release.version, previous)
		}
		if strings.TrimSpace(release.change) == "" {
			t.Fatalf("release %s needs guidance, even when checks did not change", release.version)
		}
		previous = release.version
	}
}

// The release workflow sets this variable before running GoReleaser. LookupEnv
// distinguishes a normal local test run from a broken release step with no tag.
func TestReleaseTagRecorded(t *testing.T) {
	tag, releasing := os.LookupEnv("SYSMAP_RELEASE_TAG")
	if !releasing {
		t.Skip("not a release; set SYSMAP_RELEASE_TAG to validate a tag")
	}
	for _, release := range releaseChanges {
		if release.version == tag && strings.TrimSpace(release.change) != "" {
			return
		}
	}
	t.Fatalf("release tag %q has no releaseChanges entry; record its format/check changes (or explicitly record no changes) before publishing", tag)
}

func TestGuidanceReleaseBoundaries(t *testing.T) {
	old := ProgramVersion
	t.Cleanup(func() { ProgramVersion = old })
	for _, current := range releaseChanges {
		ProgramVersion = current.version
		for _, reviewed := range releaseChanges {
			got := (FileVersion{Format: "1", Reviewed: reviewed.version}).Guidance()
			switch compareReleases(reviewed.version, current.version) {
			case 0:
				if !strings.Contains(got, "Reviewed with this release") {
					t.Fatalf("same release: %s", got)
				}
			case 1:
				if !strings.Contains(got, "newer Sysmap release") {
					t.Fatalf("downgrade: %s", got)
				}
			case -1:
				last := -1
				for _, change := range releaseChanges {
					want := compareReleases(reviewed.version, change.version) < 0 && compareReleases(change.version, current.version) <= 0
					at := strings.Index(got, change.version+": "+change.change)
					if (at >= 0) != want {
						t.Fatalf("%s to %s: presence of %s = %t, want %t: %s", reviewed.version, current.version, change.version, at >= 0, want, got)
					}
					if want {
						if at <= last {
							t.Fatalf("changes out of order: %s", got)
						}
						last = at
					}
				}
			}
		}
	}
}

func TestGuidanceHistoricalIntroductions(t *testing.T) {
	old := ProgramVersion
	t.Cleanup(func() { ProgramVersion = old })
	// These boundaries come from adjacent local tag diffs, not the bug report's
	// illustrative v0.1.8 multi-store-join placeholder.
	tests := []struct {
		before, introduced, phrase string
	}{
		{"v0.1.2", "v0.1.3", "validates their syntax and placement"},
		{"v0.1.7", "v0.1.8", "adds check --touched"},
		{"v0.1.8", "v0.1.9", "check warns on independently fed multi-store joins"},
		{"v0.1.11", "v0.1.12", "check validates gateway: and mirror: contracts"},
		{"v0.1.12", "v0.1.13", "store write chains trace external sources"},
		{"v0.1.13", "v0.2.0", "format 2 makes data flow explicit"},
		{"v0.2.2", "v0.3.0", "format 3 inherits format 2"},
	}
	for _, test := range tests {
		ProgramVersion = test.before
		f := FileVersion{Format: "1", Reviewed: "v0.1.1"}
		if got := f.Guidance(); strings.Contains(got, test.phrase) {
			t.Fatalf("%s attributed before %s: %s", test.phrase, test.introduced, got)
		}
		ProgramVersion = test.introduced
		if got := f.Guidance(); !strings.Contains(got, test.phrase) {
			t.Fatalf("missing introduction at %s: %s", test.introduced, got)
		}
	}
}

func TestGuidanceUnknownHistoryAndMetadata(t *testing.T) {
	old := ProgramVersion
	t.Cleanup(func() { ProgramVersion = old })
	tests := []struct {
		reviewed, current, want string
	}{
		{"v0.1.1", "v0.1.2", "v0.1.1 to v0.1.2: the file format and checks did not change."},
		{"", "v0.1.13", "Review version is unknown"},
		{"not-a-release", "v0.1.13", "Review version is unknown"},
		{"v0.1.2", "dev", "not a stable release"},
		{"v0.1.2", "v0.2.0-rc.1", "not a stable release"},
		{"v0.2.2", "v0.3.0-ul.1", "not a stable release"},
		{"v0.3.0-ul.1", "v0.3.0", "Review version is unknown"},
		{"v0.1.13", "v0.1.14", "No recorded release changes apply to this span; no verified migration checklist"},
		{"v0.0.9", "v0.1.1", "no verified migration checklist"},
		{"v0.0.9", "v0.1.13", "Release history is incomplete"},
		{"v0.1.5", "v0.1.14", "Release history is incomplete"},
		{"v0.1.12", "v0.1.14", "v0.1.13: store write chains"},
	}
	for _, test := range tests {
		ProgramVersion = test.current
		got := (FileVersion{Format: "1", Reviewed: test.reviewed}).Guidance()
		if !strings.Contains(got, test.want) {
			t.Fatalf("%s to %s: want %q in %s", test.reviewed, test.current, test.want, got)
		}
	}
	ProgramVersion = "v0.1.13"
	got := (FileVersion{File: "maps/team's map.smap", Reviewed: "v0.1.5"}).Guidance()
	for _, want := range []string{"File format is undeclared", "sysmap check --refs 'maps/team'\\''s map.smap'", "v0.1.8:", "v0.1.9:", "v0.1.12:", "v0.1.13:"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}

func TestPrereleaseVersionIdentityIsNotStableReview(t *testing.T) {
	old := ProgramVersion
	t.Cleanup(func() { ProgramVersion = old })
	SetProgramVersion("0.3.0-ul.1")
	if ProgramVersion != "v0.3.0-ul.1" {
		t.Fatalf("lost prerelease identity: %q", ProgramVersion)
	}
	m := &Model{FileVersions: []FileVersion{{File: "shop.smap", Format: "3", Reviewed: "v0.2.2"}}}
	got := m.VersionText()
	for _, want := range []string{"sysmap version: v0.3.0-ul.1", "format 3", "not a stable release"} {
		if !strings.Contains(got, want) {
			t.Errorf("version output lacks %q: %s", want, got)
		}
	}
	if releaseVersion.MatchString(ProgramVersion) {
		t.Fatal("prerelease must not qualify as sysmap-reviewed-with")
	}
}
