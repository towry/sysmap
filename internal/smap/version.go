package smap

import (
	"fmt"
	"regexp"
	"runtime/debug"
	"strings"
)

type FileVersion struct {
	File     string `json:"file"`
	Format   string `json:"format"`
	Reviewed string `json:"reviewed"`
	Advice   string `json:"advice"`
}

var releaseVersion = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// Keep one entry per release, oldest first, including releases with no migration.
// Historical entries were checked against the diffs between local release tags.
// The release workflow requires its tag to have an entry before publishing.
var releaseChanges = []struct{ version, change string }{
	{"v0.1.2", "the file format and checks did not change"},
	{"v0.1.3", "adds optional sysmap-format and sysmap-reviewed-with headers, validates their syntax and placement, and reports review guidance"},
	{"v0.1.4", "the file format and checks did not change; impact distinguishes wired dependents that must change from dependents to inspect, and reports reused shared node ids"},
	{"v0.1.5", "the file format and checks did not change (viewer layout and search improvements)"},
	{"v0.1.6", "the file format and checks did not change (mobile sidebar selection fix)"},
	{"v0.1.7", "the file format and checks did not change (viewer explanations and node id display)"},
	{"v0.1.8", "check --refs allows missing refs on planned + nodes while enforcing repository and symlink containment; adds check --touched; accept blocks unresolved open: caveats and missing or invalid planned-node refs"},
	{"v0.1.9", "check warns on independently fed multi-store joins without scope: on stores and join: on readers; flow steps are checked after mounts and binds, and cross-level flows are unfolded"},
	{"v0.1.10", "the file format and checks did not change (viewer diagram deep links and node scope resolution)"},
	{"v0.1.11", "the file format and checks did not change; adds show --planned, multi-id show, impact refs/caveats/tasks, and find searches @ refs"},
	{"v0.1.12", "check validates gateway: and mirror: contracts; impact includes fed stores and their readers"},
	{"v0.1.13", "store write chains trace external sources through business gateways, which can change multi-store join explanations"},
	// Planned release for the format and validation changes in this work.
	{"v0.2.0", "format 2 makes data flow explicit and adds node deletion, planned edges, and edge/flow details and refs; review new reserved-detail warnings, CLI argument/flag checks, check --strict/--json, anchored refs and touched-file coverage checks"},
	{"v0.2.1", "the file format and checks did not change; outline adds a convergence section of convergence points (←N >= 2) with their edges and a (nodes) marker on isolated nodes"},
	{"v0.2.2", "the file format and checks did not change (viewer cross-scope link badge and active node edge isolation)"},
	// Stable target, also checked with SYSMAP_RELEASE_TAG=v0.3.0 for UL prereleases.
	// This entry does not assert that a stable or prerelease has been published.
	{"v0.3.0", "format 3 inherits format 2 and adds registered schema-1 vocabulary JSON and node terms; check vocabulary identities, strict JSON fields, repository-contained sources and term/distinction references, plus vocabulary refs with check --refs; migrate the whole mounted tree to 3 only when adopting vocabulary, keep format 1/2 otherwise; vocab reads atomic cores or stable pages, --part selects optional content and --full only lifts the same selection's capacity limit"},
	{"v0.4.0", "the file format and checks did not change; multi-token #anchors match across whitespace runs and line wrapping, format 2/3 warn on @ path:line, formats 2/3 warn on free-text map prose over 240 runes or more than five lines per node (failures only under --strict), and human output stops at 3600 characters"},
}

var ProgramVersion = "dev"

func SetProgramVersion(version string) {
	if version == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
	}
	if version != "dev" && !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	ProgramVersion = version
}

// Guidance is the migration advice shared by text, JSON and the viewer.
func (f FileVersion) Guidance() string {
	check := "sysmap check --refs '" + strings.ReplaceAll(f.File, "'", "'\\''") + "'"
	if f.File == "" {
		check = "sysmap check --refs <file>"
	}
	prefix := ""
	if f.Format == "" {
		prefix = "File format is undeclared. Review the relevant sysmap spec sections before declaring it. "
	}
	if f.Reviewed == "" || !releaseVersion.MatchString(f.Reviewed) {
		return prefix + "Review version is unknown. Run " + check + " and review the relevant sysmap spec sections before recording the version used."
	}
	if !releaseVersion.MatchString(ProgramVersion) {
		return prefix + "Current program version is not a stable release; upgrade guidance is unknown. Run " + check + " and review the relevant sysmap spec sections."
	}
	if f.Reviewed == ProgramVersion {
		return prefix + "Reviewed with this release. Version metadata does not verify map accuracy; run " + check + "."
	}
	if compareReleases(f.Reviewed, ProgramVersion) > 0 {
		return prefix + "This file was reviewed with a newer Sysmap release. Upgrade Sysmap before reviewing it; do not replace its recorded review version with an older one."
	}
	var changes []string
	// v0.1.1 is the baseline for the first verified release diff.
	reviewedKnown, currentKnown := f.Reviewed == "v0.1.1", false
	for _, release := range releaseChanges {
		reviewedKnown = reviewedKnown || f.Reviewed == release.version
		currentKnown = currentKnown || ProgramVersion == release.version
		if compareReleases(f.Reviewed, release.version) < 0 && compareReleases(release.version, ProgramVersion) <= 0 {
			changes = append(changes, release.version+": "+release.change)
		}
	}
	if len(changes) == 0 {
		return prefix + "No recorded release changes apply to this span; no verified migration checklist is available. Run " + check + " and review the relevant sysmap spec sections before updating the review version."
	}
	// A single release needs no repeated version label; retain the original
	// v0.1.1 to v0.1.2 wording without a special-case migration rule.
	if len(changes) == 1 && currentKnown {
		_, changes[0], _ = strings.Cut(changes[0], ": ")
	}
	advice := prefix + f.Reviewed + " to " + ProgramVersion + ": " + strings.Join(changes, "; ") + ". "
	if !reviewedKnown || !currentKnown {
		advice += "Release history is incomplete for this span; unlisted releases may require additional review. "
	}
	return advice + "Run " + check + ", review the relevant sysmap spec sections and the map against the code, then update the reviewed version."
}

func compareReleases(left, right string) int {
	a, b := releaseVersion.FindStringSubmatch(left), releaseVersion.FindStringSubmatch(right)
	if a == nil || b == nil {
		return 0
	}
	for i := 1; i <= 3; i++ {
		if len(a[i]) != len(b[i]) {
			if len(a[i]) > len(b[i]) {
				return 1
			}
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
		if a[i] < b[i] {
			return -1
		}
	}
	return 0
}

func (m *Model) VersionText() string {
	var out strings.Builder
	fmt.Fprintf(&out, "sysmap version: %s\n", ProgramVersion)
	for _, f := range m.FileVersions {
		format, reviewed := f.Format, f.Reviewed
		if format == "" {
			format = "undeclared"
		}
		if reviewed == "" {
			reviewed = "unknown"
		}
		fmt.Fprintf(&out, "%s: format %s, reviewed with %s\n  %s\n", f.File, format, reviewed, f.Guidance())
	}
	return out.String()
}
