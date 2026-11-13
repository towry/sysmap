package smap

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxMountDepth = 8

// loader reads a root file and every file it mounts, and turns them into one model.
//
// A mounted file is a complete map of its own. Its ids stay local in the file, and in the
// composed model each one is prefixed with the id of the node that mounts it (ml.deploy_svc).
// Everything outside a mounted file is an `ext` stub inside it, which the mounting file joins
// to a real node with `bind`, so the file can still be checked on its own.
type loader struct {
	src          map[string]string // file path -> contents
	overrides    map[string]string // precomputed accept output, validated before writes
	diags        []Diag
	diagrams     []diagramSource // Mermaid files, in read order, for the version hash
	vocabSources []diagramSource // vocabulary bytes, never writable map inputs
}

type diagramSource struct{ path, text string }

func (l *loader) add(file string, line int, level, format string, args ...any) {
	l.diags = append(l.diags, Diag{File: file, Line: line, Level: level, Msg: fmt.Sprintf(format, args...)})
}

// read parses one file, tags everything in it with the path and runs the per-file checks.
func (l *loader) read(path string) (*Model, error) {
	source, exists := l.overrides[path]
	if !exists {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		source = string(data)
	}
	l.src[path] = source
	m, diags := Parse(source)
	for _, n := range m.Nodes {
		n.File = path
	}
	for i := range m.Edges {
		m.Edges[i].File = path
	}
	for i := range m.Flows {
		m.Flows[i].File = path
	}
	for i := range m.VocabDeclarations {
		m.VocabDeclarations[i].File = path
	}
	for _, d := range append(diags, m.checkLocal()...) {
		d.File = path
		l.diags = append(l.diags, d)
	}
	l.loadDiagrams(m)
	m.Files = []string{path}
	m.FileVersions[0].File = path
	return m, nil
}

// loadDiagrams reads the Mermaid files a node's `@` refs point at. A path is tried next to
// the .smap file first, then from the repository root, so a map in a subdirectory can use
// either style. A missing or unreadable file is an error on the ref's own line.
func (l *loader) loadDiagrams(m *Model) {
	for _, n := range m.annotationOwners() {
		seen := map[string]bool{}
		for i, ref := range n.Refs {
			if !isDiagramPath(ref) || seen[ref] {
				continue
			}
			seen[ref] = true
			line := n.Line
			if i < len(n.RefLines) {
				line = n.RefLines[i]
			}
			text, path, err := readDiagram(n.File, ref)
			if (n.Mark == "-" || m.removed(n.ID)) && !errors.Is(err, errDiagramPath) {
				continue // Removed owners retain path safety, not diagram existence.
			}
			if err != nil {
				switch {
				case errors.Is(err, errDiagramPath):
					l.add(n.File, line, "error", "diagram %q must be relative to the .smap file and inside %s", ref, repoRoot(n.File))
				case os.IsNotExist(err):
					l.add(n.File, line, "error", "diagram %q does not exist (looked next to the map and from the repository root)", ref)
				default:
					l.add(n.File, line, "error", "cannot read diagram %q: %v", ref, err)
				}
				continue
			}
			l.diagrams = append(l.diagrams, diagramSource{path: path, text: text})
			n.Diagrams = append(n.Diagrams, Diagram{Path: ref, Text: text})
		}
	}
}

func isDiagramPath(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".mmd") || strings.HasSuffix(lower, ".mermaid")
}

// Registrations are resolved only after composition. Language identities never
// acquire mount prefixes, while one canonical source contributes bytes just once.
func (l *loader) loadVocabulary(m *Model) {
	seen := map[string]bool{}
	contexts := map[string]string{}
	for _, declaration := range m.VocabDeclarations {
		text, file, err := readDiagram(declaration.File, declaration.Path)
		if err != nil {
			l.add(file, 1, "error", "vocabulary registered at %s:%d: cannot read %q: %v", declaration.File, declaration.Line, declaration.Path, err)
			continue
		}
		identity := canonicalFile(file)
		if seen[identity] {
			continue
		}
		seen[identity] = true
		l.vocabSources = append(l.vocabSources, diagramSource{path: file, text: text})
		v, diags := decodeVocabulary(text, file, declaration.File)
		l.diags = append(l.diags, diags...)
		if v == nil {
			continue
		}
		if previous, exists := contexts[v.Context.ID]; exists {
			l.add(file, v.Lines["context.id"], "error", "vocabulary context.id %q conflicts with different source %s", v.Context.ID, previous)
			continue
		}
		contexts[v.Context.ID] = file
		m.Vocabulary = append(m.Vocabulary, v)
	}
	terms := m.vocabularyTerms()
	for _, id := range m.Order {
		if m.removed(id) {
			continue
		}
		for _, ref := range m.Nodes[id].Terms {
			if term := terms[ref.ID]; term != nil {
				term.Nodes = append(term.Nodes, id)
			}
		}
	}
}

