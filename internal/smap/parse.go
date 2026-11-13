package smap

import (
	"fmt"
	"regexp"
	"strings"
)

type Diag struct {
	File  string `json:"file,omitempty"` // the .smap file the line is in; empty for a single-file map
	Line  int    `json:"line"`
	Level string `json:"level"` // "error" | "warn"
	Msg   string `json:"msg"`
}

// A node declares a local id: no dot, because the dot joins a mount's id to an id inside it
// (ml.deploy_svc). An edge, a flow step or a bind target may name such a dotted id.
const (
	idPat  = `([A-Za-z0-9_-]+)`
	refPat = `([A-Za-z0-9_.-]+)`
)

var (
	sysRe  = regexp.MustCompile(`^system(?:\s+"([^"]*)")?(?:\s*:\s*(.*))?$`)
	flowRe = regexp.MustCompile(`^flow\s+` + idPat + `(?:\s+"([^"]*)")?(?:\s*:\s*(.*))?$`)
	nodeRe = regexp.MustCompile(`^(?:([+~-])\s+)?(core|biz|ext)\s+` + idPat + `(?:\s+"([^"]*)")?(?:\s*:\s*(.*))?$`)
	edgeRe = regexp.MustCompile(`^` + refPat + `\s+(->|~>)\s+` + refPat + `(?:\s*:\s*(.*))?$`)

	mountRe          = regexp.MustCompile(`^mount\s+(\S+)$`)
	bindRe           = regexp.MustCompile(`^bind\s+` + idPat + `\s*=\s*` + refPat + `$`)
	versionCommentRe = regexp.MustCompile(`^#\s*sysmap-(?:format|reviewed-with)(?:\b|:)`)
)

type frame struct {
	n     *Node
	level int
}

