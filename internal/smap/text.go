package smap

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func (m *Model) mark(n *Node) string {
	if n.Mark == "" {
		return ""
	}
	return n.Mark + " "
}

// OutlineOptions controls the optional sections of Outline. The zero value keeps
// the tree + flows output historical callers expect. Convergence is on by
// default in the CLI (--no-convergence turns it off); tests opt in explicitly.
type OutlineOptions struct {
	// Convergence prints the convergence section: visible nodes fed by two or
	// more distinct sources on the same FanIn count as the tree line, with
	// their in-edges and (when present) out-edges.
	Convergence bool
}

// Outline prints the tree under root ("" for the whole system) down to depth levels.
// This is the first thing an agent reads: kind, id, title, one line of purpose, how
// many nodes depend on it, and how many children are hidden below the depth limit.
// With Convergence on, it also prints the convergence section between the tree
// and the flow list, and marks visible nodes with no edges in their subtree
// with (nodes) in the tree.
func (m *Model) Outline(root string, depth int) (string, error) {
	return m.OutlineWithOptions(root, depth, OutlineOptions{})
}

// OutlineWithOptions prints Outline plus the optional sections named in opts.
func (m *Model) OutlineWithOptions(root string, depth int, opts OutlineOptions) (string, error) {
	var b strings.Builder
	counts := map[Kind]int{}
	planned := 0
	for _, n := range m.Nodes {
		counts[n.Kind]++
		if n.Mark != "" {
			planned++
		}
	}
	if root != "" {
		root = m.resolve(root)
		if m.Nodes[root] == nil {
			return "", m.unknownID(root, false)
		}
	}
	if root == "" {
		title := m.Title
		if title == "" {
			title = "system"
		}
		fmt.Fprintf(&b, "%s", title)
		if m.Desc != "" {
			fmt.Fprintf(&b, " — %s", m.Desc)
		}
		fmt.Fprintf(&b, "\ncore %d · biz %d · ext %d · edges %d · flows %d", counts[Core], counts[Biz], counts[Ext], len(m.Edges), len(m.Flows))
		if planned > 0 {
			fmt.Fprintf(&b, " · planned %d (run `sysmap impact`)", planned)
		}
		b.WriteString("\n")
	}
	var visible []string
	var walk func(id string, level int)
	walk = func(id string, level int) {
		n := m.Nodes[id]
		visible = append(visible, id)
		fmt.Fprintf(&b, "%s%s[%s] %s %q", strings.Repeat("  ", level), m.mark(n), n.Kind, n.ID, n.Title)
		if in := len(m.FanIn(id)); in > 0 {
			fmt.Fprintf(&b, " ←%d", in)
		}
		if c := len(caveatLines(n)); c > 0 {
			fmt.Fprintf(&b, " ?%d", c)
		}
		if opts.Convergence && !m.hasEdgesInSubtree(id) {
			fmt.Fprintf(&b, " (nodes)")
		}
		if n.Desc != "" {
			fmt.Fprintf(&b, " — %s", clip(n.Desc, 70))
		}
		// A mount is a whole subsystem: always show its size and where it comes from.
		if n.Mount != "" {
			fmt.Fprintf(&b, " (+%d below, %d planned) [mount %s]", len(m.Subtree(id))-1, m.plannedBelow(id), n.Mount)
		} else if level+1 >= depth && len(n.Children) > 0 {
			fmt.Fprintf(&b, " (+%d below)", len(m.Subtree(id))-1)
		}
		b.WriteString("\n")
		if level+1 < depth {
			for _, c := range n.Children {
				walk(c, level+1)
			}
		}
	}
	if root != "" {
		walk(root, 0)
		if opts.Convergence {
			m.writeConvergence(&b, visible)
		}
		m.writeFlowList(&b, root)
		return b.String(), nil
	}
	for _, r := range m.Roots {
		walk(r, 0)
	}
	if opts.Convergence {
		m.writeConvergence(&b, visible)
	}
	m.writeFlowList(&b, "")
	return b.String(), nil
}

