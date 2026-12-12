package smap

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Check validates references and applies the boundary rules: a shared (core) node
// must not depend on or contain business code, dependencies must not form cycles,
// a node that joins independently fed shared stores must declare scope:/join:,
// and declared gateway: and mirror: contracts must hold.
func (m *Model) Check() []Diag {
	diags := append(append(m.checkLocal(), m.checkFlows()...), m.checkCycles()...)
	diags = append(diags, m.checkStoreJoins()...)
	diags = append(diags, m.checkGateways()...)
	diags = append(diags, m.checkMirrors()...)
	diags = append(diags, m.checkAccess()...)
	diags = append(diags, m.checkVocabulary()...)
	return diags
}

// Vocabulary links refer to the final graph, after bind/removal. Evidence refs
// deliberately do not participate in annotationOwners or touched ownership.
func (m *Model) checkVocabulary() []Diag {
	terms := m.vocabularyTerms()
	var diags []Diag
	for _, v := range m.Vocabulary {
		for i, term := range v.Terms {
			for j, distinction := range term.Distinctions {
				if terms[distinction.Term] == nil {
					address := fmt.Sprintf("terms[%d].distinctions[%d].term", i, j)
					diags = append(diags, Diag{File: v.File, Line: v.Lines[address], Level: "error", Msg: fmt.Sprintf("vocabulary %s: unknown term %q in the selected map and its mounts; check the composed root map's vocab registrations or correct the term ID", address, distinction.Term)})
				}
			}
		}
	}
	for _, id := range m.Order {
		if m.removed(id) {
			continue
		}
		n := m.Nodes[id]
		for _, ref := range n.Terms {
			if terms[ref.ID] == nil {
				diags = append(diags, Diag{File: n.File, Line: ref.Line, Level: "error", Msg: fmt.Sprintf("terms: on node %q refers to unknown term %q in the selected map and its mounts; check the composed root map's vocab registrations or correct the term ID", id, ref.ID)})
			}
		}
	}
	return diags
}

func (m *Model) vocabularyTerms() map[string]*VocabularyTerm {
	terms := map[string]*VocabularyTerm{}
	for _, v := range m.Vocabulary {
		for _, term := range v.Terms {
			terms[v.Context.ID+"."+term.ID] = term
		}
	}
	return terms
}

// checkLocal validates everything that can be decided file by file. Load runs it for
// each file before composition, so diagnostics keep the ids written in that file.
func (m *Model) checkLocal() []Diag {
	var diags []Diag
	add := func(line int, level, format string, args ...any) {
		diags = append(diags, Diag{Line: line, Level: level, Msg: fmt.Sprintf(format, args...)})
	}

	for _, e := range m.Edges {
		m.checkEdge(e, add)
	}
	for _, n := range m.annotationOwners() {
		for i, detail := range n.Detail {
			if _, _, ok := detailKey(detail); ok {
				continue
			}
			key, _, colon := strings.Cut(detail, ":")
			key = strings.ToLower(strings.TrimRightFunc(key, unicode.IsSpace))
			if colon && reservedDetail(key) {
				line := n.Line
				if i < len(n.DetailLines) {
					line = n.DetailLines[i]
				}
				add(line, "warn", "detail %q looks like the reserved keyword %q; write it lowercase with no space before the colon", detail, key+":")
			}
		}
	}
	if m.format2() {
		// Map prose budgets apply to formats 2/3 only; format 1 keeps its old
		// diagnostics, and reserved keys (including format 3 terms:) are exempt.
		for _, n := range m.annotationOwners() {
			if n.Mark == "-" || m.removed(n.ID) {
				continue
			}
			freeText := 0
			for i, detail := range n.Detail {
				if m.isReservedDetail(detail) {
					continue
				}
				freeText++
				line := n.Line
				if i < len(n.DetailLines) {
					line = n.DetailLines[i]
				}
				if count := utf8.RuneCountInString(detail); count > detailLineMaxRunes {
					add(line, "warn", "detail line is %d runes (max %d); move specifics to code and keep stable architectural constraints only", count, detailLineMaxRunes)
				}
			}
			if freeText > detailLinesMaxPerNode {
				add(n.Line, "warn", "node %q carries %d free-text detail lines (max %d); keep only stable architectural constraints", n.ID, freeText, detailLinesMaxPerNode)
			}
		}
		for _, id := range m.Order {
			n := m.Nodes[id]
			for i, d := range n.Detail {
				line := n.Line
				if i < len(n.DetailLines) {
					line = n.DetailLines[i]
				}
				key, value, ok := detailKey(d)
				if ok && ((key == detailStore && value == "") || key == detailAccess) {
					add(line, "error", "store: requires a non-empty description on a node; access: belongs to an edge")
				}
			}
		}
		for _, e := range m.Edges {
			count := 0
			for i, d := range e.Detail {
				line := e.Line
				if i < len(e.DetailLines) {
					line = e.DetailLines[i]
				}
				key, value, ok := detailKey(d)
				if !ok {
					continue
				}
				if key == detailAccess {
					count++
					if (value != "read" && value != "write" && value != "readwrite") || count > 1 {
						add(line, "error", "access: must appear once and be read, write or readwrite")
					}
				} else if key != detailOpen && key != detailUnverified {
					add(line, "error", "%s: belongs to a node", key)
				}
			}
		}
		for _, f := range m.Flows {
			for i, d := range f.Detail {
				if key, _, ok := detailKey(d); ok && key != detailOpen && key != detailUnverified {
					line := f.Line
					if i < len(f.DetailLines) {
						line = f.DetailLines[i]
					}
					add(line, "error", "%s: does not belong to a flow", key)
				}
			}
		}
	}

	diags = append(diags, m.checkPlan()...)
	diags = append(diags, m.checkContainment()...)
	return diags
}