// readDiagram returns the text and the path it was read from. An absolute path, a URL and a
// path that resolves outside the repository root are rejected, so a shared map cannot embed
// an arbitrary local file. Otherwise the map's directory wins over the repository root.
func readDiagram(file, ref string) (string, string, error) {
	p := filepath.FromSlash(ref)
	if filepath.IsAbs(p) || strings.Contains(ref, "://") {
		return "", p, errDiagramPath
	}
	root, err := filepath.Abs(repoRoot(file))
	if err != nil {
		return "", p, err
	}
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		rootReal = root
	}
	candidates := []string{
		filepath.Join(filepath.Dir(file), p),
		filepath.Join(root, p),
	}
	var first error
	safeCandidate := false
	unsafeSymlink := false
	for _, candidate := range candidates {
		if !insideDir(root, candidate) {
			continue
		}
		if !insideRepoSymlinks(rootReal, candidate) {
			unsafeSymlink = true
			continue
		}
		safeCandidate = true
		// Resolve links before reading: a symlink inside the repository can point outside it.
		real, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			if first == nil || (os.IsNotExist(first) && !os.IsNotExist(err)) {
				first = err
			}
			continue
		}
		if !insideDir(rootReal, real) {
			continue
		}
		data, err := os.ReadFile(real)
		if err != nil {
			if first == nil || (os.IsNotExist(first) && !os.IsNotExist(err)) {
				first = err
			}
			continue
		}
		return string(data), candidate, nil
	}
	if first != nil && !os.IsNotExist(first) {
		return "", candidates[0], first
	}
	if !safeCandidate || unsafeSymlink {
		return "", candidates[0], errDiagramPath
	}
	if first != nil {
		return "", candidates[0], first
	}
	return "", candidates[0], os.ErrNotExist
}

var errDiagramPath = errors.New("diagram path must be relative and inside the repository")

