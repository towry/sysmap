package smap

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DefaultFiles are tried in order when no file is named.
var DefaultFiles = []string{"system.smap", ".sysmap/system.smap"}

// Resolve picks the model file: the argument, then $SYSMAP_FILE, then the defaults.
func Resolve(arg string) (string, error) {
	if arg != "" {
		return arg, nil
	}
	if env := os.Getenv("SYSMAP_FILE"); env != "" {
		return env, nil
	}
	for _, f := range DefaultFiles {
		if _, err := os.Stat(f); err == nil {
			return f, nil
		}
	}
	return "", fmt.Errorf("no model file: pass a path, set SYSMAP_FILE, or create %s", strings.Join(DefaultFiles, " or "))
}

// Load reads a map and every file it mounts. It returns the combined source (what a version
// hash should cover), the composed model and every diagnostic, each with its file.
func Load(path string) (string, *Model, []Diag, error) {
	return loadSources(path, nil)
}

func loadSources(path string, sources map[string]string) (string, *Model, []Diag, error) {
	l := &loader{src: map[string]string{}, overrides: sources}
	m, err := l.read(path)
	if err != nil {
		return "", nil, nil, err
	}
	abs, _ := filepath.Abs(path)
	l.expand(m, []string{abs})
	l.loadVocabulary(m)
	// Flows, cycles, store joins, gateways and mirrors are decided on the composed model, after every bind has been applied.
	l.diags = append(l.diags, m.checkFlows()...)
	l.diags = append(l.diags, m.checkCycles()...)
	l.diags = append(l.diags, m.checkStoreJoins()...)
	l.diags = append(l.diags, m.checkGateways()...)
	l.diags = append(l.diags, m.checkMirrors()...)
	l.diags = append(l.diags, m.checkAccess()...)
	l.diags = append(l.diags, m.checkPlan()...)
	l.diags = append(l.diags, m.checkVocabulary()...)
	return l.source(m), m, l.finish(m), nil
}

// source is the root file alone for a single-file map, otherwise every file in order. The
// diagram text is part of it so a changed .mmd changes the version hash the page polls.
func (l *loader) source(m *Model) string {
	var b strings.Builder
	if len(m.Files) == 1 {
		b.WriteString(l.src[m.Files[0]])
	} else {
		for _, f := range m.Files {
			fmt.Fprintf(&b, "# file: %s\n%s\n", f, l.src[f])
		}
	}
	for _, d := range l.diagrams {
		fmt.Fprintf(&b, "\n# diagram: %s\n%s\n", d.path, d.text)
	}
	for _, v := range l.vocabSources {
		fmt.Fprintf(&b, "\n# vocabulary: %s\n%s\n", v.path, v.text)
	}
	return b.String()
}

// finish drops repeated diagnostics, orders them by file then line, and leaves the file
// name off a single-file map, where it would only repeat the path the caller already has.
func (l *loader) finish(m *Model) []Diag {
	order := map[string]int{}
	for i, f := range m.Files {
		order[f] = i
	}
	for _, d := range l.diags {
		if _, exists := order[d.File]; !exists {
			order[d.File] = len(order)
		}
	}
	seen := map[Diag]bool{}
	var out []Diag
	for _, d := range l.diags {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if order[out[i].File] != order[out[j].File] {
			return order[out[i].File] < order[out[j].File]
		}
		return out[i].Line < out[j].Line
	})
	if l.single(m) {
		for i := range out {
			if out[i].File == m.Files[0] {
				out[i].File = ""
			}
		}
	}
	return out
}

// single reports a map with one file and no mount declarations. A mount that failed still
// makes the map multi-file for diagnostics, even though only the root file was read.
func (l *loader) single(m *Model) bool {
	if len(m.Files) != 1 {
		return false
	}
	for _, n := range m.Nodes {
		if n.Mount != "" {
			return false
		}
	}
	return true
}

// HasErrors reports whether any diagnostic is an error.
func HasErrors(diags []Diag) bool {
	for _, d := range diags {
		if d.Level == "error" {
			return true
		}
	}
	return false
}

// Accept applies local plan marks, including removal of declaration subtrees and
// incident edges. AcceptFiles additionally validates the composed result.
func Accept(source string) (string, int) {
	return acceptSource(source, nil)
}