// checkPlan runs before and after composition: local checks retain bound-away
// declarations, while composed checks resolve dotted edge targets.
func (m *Model) checkPlan() []Diag {
	var diags []Diag
	for _, id := range m.Order {
		n := m.Nodes[id]
		if n.Mark != "+" && n.Mark != "~" {
			continue
		}
		for p := m.Nodes[n.Parent]; p != nil && p.File == n.File; p = m.Nodes[p.Parent] {
			if p.Mark == "-" {
				diags = append(diags, Diag{File: n.File, Line: n.Line, Level: "error", Msg: fmt.Sprintf("planned node %q cannot be added or changed inside removed node %q", id, p.ID)})
				break
			}
		}
	}
	for _, e := range m.Edges {
		if e.Mark != "+" || m.removed(e.Scope) {
			continue
		}
		for _, id := range []string{e.From, e.To} {
			for n := m.Nodes[id]; n != nil; n = m.Nodes[n.Parent] {
				if n.Mark == "-" {
					diags = append(diags, Diag{File: e.File, Line: e.Line, Level: "error", Msg: fmt.Sprintf("planned edge cannot involve removed node %q", n.ID)})
					break
				}
			}
		}
	}
	return diags
}

// Access targets are checked after composition, since a bind may change a stub's role.
func (m *Model) checkAccess() []Diag {
	var diags []Diag
	if !m.format2() {
		return nil
	}
	for _, e := range m.Edges {
		if edgeAccess(e) != "" && !m.isStore(e.To) {
			diags = append(diags, Diag{File: e.File, Line: e.Line, Level: "error", Msg: fmt.Sprintf("access: target %q is not a declared store", e.To)})
		}
	}
	return diags
}

// checkFlows validates flow declarations and steps on the composed model (after mounts and binds).
func (m *Model) checkFlows() []Diag {
	var diags []Diag
	flows := map[string]int{}
	for _, f := range m.Flows {
		add := func(line int, level, format string, args ...any) {
			diags = append(diags, Diag{File: f.File, Line: line, Level: level, Msg: fmt.Sprintf(format, args...)})
		}
		if first, dup := flows[f.ID]; dup {
			add(f.Line, "error", "duplicate flow id %q (first on line %d)", f.ID, first)
		}
		flows[f.ID] = f.Line
		if len(f.Steps) == 0 {
			add(f.Line, "warn", "flow %q has no steps", f.ID)
		}
		for _, s := range f.Steps {
			bad := false
			for _, id := range []string{s.From, s.To} {
				if m.Nodes[id] == nil {
					add(s.Line, "error", "flow %q step refers to unknown node %q", f.ID, id)
					bad = true
				}
			}
			if !bad && !m.hasDependency(s.From, s.To) {
				add(s.Line, "warn", "flow %q step %s -> %s has no matching edge; add the edge so the map shows it", f.ID, s.From, s.To)
			}
		}
	}
	return diags
}

// checkContainment warns when business code sits directly inside a shared node. A mounted
// file's top-level nodes are judged by their parent inside that file, not by the kind the
// mounting file gave the mount node, so a mount boundary is exempt.
func (m *Model) checkContainment() []Diag {
	var diags []Diag
	for _, id := range m.Order {
		n := m.Nodes[id]
		if n.Kind != Biz || n.Parent == "" {
			continue
		}
		parent := m.Nodes[n.Parent]
		if parent == nil || parent.Kind != Core || parent.File != n.File {
			continue
		}
		diags = append(diags, Diag{File: n.File, Line: n.Line, Level: "warn",
			Msg: fmt.Sprintf("business node %q sits inside shared node %q; shared nodes should not contain business code", n.ID, parent.ID)})
	}
	return diags
}