// insideDir reports whether path resolves under root, after cleaning but not following links.
func insideDir(root, path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// expand mounts every file m asks for, then resolves the binds. All mounts come first, so a
// bind may name a node in a sibling mount that appears later in the file.
func (l *loader) expand(m *Model, stack []string) {
	ids := append([]string(nil), m.Order...)
	mounted := map[string]bool{}
	for _, id := range ids {
		n := m.Nodes[id]
		if n.Mount != "" {
			mounted[id] = l.mount(m, n, stack)
		} else if len(n.Binds) > 0 {
			l.add(n.File, n.Binds[0].Line, "error", "bind %q must sit under a node that mounts a file", n.Binds[0].Stub)
		}
	}
	rewired := map[int]bool{}
	for _, id := range ids {
		if n := m.Nodes[id]; mounted[id] {
			l.bind(m, n, rewired)
		}
	}
	// A bind can turn an ext stub into a core node, which changes what the edge rules say.
	for i := range m.Edges {
		if rewired[i] {
			m.checkEdge(m.Edges[i], func(line int, level, format string, args ...any) {
				l.add(m.Edges[i].File, line, level, format, args...)
			})
		}
	}
}

func (l *loader) mount(m *Model, n *Node, stack []string) bool {
	m.index = nil
	if filepath.IsAbs(n.Mount) || strings.Contains(n.Mount, "://") {
		l.add(n.File, n.MountLine, "error", "mount path %q must be relative to the file that mounts it", n.Mount)
		return false
	}
	path := filepath.Clean(filepath.Join(filepath.Dir(n.File), n.Mount))
	abs, _ := filepath.Abs(path)
	for _, s := range stack {
		if s == abs {
			l.add(n.File, n.MountLine, "error", "mount cycle: %s is already being mounted above %q", path, n.ID)
			return false
		}
	}
	if len(stack) > maxMountDepth {
		l.add(n.File, n.MountLine, "error", "mounts nest deeper than %d mounts", maxMountDepth)
		return false
	}
	child, err := l.read(path)
	if err != nil {
		l.add(n.File, n.MountLine, "error", "cannot read mounted file %s: %v", path, err)
		return false
	}
	if m.format2() != child.format2() || m.format3() != child.format3() {
		l.add(n.File, n.MountLine, "error", "mixed map formats: migrate every reachable mounted file to the same effective format (legacy, 2 or 3) together")
		return false
	}
	l.expand(child, append(stack, abs))
	m.VocabDeclarations = append(m.VocabDeclarations, child.VocabDeclarations...)

	prefix := n.ID + "."
	for _, cid := range child.Order {
		cn := child.Nodes[cid]
		cn.ID = prefix + cid
		if cn.Parent == "" {
			cn.Parent = n.ID
			n.Children = append(n.Children, cn.ID)
		} else {
			cn.Parent = prefix + cn.Parent
		}
		for i, c := range cn.Children {
			cn.Children[i] = prefix + c
		}
		m.Nodes[cn.ID] = cn
		m.Order = append(m.Order, cn.ID)
	}
	for _, e := range child.Edges {
		e.From, e.To = prefix+e.From, prefix+e.To
		if e.Scope == "" {
			e.Scope = n.ID
		} else {
			e.Scope = prefix + e.Scope
		}
		m.Edges = append(m.Edges, e)
	}
	for _, f := range child.Flows {
		f.ID = prefix + f.ID
		for i := range f.Steps {
			f.Steps[i].From, f.Steps[i].To = prefix+f.Steps[i].From, prefix+f.Steps[i].To
		}
		if f.Scope == "" {
			f.Scope = n.ID
		} else {
			f.Scope = prefix + f.Scope
		}
		m.Flows = append(m.Flows, f)
	}
	for k, v := range child.Alias {
		m.Alias[prefix+k] = prefix + v
	}
	for _, f := range child.Files {
		known := false
		for _, g := range m.Files {
			known = known || g == f
		}
		if !known {
			m.Files = append(m.Files, f)
			for _, version := range child.FileVersions {
				if version.File == f {
					m.FileVersions = append(m.FileVersions, version)
					break
				}
			}
		}
	}
	if n.Desc == "" {
		n.Desc = child.Desc
	}
	return true
}

// resolve follows aliases left by earlier binds, so a bind may name a node that was itself a stub.
func (m *Model) resolve(id string) string {
	for i := 0; i < 16; i++ {
		next, ok := m.Alias[id]
		if !ok {
			break
		}
		id = next
	}
	return id
}

func (l *loader) bind(m *Model, n *Node, rewired map[int]bool) {
	m.index = nil
	for _, b := range n.Binds {
		stubID := n.ID + "." + b.Stub
		fail := func(format string, args ...any) { l.add(n.File, b.Line, "error", format, args...) }
		if to, done := m.Alias[stubID]; done {
			fail("%q is already bound to %q", b.Stub, to)
			continue
		}
		stub := m.Nodes[stubID]
		switch {
		case stub == nil:
			fail("bind: the mounted file %s has no node %q", n.Mount, b.Stub)
			continue
		case stub.Kind != Ext:
			fail("bind: %q is a %s node; only an ext stub can be bound", b.Stub, stub.Kind)
			continue
		case len(stub.Children) > 0:
			fail("bind: %q has children; bind a leaf stub", b.Stub)
			continue
		}
		target := m.resolve(b.Target)
		switch {
		case m.Nodes[target] == nil:
			fail("bind: unknown target %q", b.Target)
			continue
		case m.InSubtree(target, n.ID):
			fail("bind: target %q is inside the file it is bound from", b.Target)
			continue
		}

		for i := range m.Edges {
			e := &m.Edges[i]
			if e.From == stubID || e.To == stubID {
				if e.From == stubID {
					e.From = target
				}
				if e.To == stubID {
					e.To = target
				}
				rewired[i] = true
			}
		}
		for fi := range m.Flows {
			for si := range m.Flows[fi].Steps {
				s := &m.Flows[fi].Steps[si]
				if s.From == stubID {
					s.From = target
				}
				if s.To == stubID {
					s.To = target
				}
			}
		}
		for di, d := range stub.Detail {
			if key, _, ok := detailKey(d); ok && (key == detailGateway || key == detailMirror) {
				line := stub.Line
				if di < len(stub.DetailLines) {
					line = stub.DetailLines[di]
				}
				l.add(stub.File, line, "warn", "detail %q on bound ext stub %q is ignored after bind; declare it on target %q instead", d, b.Stub, target)
			}
		}
		m.Alias[stubID] = target
		m.remove(stubID)
		// An ext container that only held bound stubs has nothing left to show.
		for p := stub.Parent; p != n.ID; {
			pn := m.Nodes[p]
			if pn.Kind != Ext || len(pn.Children) > 0 || pn.Mount != "" || m.namesNode(p) {
				break
			}
			m.remove(p)
			p = pn.Parent
		}
	}
}

// remove takes a node out of the tree and the declaration order.
func (m *Model) remove(id string) {
	m.index = nil
	n := m.Nodes[id]
	if p := m.Nodes[n.Parent]; p != nil {
		p.Children = without(p.Children, id)
	}
	m.Roots = without(m.Roots, id)
	m.Order = without(m.Order, id)
	delete(m.Nodes, id)
}

func without(list []string, id string) []string {
	out := make([]string, 0, len(list))
	for _, x := range list {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

// namesNode reports whether any edge or flow step names id.
func (m *Model) namesNode(id string) bool {
	for _, e := range m.Edges {
		if e.From == id || e.To == id {
			return true
		}
	}
	for _, f := range m.Flows {
		for _, s := range f.Steps {
			if s.From == id || s.To == id {
				return true
			}
		}
	}
	return false
}