func acceptSource(source string, incident map[int]bool) (string, int) {
	m, _ := Parse(source)
	drop := map[int]bool{}
	metadata := func(line int, details, refs []int) {
		drop[line] = true
		for _, ln := range details {
			drop[ln] = true
		}
		for _, ln := range refs {
			drop[ln] = true
		}
	}
	strip := map[int]bool{}
	total := 0
	for _, id := range m.Order {
		n := m.Nodes[id]
		if n.Mark != "" {
			total++
		}
		if m.removed(id) {
			metadata(n.Line, n.DetailLines, n.RefLines)
			if n.MountLine > 0 {
				drop[n.MountLine] = true
			}
			for _, b := range n.Binds {
				drop[b.Line] = true
			}
		} else if n.Mark != "" {
			strip[n.Line] = true
		}
	}
	for _, e := range m.Edges {
		if e.Mark != "" {
			total++
		}
		if e.Mark == "-" || m.removed(e.From) || m.removed(e.To) || incident[e.Line] {
			metadata(e.Line, e.DetailLines, e.RefLines)
		} else if e.Mark == "+" {
			strip[e.Line] = true
		}
	}
	lines := strings.Split(source, "\n")
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if drop[i+1] {
			continue
		}
		if strip[i+1] {
			line = line[:len(line)-len(strings.TrimLeft(line, " \t"))] + strings.TrimLeft(t[1:], " \t")
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n"), total
}

// canonicalFile identifies shared source files even through mount path aliases.
func canonicalFile(file string) string {
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real
	}
	abs, err := filepath.Abs(file)
	if err == nil {
		return abs
	}
	return filepath.Clean(file)
}

// AcceptFiles precomputes and validates every surviving file before writing any
// output. A removed mount detaches its source, rather than editing that source.
func AcceptFiles(files []string) (markers int, writtenFiles []string, err error) {
	if len(files) == 0 {
		return 0, nil, nil
	}
	_, m, diags, err := Load(files[0])
	if err != nil {
		return 0, nil, err
	}
	if HasErrors(diags) {
		return 0, nil, fmt.Errorf("cannot accept a map with errors: %s", diags[0].Msg)
	}
	if gates := m.CheckAccept(); HasErrors(gates) {
		// Report the blocking error, not an earlier warning that merely precedes it.
		for _, d := range gates {
			if d.Level == "error" {
				return 0, nil, fmt.Errorf("cannot accept: %s", d.Msg)
			}
		}
		return 0, nil, fmt.Errorf("cannot accept: %s", gates[0].Msg)
	}
	incident := map[string]map[int]bool{}
	for _, e := range m.Edges {
		if m.removed(e.Scope) {
			continue
		}
		file := canonicalFile(e.File)
		if incident[file] == nil {
			incident[file] = map[int]bool{}
		}
		remove := e.Mark == "-" || m.removed(e.From) || m.removed(e.To)
		if prior, exists := incident[file][e.Line]; exists && prior != remove {
			return 0, nil, fmt.Errorf("cannot accept: shared edge at %s:%d is retained and removed by different surviving mount instances; adjust binds or split the source", file, e.Line)
		}
		incident[file][e.Line] = remove
	}
	sources := map[string]string{}
	counts := map[string]int{}
	changed := map[string]bool{}
	for _, file := range m.Files {
		real := canonicalFile(file)
		data, err := os.ReadFile(file)
		if err != nil {
			return 0, nil, err
		}
		sources[file], counts[real] = acceptSource(string(data), incident[real])
		changed[real] = sources[file] != string(data)
	}
	_, post, diags, err := loadSources(files[0], sources)
	if err != nil {
		return 0, nil, err
	}
	if HasErrors(diags) {
		return 0, nil, fmt.Errorf("post-accept map is invalid: %s", diags[0].Msg)
	}
	// Missing flow edges are warnings during planning, but must not be silently
	// accepted when an edge or endpoint was removed.
	for _, f := range post.Flows {
		for _, s := range f.Steps {
			if len(post.stepEdges(s)) == 0 && len(m.stepEdges(s)) > 0 {
				return 0, nil, fmt.Errorf("post-accept flow %q has a dangling step", f.ID)
			}
		}
	}
	// Only surviving files that will actually be written cross the write boundary.
	// Detached sources and unchanged external mounts remain read-only.
	for _, file := range post.Files {
		real := canonicalFile(file)
		if changed[real] && repoRoot(real) != repoRoot(canonicalFile(files[0])) {
			return 0, nil, fmt.Errorf("accept cannot modify a composed map across repositories")
		}
	}
	total := 0
	written := map[string]bool{}
	for _, file := range post.Files {
		real := canonicalFile(file)
		if written[real] || !changed[real] {
			continue
		}
		if err := os.WriteFile(file, []byte(sources[file]), 0o644); err != nil {
			return total, writtenFiles, err
		}
		written[real] = true
		writtenFiles = append(writtenFiles, file)
		total += counts[real]
	}
	return total, writtenFiles, nil
}