// checkCycles warns once per strongly connected group of nodes on the composed edges.
// Self-loops and container/descendant edges are already reported, so they are left out.
// A group is confirmed, and not warned about, when one of its nodes has a non-empty
// `| cycle: <reason>` detail line.
func (m *Model) checkCycles() []Diag {
	adj := make(map[string][]string, len(m.Nodes))
	for _, e := range m.Edges {
		if m.cycleEdge(e) {
			adj[e.From] = append(adj[e.From], e.To)
		}
	}

	index := 0
	seen := map[string]int{}
	low := map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	var groups [][]string
	var visit func(string)
	visit = func(id string) {
		seen[id], low[id] = index, index
		index++
		stack = append(stack, id)
		onStack[id] = true
		for _, to := range adj[id] {
			if _, ok := seen[to]; !ok {
				visit(to)
				if low[to] < low[id] {
					low[id] = low[to]
				}
			} else if onStack[to] && seen[to] < low[id] {
				low[id] = seen[to]
			}
		}
		if low[id] != seen[id] {
			return
		}
		var group []string
		for {
			last := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[last] = false
			group = append(group, last)
			if last == id {
				break
			}
		}
		groups = append(groups, group)
	}
	for _, id := range m.Order {
		if _, ok := seen[id]; !ok {
			visit(id)
		}
	}

	var diags []Diag
	for _, group := range groups {
		if len(group) < 2 || m.cycleConfirmed(group) {
			continue
		}
		sort.Strings(group)
		e := m.cycleGroupEdge(group)
		diags = append(diags, Diag{File: e.File, Line: e.Line, Level: "warn",
			Msg: fmt.Sprintf("dependency cycle between %s; confirm it with a \"| cycle: <reason>\" detail line on one of them or break it", joinIDs(group))})
	}
	sort.SliceStable(diags, func(i, j int) bool {
		if diags[i].File != diags[j].File {
			return diags[i].File < diags[j].File
		}
		return diags[i].Line < diags[j].Line
	})
	return diags
}

// cycleEdge reports whether e can take part in a cycle: both ends exist, it is not a
// self-loop, and it does not join a container with its own descendant.
func (m *Model) cycleEdge(e Edge) bool {
	if e.From == e.To || m.Nodes[e.From] == nil || m.Nodes[e.To] == nil {
		return false
	}
	return !m.InSubtree(e.To, e.From) && !m.InSubtree(e.From, e.To)
}

// cycleGroupEdge picks the first declared edge inside the group, for file:line.
func (m *Model) cycleGroupEdge(group []string) Edge {
	in := make(map[string]bool, len(group))
	for _, id := range group {
		in[id] = true
	}
	for _, e := range m.Edges {
		if in[e.From] && in[e.To] && m.cycleEdge(e) {
			return e
		}
	}
	return Edge{}
}

// cycleConfirmed reports a deliberate cycle: a detail line starting with `cycle:` and
// followed by non-empty text, on any node in the group.
func (m *Model) cycleConfirmed(group []string) bool {
	for _, id := range group {
		for _, detail := range m.Nodes[id].Detail {
			if key, value, ok := detailKey(detail); ok && key == detailCycle && value != "" {
				return true
			}
		}
	}
	return false
}

// checkStoreJoins warns when a consumer node synchronously reads two or more independently
// fed shared (core) stores without each store declaring `| scope: ...` and the consumer
// declaring `| join: ...`.
func (m *Model) checkStoreJoins() []Diag {
	var diags []Diag
	for _, id := range m.Order {
		sj := m.NodeStoreJoin(id)
		if sj == nil {
			continue
		}
		var summaries, need []string
		for _, b := range sj.Stores {
			summaries = append(summaries, fmt.Sprintf("%s (%s)", b.Store, strings.Join(b.Chain, " -> ")))
			if b.Scope == "" {
				need = append(need, fmt.Sprintf(`"| scope: <coverage, schedule, basis>" on %q`, b.Store))
			}
		}
		if sj.Join == "" {
			need = append(need, fmt.Sprintf(`"| join: <key and mismatch rule>" on %q`, id))
		}
		if len(need) == 0 {
			continue
		}
		n := m.Nodes[id]
		diags = append(diags, Diag{
			File:  n.File,
			Line:  n.Line,
			Level: "warn",
			Msg:   fmt.Sprintf("node %q joins multiple fed stores [%s]; declare %s", id, strings.Join(summaries, "; "), strings.Join(need, " and ")),
		})
	}
	return diags
}