// hasEdgesInSubtree reports whether any edge or flow step in id's subtree
// names a neighbour (a node or a step endpoint inside the subtree).
func (m *Model) hasEdgesInSubtree(id string) bool {
	for _, e := range m.Edges {
		if m.InSubtree(e.From, id) || m.InSubtree(e.To, id) {
			return true
		}
	}
	for _, f := range m.Flows {
		for _, s := range f.Steps {
			if m.InSubtree(s.From, id) || m.InSubtree(s.To, id) {
				return true
			}
		}
	}
	return false
}

// writeConvergence prints the convergence section: visible nodes whose tree
// line shows ←N with N >= 2, with their in-edges and (when present) out-edges.
// The header count is FanIn(id), the same number printed on the tree line.
// Row count need not equal N: FanIn counts a container and its child feeding
// one hub once, and an edge carried by a nested hub is listed there only.
// Lines reuse the show edge format
// ("<- source [kind] (file:line) (via inner) : label"); the section
// omits source kind, file:line and |/@ detail to stay compact. Out-edges
// of a hub whose targets are all hidden still print, so a hub that only
// receives edges stays visibly without out-edges — a fact, not a warning.
// An edge that reaches a container through a descendant node still prints
// under that container as "(via inner)"; when the descendant itself is also
// in this outline as a hub, the outer hub skips that edge and the inner hub
// carries it plainly, so each edge appears exactly once.
func (m *Model) writeConvergence(b *strings.Builder, visible []string) {
	// visible is the tree's own walk order; keep it for hub order. Hidden
	// children are not hubs: their edges already appear under the visible
	// hub via "(via inner)". Nested hubs dedup by innermost: an edge that
	// reaches an inner hub is carried there; the outer hub skips it.
	// FanIn scans every edge, so compute the hub set once instead of asking
	// it again for each candidate on each edge.
	type hub struct {
		id    string
		fanIn int
		depth int
	}
	var hubs []hub
	for _, id := range visible {
		if fanIn := len(m.FanIn(id)); fanIn >= 2 {
			hubs = append(hubs, hub{id: id, fanIn: fanIn, depth: len(m.Ancestors(id))})
		}
	}
	// Each edge belongs to the deepest hub that reaches it: hubs on one
	// ancestor chain have different depths, and a hub off the chain cannot
	// satisfy the same subtree test. Compute both directions once so the
	// section costs edges x hubs instead of edges x hubs squared.
	inOwner := make([]string, len(m.Edges))
	outOwner := make([]string, len(m.Edges))
	owner := func(e Edge, out bool) string {
		best, bestDepth := "", -1
		for _, h := range hubs {
			if out {
				if !(m.InSubtree(e.From, h.id) && !m.InSubtree(e.To, h.id)) {
					continue
				}
			} else {
				if !(m.InSubtree(e.To, h.id) && !m.InSubtree(e.From, h.id)) {
					continue
				}
			}
			if h.depth > bestDepth {
				best, bestDepth = h.id, h.depth
			}
		}
		return best
	}
	for i, e := range m.Edges {
		inOwner[i], outOwner[i] = owner(e, false), owner(e, true)
	}
	any := false
	for _, h := range hubs {
		id := h.id
		n := m.Nodes[id]
		var inner []string
		seen := map[string]bool{}
		add := func(line string) {
			if !seen[line] {
				seen[line] = true
				inner = append(inner, line)
			}
		}
		for i, e := range m.Edges {
			if inOwner[i] == id {
				add(m.convergenceEdgeLine(e, true, id))
			}
		}
		for i, e := range m.Edges {
			if outOwner[i] == id {
				add(m.convergenceEdgeLine(e, false, id))
			}
		}
		if !any {
			b.WriteString("convergence:\n")
			any = true
		}
		fmt.Fprintf(b, "[%s] %s ←%d\n", n.Kind, n.ID, h.fanIn)
		for _, line := range inner {
			b.WriteString(line + "\n")
		}
	}
}