// Parse reads the sysmap language. It reports every syntax problem with its line
// and still returns the model built from the lines that were valid.
func Parse(src string) (*Model, []Diag) {
	src = strings.TrimPrefix(src, "\ufeff") // a BOM from some editors
	m := &Model{Nodes: map[string]*Node{}, Alias: map[string]string{}}
	var diags []Diag
	fail := func(line int, format string, args ...any) {
		diags = append(diags, Diag{Line: line, Level: "error", Msg: fmt.Sprintf(format, args...)})
	}

	var stack []frame
	var last *Node
	lastEdge := -1
	lastEdgeLevel := -1
	flow := -1 // index into m.Flows of the open flow
	fileVersion := FileVersion{}
	seenVersion := map[string]bool{}
	contentStarted := false
	modern := false

	for i, raw := range strings.Split(src, "\n") {
		ln := i + 1
		raw = strings.TrimRight(raw, "\r")
		t := strings.TrimSpace(raw)
		if versionCommentRe.MatchString(t) {
			key, value, ok := strings.Cut(strings.TrimPrefix(t, "# "), ":")
			if !ok || (key != "sysmap-format" && key != "sysmap-reviewed-with") {
				fail(ln, "malformed sysmap version declaration")
				continue
			}
			if seenVersion[key] || contentStarted || raw != t {
				fail(ln, "%s must appear once at the top of the file", key)
				continue
			}
			seenVersion[key] = true
			value = strings.TrimSpace(value)
			if key == "sysmap-format" {
				if value != "1" && value != "2" && value != "3" {
					fail(ln, "unsupported or invalid sysmap format %q; this version supports formats 1, 2 and 3", value)
				}
				fileVersion.Format = value
				modern = value == "2" || value == "3"
			} else {
				if !releaseVersion.MatchString(value) {
					fail(ln, "invalid sysmap reviewed version %q; expected a stable release such as v0.1.2", value)
				}
				fileVersion.Reviewed = value
			}
			continue
		}
		if t == "" || t[0] == '#' {
			continue
		}
		contentStarted = true
		lead := raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))]
		if strings.Contains(lead, "\t") {
			fail(ln, "indent with 2 spaces, not tabs")
			continue
		}
		if len(lead)%2 != 0 {
			fail(ln, "indent must be a multiple of 2 spaces")
			continue
		}
		level := len(lead) / 2
		if level == 0 {
			flow = -1
		}
		edgeMark := ""
		if len(t) > 2 && (t[:2] == "+ " || t[:2] == "- ") && edgeRe.MatchString(t[2:]) {
			edgeMark, t = t[:1], t[2:]
			if flow >= 0 && level > 0 {
				fail(ln, "plan marks belong to edges, not flow steps")
				continue
			}
			if !modern {
				fail(ln, "planned edges require # sysmap-format: 2")
				continue
			}
		}

		switch {
		// A keyword may also be a node ID; valid edges and flow steps keep
		// their existing grammar, including after a plan mark was stripped.
		case (t == "vocab" || strings.HasPrefix(t, "vocab ")) && !edgeRe.MatchString(t):
			ref := strings.TrimSpace(strings.TrimPrefix(t, "vocab"))
			if fileVersion.Format != "3" || level != 0 || len(m.Flows) > 0 {
				fail(ln, "vocab requires format 3 at the top level before the first flow")
				continue
			}
			if len(ref) < 3 || ref[0] != '"' || ref[len(ref)-1] != '"' || strings.ContainsAny(ref[1:len(ref)-1], "\"\\\r\n") || strings.TrimSpace(ref[1:len(ref)-1]) == "" {
				fail(ln, "vocab requires a non-empty double-quoted path without escapes")
				continue
			}
			m.VocabDeclarations = append(m.VocabDeclarations, VocabDeclaration{Path: ref[1 : len(ref)-1], Line: ln})
			stack, last = nil, nil
			lastEdge = -1
		case t[0] == '|' || t[0] == '@':
			var details, refs *[]string
			var detailLines, refLines *[]int
			switch {
			case flow >= 0 && level == 1 && len(m.Flows[flow].Steps) == 0 && modern:
				f := &m.Flows[flow]
				details, refs, detailLines, refLines = &f.Detail, &f.Refs, &f.DetailLines, &f.RefLines
			case flow >= 0:
				fail(ln, "flow metadata requires format 2 and must precede the first step; step metadata is not supported")
				continue
			case last != nil && (!modern || level == stack[len(stack)-1].level+1):
				details, refs, detailLines, refLines = &last.Detail, &last.Refs, &last.DetailLines, &last.RefLines
			case lastEdge >= 0 && modern && level == lastEdgeLevel+1:
				e := &m.Edges[lastEdge]
				details, refs, detailLines, refLines = &e.Detail, &e.Refs, &e.DetailLines, &e.RefLines
			default:
				fail(ln, "metadata must follow a node (or an edge/flow in format 2)")
				continue
			}
			if t[0] == '|' {
				value := strings.TrimPrefix(strings.TrimPrefix(t, "|"), " ")
				if key, refs, ok := strings.Cut(value, ":"); fileVersion.Format == "3" && ok && key == "terms" {
					if last == nil || details != &last.Detail {
						fail(ln, "terms: is only allowed on nodes")
						continue
					}
					for _, ref := range strings.Split(refs, ",") {
						ref = strings.TrimSpace(ref)
						if !vocabFullID.MatchString(ref) {
							fail(ln, "terms: invalid full term ID %q; use comma-separated IDs or repeat terms: lines", ref)
							continue
						}
						seen := false
						for _, prior := range last.Terms {
							seen = seen || prior.ID == ref
						}
						if !seen {
							last.Terms = append(last.Terms, TermReference{ID: ref, Line: ln})
						}
					}
				}
				// Retain all metadata locations, including repeated terms lines,
				// so accept can remove a declaration's complete source subtree.
				*details = append(*details, value)
				*detailLines = append(*detailLines, ln)
			} else if ref := strings.TrimSpace(t[1:]); ref != "" {
				*refs = append(*refs, ref)
				*refLines = append(*refLines, ln)
			}

		case flow >= 0 && level > 0:
			// Only steps may sit inside a flow.
			e := edgeRe.FindStringSubmatch(t)
			if e == nil {
				fail(ln, "inside a flow only steps like `a -> b : note` are allowed; an indented line after `flow` is a step, so nodes and edges go before the first flow, and a line in column 0 ends the flow")
				continue
			}
			m.Flows[flow].Steps = append(m.Flows[flow].Steps, Step{From: e[1], To: e[3], Async: e[2] == "~>", Note: e[4], Line: ln})

		case mountRe.MatchString(t):
			if last == nil {
				fail(ln, "`mount` must directly follow the node it attaches to")
				continue
			}
			if last.Mount != "" {
				fail(ln, "node %q already mounts %s; a node mounts one file", last.ID, last.Mount)
				continue
			}
			last.Mount, last.MountLine = mountRe.FindStringSubmatch(t)[1], ln

		case bindRe.MatchString(t):
			if last == nil {
				fail(ln, "`bind` must directly follow the node whose mount it belongs to")
				continue
			}
			b := bindRe.FindStringSubmatch(t)
			last.Binds = append(last.Binds, Bind{Stub: b[1], Target: b[2], Line: ln})

		case sysRe.MatchString(t):
			s := sysRe.FindStringSubmatch(t)
			if level != 0 || m.Title != "" || len(m.VocabDeclarations) > 0 {
				fail(ln, "`system` appears once, at the top level")
				continue
			}
			m.Title, m.Desc = s[1], s[2]
			if m.Title == "" {
				m.Title = "system"
			}

		case flowRe.MatchString(t):
			f := flowRe.FindStringSubmatch(t)
			if level != 0 {
				fail(ln, "`flow` must be at the top level")
				continue
			}
			title := f[2]
			if title == "" {
				title = f[1]
			}
			m.Flows = append(m.Flows, Flow{ID: f[1], Title: title, Desc: f[3], Line: ln})
			flow = len(m.Flows) - 1
			stack, last = nil, nil
			lastEdge = -1

		case nodeRe.MatchString(t):
			p := nodeRe.FindStringSubmatch(t)
			n := &Node{Mark: p[1], Kind: Kind(p[2]), ID: p[3], Title: p[4], Desc: p[5], Line: ln}
			if n.Mark == "-" && !modern {
				fail(ln, "node removal requires # sysmap-format: 2")
				continue
			}
			if n.Title == "" {
				n.Title = n.ID
			}
			if prev, dup := m.Nodes[n.ID]; dup {
				fail(ln, "duplicate id %q (first declared on line %d)", n.ID, prev.Line)
				continue
			}
			for len(stack) > 0 && stack[len(stack)-1].level >= level {
				stack = stack[:len(stack)-1]
			}
			if level > 0 {
				if len(stack) == 0 || stack[len(stack)-1].level != level-1 {
					fail(ln, "indent jumps a level or has no parent node; top-level lines start in column 0 and children are indented two spaces under their parent")
					continue
				}
				n.Parent = stack[len(stack)-1].n.ID
				m.Nodes[n.Parent].Children = append(m.Nodes[n.Parent].Children, n.ID)
			} else {
				m.Roots = append(m.Roots, n.ID)
			}
			m.Nodes[n.ID] = n
			m.Order = append(m.Order, n.ID)
			stack = append(stack, frame{n, level})
			last = n
			lastEdge = -1

		case edgeRe.MatchString(t):
			e := edgeRe.FindStringSubmatch(t)
			m.Edges = append(m.Edges, Edge{From: e[1], To: e[3], Async: e[2] == "~>", Label: e[4], Mark: edgeMark, Line: ln})
			last = nil
			lastEdge = len(m.Edges) - 1
			lastEdgeLevel = level

		default:
			if first := strings.Fields(t)[0]; first == "core" || first == "biz" || first == "ext" || first == "flow" || first == "system" || first == "+" || first == "~" {
				fail(ln, "malformed %s line: ids use letters, digits and _ - only (a dot is reserved for ids inside a mounted file), and a title cannot contain a double quote", first)
				continue
			}
			fail(ln, "cannot parse this line; expected `core|biz|ext <id> \"Title\" : desc`, `a -> b : label`, `flow <id>`, `| detail` or `@ path`")
		}
	}
	m.FileVersions = []FileVersion{fileVersion}
	return m, diags
}