// checkGateways validates `| gateway: <node[, node...]>` declarations on the composed model.
// Every edge into a node with a gateway declaration must originate from inside one of the
// declared gateway subtrees (or an ancestor container summarizing that gateway).
func (m *Model) checkGateways() []Diag {
	var diags []Diag
	for _, id := range m.Order {
		n := m.Nodes[id]
		var gateways []string
		for i, detail := range n.Detail {
			key, value, ok := detailKey(detail)
			if !ok || key != detailGateway {
				continue
			}
			line := n.Line
			if i < len(n.DetailLines) {
				line = n.DetailLines[i]
			}
			tokens := strings.FieldsFunc(value, func(r rune) bool {
				return r == ',' || unicode.IsSpace(r)
			})
			if len(tokens) == 0 {
				diags = append(diags, Diag{
					File:  n.File,
					Line:  line,
					Level: "warn",
					Msg:   fmt.Sprintf("empty gateway: declaration on %q; list at least one gateway node id", id),
				})
				continue
			}
			for _, tok := range tokens {
				gw := m.resolveDetailNode(n, tok)
				if gw == "" {
					diags = append(diags, Diag{
						File:  n.File,
						Line:  line,
						Level: "error",
						Msg:   fmt.Sprintf("gateway: on %q refers to unknown node %q", id, tok),
					})
					continue
				}
				gateways = append(gateways, gw)
			}
		}
		if len(gateways) == 0 {
			continue
		}
		for _, e := range m.Edges {
			if !m.InSubtree(e.To, id) || m.InSubtree(e.From, id) {
				continue
			}
			allowed := false
			for _, gw := range gateways {
				if m.InSubtree(e.From, gw) || m.InSubtree(gw, e.From) {
					allowed = true
					break
				}
			}
			if !allowed {
				arrow := "->"
				if e.Async {
					arrow = "~>"
				}
				diags = append(diags, Diag{
					File:  e.File,
					Line:  e.Line,
					Level: "warn",
					Msg:   fmt.Sprintf("edge \"%s %s %s\" bypasses gateway [%s] declared on %q", e.From, arrow, e.To, strings.Join(gateways, ", "), id),
				})
			}
		}
	}
	return diags
}

// checkMirrors validates `| mirror: <node-id> : <reason>` declarations on the composed model.
func (m *Model) checkMirrors() []Diag {
	var diags []Diag
	for _, id := range m.Order {
		n := m.Nodes[id]
		for i, detail := range n.Detail {
			key, rest, valid := detailKey(detail)
			if !valid || key != detailMirror {
				continue
			}
			line := n.Line
			if i < len(n.DetailLines) {
				line = n.DetailLines[i]
			}
			rawTarget, reason, ok := strings.Cut(rest, ":")
			rawTarget, reason = strings.TrimSpace(rawTarget), strings.TrimSpace(reason)
			if !ok || rawTarget == "" || reason == "" {
				diags = append(diags, Diag{
					File:  n.File,
					Line:  line,
					Level: "warn",
					Msg:   fmt.Sprintf("malformed mirror: line on %q; expected \"| mirror: <node-id> : <reason>\"", id),
				})
				continue
			}
			target := m.resolveDetailNode(n, rawTarget)
			if target == "" {
				diags = append(diags, Diag{
					File:  n.File,
					Line:  line,
					Level: "error",
					Msg:   fmt.Sprintf("mirror: on %q refers to unknown node %q", id, rawTarget),
				})
				continue
			}
			if target == id {
				diags = append(diags, Diag{
					File:  n.File,
					Line:  line,
					Level: "error",
					Msg:   fmt.Sprintf("node %q cannot mirror itself", id),
				})
			}
		}
	}
	return diags
}

func joinIDs(ids []string) string {
	if len(ids) == 2 {
		return ids[0] + " and " + ids[1]
	}
	return strings.Join(ids[:len(ids)-1], ", ") + " and " + ids[len(ids)-1]
}

// checkEdge applies the edge rules. Unknown ids are errors; the two boundary rules are warnings.
func (m *Model) checkEdge(e Edge, add func(line int, level, format string, args ...any)) {
	from, to := m.Nodes[e.From], m.Nodes[e.To]
	if from == nil || to == nil {
		for _, id := range []string{e.From, e.To} {
			if m.Nodes[id] == nil {
				hint := ""
				if strings.Contains(id, ".") {
					hint = " (ids inside a mounted file are not visible here; declare an `ext` stub in the mounted file and bind it)"
				}
				add(e.Line, "error", "edge refers to unknown node %q%s", id, hint)
			}
		}
		return
	}
	switch {
	case e.From == e.To:
		add(e.Line, "error", "edge from %q to itself", e.From)
	case m.InSubtree(e.To, e.From) || m.InSubtree(e.From, e.To):
		add(e.Line, "warn", "edge between %q and %q, which contain one another; draw it between siblings", e.From, e.To)
	case from.Kind == Core && to.Kind == Biz:
		add(e.Line, "warn", "shared node %q depends on business node %q; shared nodes should not know business nodes", e.From, e.To)
	}
}