// convergenceEdgeLine formats one edge for the convergence section. reverse
// selects the in-edge form ("<- source" / "<~ source" relative to the hub);
// otherwise the out-edge form ("-> target" / "~> target"). Only the source,
// arrow, (via inner) and label are printed; file:line, detail and refs stay
// in show. Edges that show no distinction in format 2 (access:) carry no
// extra marking here, matching show.
func (m *Model) convergenceEdgeLine(e Edge, reverse bool, hub string) string {
	var other string
	if reverse {
		other = e.From
	} else {
		other = e.To
	}
	var arrow string
	switch [2]bool{reverse, e.Async} {
	case [2]bool{false, false}:
		arrow = "->"
	case [2]bool{false, true}:
		arrow = "~>"
	case [2]bool{true, false}:
		arrow = "<-"
	case [2]bool{true, true}:
		arrow = "<~"
	}
	line := fmt.Sprintf("  %s %s", arrow, other)
	if inner := m.insideEnd(e, hub); inner != "" {
		line += " (via " + inner + ")"
	}
	if e.Label != "" {
		line += " : " + e.Label
	}
	return line
}

// plannedBelow counts the marked descendants of id.
func (m *Model) plannedBelow(id string) int {
	n := 0
	for _, c := range m.Subtree(id)[1:] {
		if m.Nodes[c].Mark != "" {
			n++
		}
	}
	return n
}

// writeFlowList prints the flows declared in scope's file ("" for the root file). The root
// view also shows how many flows each mount brings in, since it does not list their ids.
func (m *Model) writeFlowList(b *strings.Builder, scope string) {
	var lines []string
	for _, f := range m.Flows {
		if f.Scope == scope {
			lines = append(lines, fmt.Sprintf("  %s %q (%d steps)", f.ID, f.Title, len(f.Steps)))
		}
	}
	if scope == "" {
		rootFile := ""
		if len(m.Files) > 0 {
			rootFile = m.Files[0]
		}
		for _, id := range m.Order {
			n := m.Nodes[id]
			if n.Mount == "" || (rootFile != "" && n.File != rootFile) {
				continue
			}
			count := 0
			for _, f := range m.Flows {
				if m.InSubtree(f.Scope, id) {
					count++
				}
			}
			lines = append(lines, fmt.Sprintf("  %s: %d flows", id, count))
		}
	}
	if len(lines) > 0 {
		b.WriteString("flows:\n")
		for _, line := range lines {
			b.WriteString(line + "\n")
		}
	}
}

// where formats a declaration location as file:line, or just the line when there is no file.
func where(file string, line int) string {
	if file == "" {
		return fmt.Sprintf("%d", line)
	}
	return fmt.Sprintf("%s:%d", file, line)
}

func (m *Model) unknownID(id string, flows bool) error {
	kind, closest, best := "node", "", 4
	if flows {
		kind = "id"
	}
	ids := append([]string(nil), m.Order...)
	if flows {
		for _, f := range m.Flows {
			ids = append(ids, f.ID)
		}
	}
	for _, candidate := range ids {
		if d := editDistance(id, candidate); d < best {
			closest, best = candidate, d
		}
	}
	msg := fmt.Sprintf("unknown %s %q", kind, id)
	if flows {
		msg += ": neither a node nor a flow"
	}
	if closest != "" {
		msg += fmt.Sprintf("; did you mean %q?", closest)
	}
	return fmt.Errorf("%s", msg)
}

func editDistance(a, b string) int {
	x, y := []rune(a), []rune(b)
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i, r := range x {
		prev := row[0]
		row[0] = i + 1
		for j, s := range y {
			cost := 0
			if r != s {
				cost = 1
			}
			old := row[j+1]
			row[j+1] = min(row[j+1]+1, row[j]+1, prev+cost)
			prev = old
		}
	}
	return row[len(y)]
}