// CheckRefs verifies every `@ path[:line]` reference. A path is resolved from the nearest
// ancestor of the declaring file that holds .git, or from the file's own directory when
// there is none. A planned new (+) node may name a file that does not exist yet; once the
// file exists (or on any other node), a given line number must not exceed its line count.
func (m *Model) CheckRefs() []Diag {
	diags, _ := m.CheckReferences()
	return diags
}

type ResolvedRef struct {
	File  string `json:"file"`
	Line  int    `json:"line"`
	Ref   string `json:"ref"`
	Path  string `json:"path"`
	Lines []int  `json:"lines"`
}

// CheckReferences returns successful anchors separately from warnings/errors.
func (m *Model) CheckReferences() ([]Diag, []ResolvedRef) {
	var diags []Diag
	resolved := []ResolvedRef{}
	for _, n := range m.annotationOwners() {
		diags = append(diags, m.checkNodeRefs(n, n.Mark == "+", "", &resolved, "")...)
	}
	for _, v := range m.Vocabulary {
		for i, term := range v.Terms {
			owner := &Node{ID: "term " + v.Context.ID + "." + term.ID, File: v.File, Line: term.Line, Refs: term.Refs}
			for j := range term.Refs {
				owner.RefLines = append(owner.RefLines, term.Lines[fmt.Sprintf("refs[%d]", j)])
			}
			diags = append(diags, m.checkNodeRefs(owner, false, fmt.Sprintf("vocabulary terms[%d] %s ", i, owner.ID), &resolved, v.MapFile)...)
		}
	}
	return diags, resolved
}

// annotationOwners adapts edge/flow annotations to the same validation contract
// as node annotations. These records are not inserted into the graph.
func (m *Model) annotationOwners() []*Node {
	owners := make([]*Node, 0, len(m.Nodes)+len(m.Edges)+len(m.Flows))
	for _, id := range m.Order {
		owners = append(owners, m.Nodes[id])
	}
	for _, e := range m.Edges {
		mark := e.Mark
		if m.removed(e.From) || m.removed(e.To) {
			mark = "-"
		}
		owners = append(owners, &Node{ID: "edge " + e.From + " -> " + e.To, Mark: mark, File: e.File, Line: e.Line, Detail: e.Detail, DetailLines: e.DetailLines, Refs: e.Refs, RefLines: e.RefLines})
	}
	for _, f := range m.Flows {
		owners = append(owners, &Node{ID: "flow " + f.ID, File: f.File, Line: f.Line, Detail: f.Detail, DetailLines: f.DetailLines, Refs: f.Refs, RefLines: f.RefLines})
	}
	return owners
}

// A source stays active when any surviving mount reaches it, including aliases.
func (m *Model) activeSources() map[string]bool {
	active := map[string]bool{}
	if len(m.Files) == 0 {
		return active
	}
	active[canonicalFile(m.Files[0])] = true
	for _, id := range m.Order {
		n := m.Nodes[id]
		if n.Mount != "" && !m.removed(id) {
			active[canonicalFile(filepath.Join(filepath.Dir(n.File), n.Mount))] = true
		}
	}
	return active
}

// CheckAccept verifies that a planned change is ready to be accepted into the map:
// Every effective marked owner must resolve open caveats. Removed owners retain
// reference safety checks, but no existence obligations.
func (m *Model) CheckAccept() []Diag {
	var diags []Diag
	owners := m.annotationOwners()
	if len(m.Files) > 0 {
		active := m.activeSources()
		for _, file := range m.Files {
			if !active[canonicalFile(file)] {
				continue
			}
			// Read source declarations, including stubs removed by bind.
			data, err := os.ReadFile(file)
			if err != nil {
				diags = append(diags, Diag{File: file, Level: "error", Msg: err.Error()})
				continue
			}
			raw, _ := Parse(string(data))
			for _, n := range raw.Nodes {
				n.File = file
			}
			for i := range raw.Edges {
				raw.Edges[i].File = file
			}
			for i := range raw.Flows {
				raw.Flows[i].File = file
			}
			diags = append(diags, raw.CheckAccept()...)
		}
		return diags
	}
	for _, n := range owners {
		if m.removed(n.ID) {
			copy := *n
			copy.Mark = "-"
			n = &copy
		}
		if n.Mark == "" {
			continue
		}
		for i, detail := range n.Detail {
			if key, value, ok := detailKey(detail); ok && key == detailOpen && value != "" {
				line := n.Line
				if i < len(n.DetailLines) {
					line = n.DetailLines[i]
				}
				diags = append(diags, Diag{
					File:  n.File,
					Line:  line,
					Level: "error",
					Msg:   fmt.Sprintf("planned node %q still has an open: caveat (%q); resolve it before accept", n.ID, detail),
				})
			}
		}
		diags = append(diags, m.checkNodeRefs(n, false, fmt.Sprintf("planned node %q ", n.ID), nil, "")...)
	}
	return diags
}

func (m *Model) checkNodeRefs(n *Node, allowMissing bool, prefix string, resolved *[]ResolvedRef, rootFile string) []Diag {
	var diags []Diag
	removed := n.Mark == "-" || m.removed(n.ID)
	add := func(file string, line int, format string, args ...any) {
		diags = append(diags, Diag{File: file, Line: line, Level: "error", Msg: fmt.Sprintf(format, args...)})
	}
	warn := func(file string, line int, format string, args ...any) {
		diags = append(diags, Diag{File: file, Line: line, Level: "warn", Msg: fmt.Sprintf(format, args...)})
	}
	rawRoot := repoRoot(n.File)
	if rootFile != "" {
		rawRoot = repoRoot(rootFile)
	}
	root, err := filepath.Abs(rawRoot)
	if err != nil {
		root = rawRoot
	}
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		rootReal = root
	}
	for i, ref := range n.Refs {
		// Diagrams are read and checked by Load with the same fallback, so --refs must not
		// apply the code-ref rule (repository root only) and reject a map-relative diagram.
		if rootFile == "" && isDiagramPath(ref) {
			if removed {
				if _, _, err := readDiagram(n.File, ref); errors.Is(err, errDiagramPath) {
					line := n.Line
					if i < len(n.RefLines) {
						line = n.RefLines[i]
					}
					add(n.File, line, "%sdiagram %q must be relative to the .smap file and inside %s", prefix, ref, rawRoot)
				}
			}
			continue
		}
		line := n.Line
		if i < len(n.RefLines) {
			line = n.RefLines[i]
		}
		pathPart, num, anchor := m.codeRef(ref)
		p := filepath.FromSlash(pathPart)
		full := filepath.Join(root, p)
		if filepath.IsAbs(p) || strings.Contains(ref, "://") || !insideDir(root, full) || !insideRepoSymlinks(rootReal, full) {
			add(n.File, line, "%sreference %q must be relative to the repository root and inside %s", prefix, ref, rawRoot)
			continue
		}
		if removed {
			continue
		} // removal retains safety, not existence obligations
		if m.format2() && num > 0 {
			warn(n.File, line, "%sreference %q uses @ path:line, which drifts when code is formatted; use @ path or @ path#Symbol", prefix, ref)
		}
		info, err := os.Stat(full)
		if err != nil {
			if os.IsNotExist(err) && allowMissing {
				continue
			}
			if os.IsNotExist(err) {
				add(n.File, line, "%sreference %q: %s does not exist", prefix, ref, pathPart)
			} else {
				add(n.File, line, "%sreference %q: cannot read %s: %v", prefix, ref, pathPart, err)
			}
			continue
		}
		if anchor == "" && num == 0 {
			continue
		}
		if !info.Mode().IsRegular() {
			if anchor != "" {
				add(n.File, line, "%sreference %q: an anchor requires a regular file", prefix, ref)
			}
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil {
			add(n.File, line, "%sreference %q: cannot read %s: %v", prefix, ref, pathPart, err)
			continue
		}
		if anchor != "" {
			found := []int{}
			if len(strings.Fields(anchor)) <= 1 {
				// A single identifier keeps the original per-line whole-word match.
				word := regexp.MustCompile(`(^|[^\pL\pN_])` + regexp.QuoteMeta(anchor) + `($|[^\pL\pN_])`)
				for i, text := range strings.Split(string(data), "\n") {
					if word.MatchString(text) {
						found = append(found, i+1)
					}
				}
			} else {
				// Multi-token anchors match across any whitespace run (formatter
				// spacing or line wrapping). Boundaries are checked around the match
				// rather than consumed, so two adjacent lines both resolve.
				for _, loc := range anchorPattern(anchor).FindAllIndex(data, -1) {
					if loc[0] > 0 {
						if prev, _ := utf8.DecodeLastRune(data[:loc[0]]); isWordRune(prev) {
							continue
						}
					}
					if loc[1] < len(data) {
						if next, _ := utf8.DecodeRune(data[loc[1]:]); isWordRune(next) {
							continue
						}
					}
					line := 1 + bytes.Count(data[:loc[0]], []byte("\n"))
					if len(found) == 0 || found[len(found)-1] != line {
						found = append(found, line)
					}
				}
			}
			if len(found) == 0 {
				add(n.File, line, "%sreference %q: whole-word anchor %q was not found", prefix, ref, anchor)
			} else if resolved != nil {
				*resolved = append(*resolved, ResolvedRef{File: n.File, Line: line, Ref: ref, Path: pathPart, Lines: found})
			}
			continue
		}
		lines := bytes.Count(data, []byte("\n"))
		if len(data) > 0 && data[len(data)-1] != '\n' {
			lines++
		}
		if num > lines {
			add(n.File, line, "%sreference %q: %s has only %d lines", prefix, ref, pathPart, lines)
		}
	}
	return diags
}