// Show prints everything about one node: the zoomed-in view. An id that a bind removed
// still resolves, and a flow id prints that flow's steps. A node wins when both share an id.
func (m *Model) Show(id string) (string, error) {
	return m.ShowWithTasks(id, nil)
}

// ShowWithTasks is Show plus any tasks attached to the node from --tasks.
func (m *Model) ShowWithTasks(id string, ownTasks map[string][]Task) (string, error) {
	id = m.resolve(id)
	n := m.Nodes[id]
	f := m.flowByID(id)
	if n == nil && f == nil {
		return "", m.unknownID(id, true)
	}
	if n == nil {
		return m.showFlow(f), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s[%s] %s %q", m.mark(n), n.Kind, n.ID, n.Title)
	if n.File != "" {
		fmt.Fprintf(&b, " (%s)", where(n.File, n.Line))
	}
	b.WriteString("\n")
	if path := m.Ancestors(id); len(path) > 0 {
		for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
			path[i], path[j] = path[j], path[i]
		}
		fmt.Fprintf(&b, "inside: %s\n", strings.Join(path, " > "))
	}
	if n.Desc != "" {
		fmt.Fprintf(&b, "%s\n", n.Desc)
	}
	if terms := m.nodeTermNames(n); len(terms) > 0 {
		fmt.Fprintf(&b, "terms: %s\n", strings.Join(terms, ", "))
	}
	for _, d := range n.Detail {
		fmt.Fprintf(&b, "  | %s\n", d)
	}
	for _, r := range n.Refs {
		fmt.Fprintf(&b, "  @ %s\n", r)
	}
	if ts := ownTasks[id]; len(ts) > 0 {
		b.WriteString("tasks:\n")
		for _, t := range ts {
			fmt.Fprintf(&b, "  - %s %s\n", t.State.Box(), t.Text)
		}
	}
	if len(n.Binds) > 0 {
		b.WriteString("binds:\n")
		for _, bind := range n.Binds {
			fmt.Fprintf(&b, "  %s = %s\n", bind.Stub, bind.Target)
		}
	}
	if len(n.Children) > 0 {
		b.WriteString("children:\n")
		for _, c := range n.Children {
			cn := m.Nodes[c]
			fmt.Fprintf(&b, "  %s[%s] %s %q\n", m.mark(cn), cn.Kind, cn.ID, cn.Title)
		}
	}
	m.writeEdges(&b, "depends on", false, id, func(e Edge) (string, bool) {
		return e.To, m.InSubtree(e.From, id) && !m.InSubtree(e.To, id)
	})
	m.writeEdges(&b, "used by", true, id, func(e Edge) (string, bool) {
		return e.From, m.InSubtree(e.To, id) && !m.InSubtree(e.From, id)
	})
	if sj := m.NodeStoreJoin(id); sj != nil {
		b.WriteString("joins stores:\n")
		for _, st := range sj.Stores {
			fmt.Fprintf(&b, "  %s : %s\n", st.Store, strings.Join(st.Chain, " -> "))
			if st.Scope != "" {
				fmt.Fprintf(&b, "    scope: %s\n", st.Scope)
			} else {
				b.WriteString("    scope: (missing | scope:)\n")
			}
		}
		if sj.Join != "" {
			fmt.Fprintf(&b, "  join: %s\n", sj.Join)
		} else {
			b.WriteString("  join: (missing | join:)\n")
		}
	} else if chain := m.WriteChain(id); len(chain) > 0 {
		fmt.Fprintf(&b, "write chain: %s\n", strings.Join(chain, " -> "))
	}
	if mirrors := m.MirroredBy(id); len(mirrors) > 0 {
		b.WriteString("mirrored by:\n")
		for _, mr := range mirrors {
			fmt.Fprintf(&b, "  %s : %s\n", mr.Node, mr.Reason)
		}
	}
	var inFlows []string
	for _, f := range m.Flows {
		for _, s := range f.Steps {
			if m.InSubtree(s.From, id) || m.InSubtree(s.To, id) {
				inFlows = append(inFlows, f.ID)
				break
			}
		}
	}
	if len(inFlows) > 0 {
		fmt.Fprintf(&b, "flows: %s\n", strings.Join(inFlows, ", "))
	}
	if f != nil {
		b.WriteString("note: a flow with the same id also exists\n")
	}
	return b.String(), nil
}

// flowByID returns the flow with this id, or nil.
func (m *Model) flowByID(id string) *Flow {
	for i := range m.Flows {
		if m.Flows[i].ID == id {
			return &m.Flows[i]
		}
	}
	return nil
}

// showFlow prints one flow and its steps in declaration order.
func (m *Model) showFlow(f *Flow) string {
	var b strings.Builder
	fmt.Fprintf(&b, "flow %s %q (%s)\n", f.ID, f.Title, where(f.File, f.Line))
	if f.Desc != "" {
		fmt.Fprintf(&b, "%s\n", f.Desc)
	}
	for _, d := range f.Detail {
		fmt.Fprintf(&b, "  | %s\n", d)
	}
	for _, ref := range f.Refs {
		fmt.Fprintf(&b, "  @ %s\n", ref)
	}
	b.WriteString("steps:\n")
	for _, s := range f.Steps {
		arrow := "->"
		if m.stepAsync(s) {
			arrow = "~>"
		}
		if len(m.stepEdges(s)) == 0 {
			arrow = "? (unresolved)"
		}
		fmt.Fprintf(&b, "  %s %s %s", s.From, arrow, s.To)
		if s.Note != "" {
			fmt.Fprintf(&b, " : %s", s.Note)
		}
		fmt.Fprintf(&b, " (%s)\n", where(f.File, s.Line))
	}
	return b.String()
}