// CheckTouched verifies that every touched code file in paths is covered by a planned
// (+ or ~) node's `@` reference. It warns when a touched file belongs only to unmarked
// nodes (a forgotten `~` marker that would skew `sysmap impact`) or matches no `@`
// reference in the map at all. Map, diagram and Markdown files are ignored.
func (m *Model) CheckTouched(paths []string) []Diag {
	return m.checkTouched(paths, false)
}

// CheckCoverage checks only whether touched code files have a reference owner.
func (m *Model) CheckCoverage(paths []string) []Diag {
	return m.checkTouched(paths, true)
}

func (m *Model) checkTouched(paths []string, coverage bool) []Diag {
	rootFile := ""
	if len(m.Files) > 0 {
		rootFile = m.Files[0]
	}
	rootDir := repoRoot(rootFile)
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		absRoot = rootDir
	}
	absCwd, _ := filepath.Abs(".")

	var touchedList []string
	seenTouched := map[string]bool{}
	for _, raw := range paths {
		for _, tok := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || unicode.IsSpace(r)
		}) {
			norm := normalizeTouchedPath(tok, absRoot, absCwd)
			if norm == "" || isIgnoredTouchedExt(norm) || seenTouched[norm] {
				continue
			}
			seenTouched[norm] = true
			touchedList = append(touchedList, norm)
		}
	}
	if len(touchedList) == 0 {
		return nil
	}

	type refEntry struct {
		node    *Node
		refPath string
		line    int
	}
	var entries []refEntry
	for _, n := range m.annotationOwners() {
		nodeRoot := absRoot
		if n.File != "" {
			if r, err := filepath.Abs(repoRoot(n.File)); err == nil {
				nodeRoot = r
			}
		}
		for i, ref := range n.Refs {
			if isDiagramPath(ref) {
				continue
			}
			pathPart, _, _ := m.codeRef(ref)
			p := filepath.FromSlash(pathPart)
			if filepath.IsAbs(p) || strings.Contains(ref, "://") {
				continue
			}
			full := filepath.Join(nodeRoot, p)
			rel, err := filepath.Rel(absRoot, full)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			cleanRef := strings.TrimPrefix(path.Clean(filepath.ToSlash(rel)), "./")
			line := n.Line
			if i < len(n.RefLines) {
				line = n.RefLines[i]
			}
			entries = append(entries, refEntry{node: n, refPath: cleanRef, line: line})
		}
	}

	var diags []Diag
	for _, touched := range touchedList {
		maxLen := -1
		var matches []refEntry
		for _, e := range entries {
			if e.refPath == "." || e.refPath == touched || strings.HasPrefix(touched, e.refPath+"/") {
				specLen := len(e.refPath)
				if e.refPath == "." {
					specLen = 0
				}
				if specLen > maxLen {
					maxLen = specLen
					matches = []refEntry{e}
				} else if specLen == maxLen {
					matches = append(matches, e)
				}
			}
		}
		if len(matches) == 0 {
			diags = append(diags, Diag{
				File:  rootFile,
				Line:  1,
				Level: "warn",
				Msg:   fmt.Sprintf("touched file %q is not covered by any @ reference in the map; add it to the + or ~ node that owns it", touched),
			})
			continue
		}
		covered := false
		for _, match := range matches {
			if match.node.Mark != "" || m.removed(match.node.ID) {
				covered = true
				break
			}
		}
		if covered || coverage {
			continue
		}
		seenNode := map[string]bool{}
		for _, match := range matches {
			if seenNode[match.node.ID] {
				continue
			}
			seenNode[match.node.ID] = true
			diags = append(diags, Diag{
				File:  match.node.File,
				Line:  match.line,
				Level: "warn",
				Msg:   fmt.Sprintf("touched file %q belongs to unmarked node %q; mark it ~ before running impact", touched, match.node.ID),
			})
		}
	}
	return diags
}

// insideRepoSymlinks resolves the deepest existing prefix of full (and bounded symlink hops
// when that prefix is a dangling symlink) and reports whether it stays inside rootReal.
func insideRepoSymlinks(rootReal, full string) bool {
	return insideRepoSymlinksDepth(rootReal, full, 0)
}