// ShowPlanned prints the full ShowWithTasks block for every planned (+ or ~) node in order.
func (m *Model) ShowPlanned(ownTasks map[string][]Task) string {
	var blocks []string
	for _, id := range m.Order {
		if m.Nodes[id].Mark == "" {
			continue
		}
		if text, err := m.ShowWithTasks(id, ownTasks); err == nil {
			blocks = append(blocks, strings.TrimRight(text, "\n"))
		}
	}
	if len(blocks) == 0 {
		return "No planned (+ or ~) nodes.\n"
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

// Find lists every node whose id, title, description, detail line or @ reference contains query,
// ignoring case: the qualified id, kind, title and where it is declared, one per line.
// The first matching description, detail, @ reference or title follows, clipped around the match.
func (m *Model) findNodes(query string) string {
	q := strings.ToLower(query)
	var b strings.Builder
	for _, id := range m.Order {
		n := m.Nodes[id]
		match := strings.Contains(strings.ToLower(n.ID), q) ||
			strings.Contains(strings.ToLower(n.Title), q) ||
			strings.Contains(strings.ToLower(n.Desc), q)
		for _, d := range n.Detail {
			match = match || strings.Contains(strings.ToLower(d), q)
		}
		for _, r := range n.Refs {
			match = match || strings.Contains(strings.ToLower(r), q)
		}
		if !match {
			continue
		}
		fmt.Fprintf(&b, "%s [%s] %q %s\n", n.ID, n.Kind, n.Title, where(n.File, n.Line))
		snippet := ""
		switch {
		case strings.Contains(strings.ToLower(n.Desc), q):
			snippet = "  desc: " + clipAround(n.Desc, query, 100)
		default:
			for _, d := range n.Detail {
				if strings.Contains(strings.ToLower(d), q) {
					snippet = "  | " + clipAround(d, query, 100)
					break
				}
			}
			if snippet == "" {
				for _, r := range n.Refs {
					if strings.Contains(strings.ToLower(r), q) {
						snippet = "  @ " + clipAround(r, query, 100)
						break
					}
				}
			}
			if snippet == "" && strings.Contains(strings.ToLower(n.Title), q) {
				snippet = "  title: " + clipAround(n.Title, query, 100)
			}
		}
		if snippet != "" {
			b.WriteString(snippet + "\n")
		}
	}
	return b.String()
}

// caveatLines returns the detail lines that hedge a claim. Empty text after the prefix
// does not count; the prefixes are lowercase, like cycle:.
func caveatLines(n *Node) []string {
	var out []string
	for _, detail := range n.Detail {
		if key, value, ok := detailKey(detail); ok && (key == detailUnverified || key == detailOpen) && value != "" {
			out = append(out, detail)
		}
	}
	return out
}

// FindCaveats lists every node with unverified: or open: detail lines, then those lines.
func (m *Model) FindCaveats() string {
	var b strings.Builder
	for _, n := range m.annotationOwners() {
		caveats := caveatLines(n)
		if len(caveats) == 0 {
			continue
		}
		if n.Kind == "" {
			fmt.Fprintf(&b, "%s %s\n", n.ID, where(n.File, n.Line))
		} else {
			fmt.Fprintf(&b, "%s [%s] %q %s\n", n.ID, n.Kind, n.Title, where(n.File, n.Line))
		}
		for _, caveat := range caveats {
			fmt.Fprintf(&b, "  %s\n", caveat)
		}
	}
	for _, v := range m.Vocabulary {
		for _, term := range v.Terms {
			if len(term.Caveats) == 0 {
				continue
			}
			fmt.Fprintf(&b, "[term] %s.%s %s\n", v.Context.ID, term.ID, where(v.File, term.Line))
			for _, caveat := range term.Caveats {
				fmt.Fprintf(&b, "  %s\n", caveat)
			}
		}
	}
	return b.String()
}

// clipAround cuts s to at most limit runes, keeping the first match of query visible.
func clipAround(s, query string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	at := 0
	if i := strings.Index(strings.ToLower(s), strings.ToLower(query)); i >= 0 {
		at = utf8.RuneCountInString(s[:i])
	}
	start := at - limit/3
	if start < 0 {
		start = 0
	}
	if start+limit > len(r) {
		start = len(r) - limit
	}
	end := start + limit
	prefix := start > 0 && start < at
	suffix := end < len(r) && end > at
	if prefix {
		start++
	}
	if suffix {
		end--
	}
	if start > at {
		start = at
	}
	if end <= at {
		end = at + 1
	}
	out := string(r[start:end])
	if prefix {
		out = "…" + out
	}
	if suffix {
		out += "…"
	}
	return out
}

// insideEnd names the end of e that sits inside id when it is a descendant, not id itself.
func (m *Model) insideEnd(e Edge, id string) string {
	for _, end := range []string{e.From, e.To} {
		if end != id && m.InSubtree(end, id) {
			return end
		}
	}
	return ""
}

func (m *Model) writeEdges(b *strings.Builder, label string, reverse bool, id string, pick func(Edge) (string, bool)) {
	var lines []string
	for _, e := range m.Edges {
		other, ok := pick(e)
		if !ok {
			continue
		}
		arrow := map[[2]bool]string{{false, false}: "->", {false, true}: "~>", {true, false}: "<-", {true, true}: "<~"}[[2]bool{reverse, e.Async}]
		line := fmt.Sprintf("  %s %s [%s]", arrow, other, m.Nodes[other].Kind)
		if e.File != "" {
			line += " (" + where(e.File, e.Line) + ")"
		}
		if inner := m.insideEnd(e, id); inner != "" {
			line += " (via " + inner + ")"
		}
		if e.Label != "" {
			line += " : " + e.Label
		}
		for _, detail := range e.Detail {
			line += "\n    | " + detail
		}
		for _, ref := range e.Refs {
			line += "\n    @ " + ref
		}
		lines = append(lines, line)
	}
	if len(lines) > 0 {
		fmt.Fprintf(b, "%s:\n%s\n", label, strings.Join(lines, "\n"))
	}
}