func insideRepoSymlinksDepth(rootReal, full string, depth int) bool {
	if depth > 16 {
		return false
	}
	cur := filepath.Clean(full)
	var tail string
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			if tail != "" {
				real = filepath.Join(real, tail)
			}
			return insideDir(rootReal, real)
		}
		if info, err := os.Lstat(cur); err == nil && info.Mode()&os.ModeSymlink != 0 {
			if target, err := os.Readlink(cur); err == nil {
				if !filepath.IsAbs(target) {
					target = filepath.Join(filepath.Dir(cur), target)
				}
				if tail != "" {
					target = filepath.Join(target, tail)
				}
				return insideRepoSymlinksDepth(rootReal, target, depth+1)
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return insideDir(rootReal, full)
		}
		base := filepath.Base(cur)
		if tail == "" {
			tail = base
		} else {
			tail = filepath.Join(base, tail)
		}
		cur = parent
	}
}

func normalizeTouchedPath(raw, absRoot, absCwd string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	p := filepath.FromSlash(raw)
	if filepath.IsAbs(p) {
		rel, err := filepath.Rel(absRoot, filepath.Clean(p))
		if err != nil {
			return ""
		}
		raw = filepath.ToSlash(rel)
	} else if absRoot != "" && absCwd != "" && absCwd != absRoot && insideDir(absRoot, absCwd) {
		if _, errRoot := os.Stat(filepath.Join(absRoot, p)); errRoot != nil {
			if _, errCwd := os.Stat(filepath.Join(absCwd, p)); errCwd == nil {
				if rel, err := filepath.Rel(absRoot, filepath.Join(absCwd, p)); err == nil {
					raw = filepath.ToSlash(rel)
				}
			}
		}
	}
	clean := strings.TrimPrefix(path.Clean(filepath.ToSlash(raw)), "./")
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return ""
	}
	return clean
}

func isIgnoredTouchedExt(p string) bool {
	lower := strings.ToLower(p)
	for _, ext := range []string{".smap", ".mmd", ".mermaid", ".md"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// splitRef separates `path:line`; a colon not followed by a number stays part of the path.
func (m *Model) codeRef(ref string) (string, int, string) {
	if m.format2() {
		if path, anchor, ok := strings.Cut(ref, "#"); ok && anchor != "" {
			return path, 0, anchor
		}
	}
	path, line := splitRef(ref)
	return path, line, ""
}

const (
	detailLineMaxRunes    = 240
	detailLinesMaxPerNode = 5
)

// isWordRune mirrors the whole-word boundary used for #anchors.
func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_'
}

// isReservedDetail reports whether a `|` line is a reserved key for this model.
// Format 3 parses `terms:` into node terms but still appends the line to Detail;
// formats 1/2 treat `terms:` as free text, so this must stay model-aware.
func (m *Model) isReservedDetail(detail string) bool {
	if _, _, ok := detailKey(detail); ok {
		return true
	}
	if m.format3() {
		key, _, _ := strings.Cut(detail, ":")
		return strings.TrimSpace(strings.ToLower(key)) == "terms"
	}
	return false
}

// anchorPattern builds the body matcher for a #anchor. Multi-token anchors allow
// any run of whitespace (including newlines) between tokens so formatter wrapping
// cannot break a reference. Boundaries are checked around the match, not consumed,
// so consecutive lines both match.
func anchorPattern(anchor string) *regexp.Regexp {
	tokens := strings.Fields(anchor)
	if len(tokens) == 0 {
		return regexp.MustCompile(regexp.QuoteMeta(anchor))
	}
	parts := make([]string, 0, len(tokens))
	for _, token := range tokens {
		parts = append(parts, regexp.QuoteMeta(token))
	}
	return regexp.MustCompile(strings.Join(parts, `\s+`))
}

func splitRef(ref string) (string, int) {
	i := strings.LastIndex(ref, ":")
	if i <= 0 {
		return ref, 0
	}
	n, err := strconv.Atoi(ref[i+1:])
	if err != nil || n < 1 {
		return ref, 0
	}
	return ref[:i], n
}

// repoRoot is the nearest ancestor of file's directory that contains .git, else that
// directory itself. The walk uses an absolute path, so the result does not depend on cwd.
func repoRoot(file string) string {
	own := filepath.Dir(file)
	dir, err := filepath.Abs(own)
	if err != nil {
		return own
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return own
		}
		dir = parent
	}
}

// hasDependency reports an edge from anywhere in from's subtree to anywhere in to's subtree.
func (m *Model) hasDependency(from, to string) bool {
	for _, id := range m.Subtree(from) {
		for _, pos := range m.idx().out[id] {
			if m.InSubtree(m.Edges[pos].To, to) {
				return true
			}
		}
	}
	return false
}
