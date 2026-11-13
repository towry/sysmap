// Package smap parses the sysmap text language and answers questions about it.
package smap

import (
	"sort"
	"strings"
)

type Kind string

const (
	Core Kind = "core" // shared boundary used across business nodes
	Biz  Kind = "biz"  // business-specific node
	Ext  Kind = "ext"  // system outside the one being mapped
)

// Bind joins an `ext` stub inside a mounted file to a node the mounting file can see.
type Bind struct {
	Stub, Target string
	Line         int
}

// Diagram is a Mermaid file loaded from an `@` ref whose path ends in .mmd or .mermaid.
type Diagram struct {
	Path string // the ref as it was written
	Text string
}

// VocabDeclaration records an explicit sidecar registration, not a writable map file.
type VocabDeclaration struct {
	Path, File string
	Line       int
}

type TermReference struct {
	ID   string
	Line int
}

type VocabularyContext struct {
	ID          string            `json:"id"`
	Language    string            `json:"language"`
	Names       map[string]string `json:"names"`
	Description string            `json:"description"`
}

type TermDistinction struct {
	Term string `json:"term"`
	Note string `json:"note"`
}

type VocabularyTerm struct {
	ID           string              `json:"id"`
	Names        map[string]string   `json:"names"`
	Aliases      map[string][]string `json:"aliases,omitempty"`
	Definition   string              `json:"definition"`
	Exclusions   []string            `json:"exclusions,omitempty"`
	Distinctions []TermDistinction   `json:"distinctions,omitempty"`
	Examples     []string            `json:"examples,omitempty"`
	Refs         []string            `json:"refs,omitempty"`
	Caveats      []string            `json:"caveats,omitempty"`
	Nodes        []string            `json:"nodes,omitempty"` // derived, never accepted in source JSON
	Line         int                 `json:"-"`
	Lines        map[string]int      `json:"-"` // field/array addresses relative to the term
}

type Vocabulary struct {
	Schema  int               `json:"schema"`
	Context VocabularyContext `json:"context"`
	Terms   []*VocabularyTerm `json:"terms"`
	File    string            `json:"-"`
	MapFile string            `json:"-"` // declaring map, for no-.git ref-root fallback
	Lines   map[string]int    `json:"-"`
}

// VocabQuery selects content separately from capacity; Full never changes the selection.
type VocabQuery struct {
	Selector, Find, Context, Part, MapPath string
	Page                                   int
	JSON, Full                             bool
}

type VocabResult struct {
	Output, Error string
	Code          int
}

type Node struct {
	ID          string
	Kind        Kind
	Title       string
	Desc        string
	Mark        string // "" | "+" planned new | "~" planned change
	Detail      []string
	DetailLines []int // the line each detail was written on, parallel to Detail
	Refs        []string
	RefLines    []int // the line each ref was written on, parallel to Refs
	Diagrams    []Diagram
	Parent      string
	Children    []string
	Line        int
	File        string // the .smap file that declares the node; empty for a single-file map
	Mount       string // path of a .smap file whose top-level nodes become this node's children
	MountLine   int
	Binds       []Bind
	Terms       []TermReference
}

type Edge struct {
	From        string   `json:"from"`
	To          string   `json:"to"`
	Async       bool     `json:"async"`
	Label       string   `json:"label"`
	Mark        string   `json:"mark,omitempty"`
	Detail      []string `json:"detail,omitempty"`
	DetailLines []int    `json:"-"`
	Refs        []string `json:"refs,omitempty"`
	RefLines    []int    `json:"-"`
	Line        int      `json:"line,omitempty"`
	File        string   `json:"file,omitempty"`
	Scope       string   `json:"-"` // declaration-owning mount instance; bind does not change it
}

type Step struct {
	From, To, Note string
	Async          bool
	Line           int
}

type Flow struct {
	ID, Title, Desc string
	Detail          []string
	DetailLines     []int
	Refs            []string
	RefLines        []int
	Steps           []Step
	Line            int
	File            string
	Scope           string // the mount node whose file declares the flow; "" for the root file
}

type Model struct {
	Title, Desc       string
	Nodes             map[string]*Node
	Order             []string // declaration order
	Roots             []string
	Edges             []Edge
	Flows             []Flow
	Files             []string // every .smap file in the map, the root first
	FileVersions      []FileVersion
	Alias             map[string]string // an id that a bind removed -> the node it was bound to
	VocabDeclarations []VocabDeclaration
	Vocabulary        []*Vocabulary
	index             *index
}

type index struct {
	out, in      map[string][]int
	storeWriters map[string][]string
	writeChain   map[string][]string
}

func (m *Model) idx() *index {
	if m.index == nil {
		ix := &index{out: map[string][]int{}, in: map[string][]int{}, storeWriters: map[string][]string{}, writeChain: map[string][]string{}}
		for i, e := range m.Edges {
			ix.out[e.From] = append(ix.out[e.From], i)
			ix.in[e.To] = append(ix.in[e.To], i)
		}
		m.index = ix
	}
	return m.index
}

func (m *Model) format2() bool {
	return len(m.FileVersions) > 0 && (m.FileVersions[0].Format == "2" || m.FileVersions[0].Format == "3")
}

func (m *Model) format3() bool {
	return len(m.FileVersions) > 0 && m.FileVersions[0].Format == "3"
}

func (m *Model) isStore(id string) bool {
	n := m.Nodes[id]
	if m.format2() {
		return DetailValue(n, "store:") != ""
	}
	return n != nil && n.Kind == Core
}

func (m *Model) writes(e Edge) bool {
	if !m.isStore(e.To) {
		return false
	}
	if !m.format2() {
		return e.Async
	}
	return edgeAccess(e) == "write" || edgeAccess(e) == "readwrite"
}

func edgeAccess(e Edge) string {
	for _, line := range e.Detail {
		if key, value, ok := detailKey(line); ok && key == detailAccess {
			return value
		}
	}
	return ""
}

func (m *Model) reads(e Edge) bool {
	if m.format2() {
		return edgeAccess(e) == "read" || edgeAccess(e) == "readwrite"
	}
	return !e.Async
}

func (m *Model) stepEdges(s Step) []Edge {
	var exact, subtree []Edge
	for _, e := range m.Edges {
		if e.From == s.From && e.To == s.To {
			exact = append(exact, e)
		}
		if m.InSubtree(e.From, s.From) && m.InSubtree(e.To, s.To) {
			subtree = append(subtree, e)
		}
	}
	if len(exact) > 0 {
		subtree = exact
	}
	sync, async := false, false
	for _, e := range subtree {
		if e.Async {
			async = true
		} else {
			sync = true
		}
	}
	if sync && async {
		var selected []Edge
		for _, e := range subtree {
			if e.Async == s.Async {
				selected = append(selected, e)
			}
		}
		return selected
	}
	return subtree
}

// stepAsync resolves actual matching edges; a mixed transport uses the step arrow.
func (m *Model) stepAsync(s Step) bool {
	edges := m.stepEdges(s)
	return len(edges) > 0 && edges[0].Async
}

// Ancestors returns the parents of id, nearest first.
func (m *Model) Ancestors(id string) []string {
	var out []string
	for n := m.Nodes[id]; n != nil && n.Parent != ""; n = m.Nodes[n.Parent] {
		out = append(out, n.Parent)
	}
	return out
}

// InSubtree reports whether id is root or lives under root.
func (m *Model) InSubtree(id, root string) bool {
	if id == root {
		return true
	}
	for _, a := range m.Ancestors(id) {
		if a == root {
			return true
		}
	}
	return false
}

// Subtree lists id and all its descendants.
func (m *Model) Subtree(id string) []string {
	out := []string{id}
	for _, c := range m.Nodes[id].Children {
		out = append(out, m.Subtree(c)...)
	}
	return out
}

// RootOf returns the top-level ancestor of id within its own file (id itself when it is
// top-level there). A mounted file's top-level nodes are roots of their own areas.
func (m *Model) RootOf(id string) string {
	cur := id
	for {
		n := m.Nodes[cur]
		if n == nil || n.Parent == "" || m.Nodes[n.Parent].File != n.File {
			return cur
		}
		cur = n.Parent
	}
}

// Area is the container a node is drawn inside when areas are shown: its file-local
// top-level ancestor, or the mount node for a mounted file's top-level nodes. Top-level
// nodes of the root file have none.
func (m *Model) Area(id string) string {
	if m.Nodes[id] == nil {
		return ""
	}
	if r := m.RootOf(id); r != id {
		return r
	}
	return m.Nodes[id].Parent
}

// FanIn lists the distinct nodes outside id's subtree that have an edge into it. A source
// inside another source (a container and its child) counts once, as the container.
func (m *Model) FanIn(id string) []string {
	seen := map[string]bool{}
	for _, e := range m.Edges {
		if m.InSubtree(e.To, id) && !m.InSubtree(e.From, id) {
			seen[e.From] = true
		}
	}
	for src := range seen {
		for _, a := range m.Ancestors(src) {
			if seen[a] {
				delete(seen, src)
				break
			}
		}
	}
	return sortedKeys(seen)
}

// FanOut lists the distinct nodes outside id's subtree that id's subtree depends on.
func (m *Model) FanOut(id string) []string {
	seen := map[string]bool{}
	for _, e := range m.Edges {
		if m.InSubtree(e.From, id) && !m.InSubtree(e.To, id) {
			seen[e.To] = true
		}
	}
	return sortedKeys(seen)
}

// Dependents is the transitive set of nodes that break if id changes. An edge to a container
// counts as using each node inside it, so it reaches every changed descendant.
func (m *Model) Dependents(id string) []string {
	paths := m.DependentPaths(id)
	out := make([]string, 0, len(paths))
	for d := range paths {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// DependentPaths maps each transitive dependent of id to the shortest chain that reaches id:
// [checkout payment ledger] means checkout depends on payment, which depends on ledger.
// When an edge reaches a node through one of its ancestor containers (for example web -> orders
// reaching ~ checkout inside orders), that container sits in the chain between the caller and
// the child ([web orders checkout]). When an async write edge (writer ~> core_store) feeds a
// shared store that downstream readers depend on (reader -> core_store), the store sits in the
// chain as via ([reader core_store writer]). A new (+) node only takes edges into its own
// subtree and stops at callers already marked + or ~, which track their own dependents.
func (m *Model) DependentPaths(id string) map[string][]string {
	paths := map[string][]string{}
	for d, p := range m.dependentPaths(id) {
		if p.dataSink {
			continue
		}
		for _, h := range p.Hops {
			paths[d] = append(paths[d], h.ID)
		}
	}
	return paths
}

type PathHop struct {
	ID   string `json:"id"`
	Role string `json:"role"` // node | container | store
}

type DependencyPath struct {
	Hops  []PathHop `json:"hops"`
	Edges []Edge    `json:"edges"`
	Graph string    `json:"graph"` // before | after
	// Indirect readerless stores keep evidence but are not inspect targets.
	dataSink bool
}

func (m *Model) dependentPaths(id string) map[string]DependencyPath {
	dataStore := func(id string) bool {
		return m.isStore(id) && (m.format2() || len(m.StoreWriters(id)) > 0)
	}
	type arrival struct {
		id   string
		data bool
	}
	type hop struct {
		to    arrival
		via   string
		edges []Edge
	}
	isNew := m.Nodes[id] != nil && m.Nodes[id].Mark == "+"
	start := arrival{id: id}
	next := map[arrival]hop{}
	alternatives := map[arrival][]hop{}
	states := map[string][]arrival{}
	directWrites, consumers := map[string]bool{}, map[string]bool{}
	queue := []arrival{start}
	// A store can be reached as changed code and as changed data. Explore both
	// states before choosing a display path; data arrival never inspects co-writers.
	reach := func(to, from arrival, via string, edge Edge) {
		if m.InSubtree(to.id, id) || (isNew && m.Nodes[to.id].Mark != "") {
			return
		}
		h := hop{to: from, via: via, edges: []Edge{edge}}
		alternatives[to] = append(alternatives[to], h)
		prev, seen := next[to]
		if !seen || (prev.to == from && prev.via != "" && (via == "" || m.InSubtree(via, prev.via))) {
			next[to] = h
			if !seen {
				states[to.id] = append(states[to.id], to)
				queue = append(queue, to)
			}
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, e := range m.Edges {
			if m.InSubtree(e.From, cur.id) && (!cur.data || !dataStore(cur.id) || e.From == cur.id) && m.writes(e) && !(isNew && cur == start) && (m.format2() || !m.InSubtree(e.To, cur.id)) {
				consumers[cur.id] = true
				if cur == start {
					directWrites[e.To] = true
				}
				reach(arrival{id: e.To, data: true}, cur, "", e)
			}
			if m.isStore(cur.id) && e.From == cur.id && e.Async && !m.isStore(e.To) && !(isNew && cur == start) {
				consumers[cur.id] = true
				reach(arrival{id: e.To, data: true}, cur, "", e)
			}
			// Explicit data access remains meaningful inside a store's container.
			if (m.InSubtree(e.From, cur.id) || m.InSubtree(e.From, e.To)) && !(cur.data && m.format2() && dataStore(cur.id)) {
				continue
			}
			if cur.data && dataStore(cur.id) {
				if m.reads(e) && m.InSubtree(e.To, cur.id) && (!m.format2() || e.To == cur.id) {
					consumers[cur.id] = true
					reach(arrival{id: e.From, data: true}, cur, "", e)
				}
				continue
			}
			via := ""
			switch {
			case m.InSubtree(e.To, cur.id):
			case !(isNew && cur == start) && m.InSubtree(cur.id, e.To):
				via = e.To
			default:
				continue
			}
			reach(arrival{id: e.From, data: cur.data}, cur, via, e)
		}
	}
	paths := make(map[string]DependencyPath, len(states))
	for d, arrivals := range states {
		path := DependencyPath{dataSink: dataStore(d) && len(arrivals) == 1 && arrivals[0].data && !directWrites[d] && !consumers[d]}
		seen := map[arrival]bool{}
		var evidence func(arrival)
		evidence = func(at arrival) {
			if at == start || seen[at] {
				return
			}
			seen[at] = true
			for _, h := range alternatives[at] {
				path.Edges = append(path.Edges, h.edges...)
				evidence(h.to)
			}
		}
		for _, at := range arrivals {
			evidence(at)
		}
		for at := arrivals[0]; at != start; {
			h := next[at]
			role := "node"
			if at.data && dataStore(at.id) {
				role = "store"
			}
			path.Hops = append(path.Hops, PathHop{ID: at.id, Role: role})
			if h.via != "" {
				path.Hops = append(path.Hops, PathHop{ID: h.via, Role: "container"})
			}
			at = h.to
		}
		path.Hops = append(path.Hops, PathHop{ID: id, Role: "node"})
		paths[d] = path
	}
	return paths
}

// StoreBranch describes one fed shared store and the upstream write chain that populates it.
type StoreBranch struct {
	Store   string   `json:"store"`
	Writers []string `json:"writers"`
	Chain   []string `json:"chain"`
	Scope   string   `json:"scope,omitempty"`
}

// StoreJoin describes a consumer node that reads two or more independently fed shared stores.
type StoreJoin struct {
	Consumer string        `json:"consumer"`
	Join     string        `json:"join,omitempty"`
	Stores   []StoreBranch `json:"stores"`
}

// DetailValue returns the trimmed text after the first detail line starting with prefix
// (such as "scope:" or "join:"), or "" when none is present.
func DetailValue(n *Node, prefix string) string {
	if n == nil {
		return ""
	}
	for _, d := range n.Detail {
		if key, value, ok := detailKey(d); ok && key+":" == prefix && value != "" {
			return value
		}
	}
	return ""
}

// StoreWriters returns the sorted external nodes that asynchronously write (~>) directly to id.
func (m *Model) StoreWriters(id string) []string {
	n := m.Nodes[id]
	if n == nil || !m.isStore(id) {
		return nil
	}
	ix := m.idx()
	if writers, ok := ix.storeWriters[id]; ok {
		return writers
	}
	seen := map[string]bool{}
	for _, pos := range ix.in[id] {
		e := m.Edges[pos]
		if m.writes(e) && e.To == id && !m.InSubtree(e.From, id) {
			seen[e.From] = true
		}
	}
	ix.storeWriters[id] = sortedKeys(seen)
	return ix.storeWriters[id]
}

// MirrorItem describes a non-runtime rule or formula mirror relationship between two nodes.
type MirrorItem struct {
	Node   string `json:"node"`
	Reason string `json:"reason"`
}

// resolveDetailNode resolves a node id written inside a detail line (such as gateway: or mirror:)
// on declaring. In a mounted file, local ids and bound stubs are tried with declaring's mount
// prefix first, then as a composed id from the root map.
func (m *Model) resolveDetailNode(declaring *Node, rawID string) string {
	rawID = strings.TrimSpace(rawID)
	if rawID == "" || declaring == nil {
		return ""
	}
	prefix := ""
	if i := strings.LastIndex(declaring.ID, "."); i >= 0 {
		prefix = declaring.ID[:i+1]
		if cand := m.resolve(prefix + rawID); m.Nodes[cand] != nil {
			return cand
		}
	}
	if cand := m.resolve(rawID); m.Nodes[cand] != nil {
		return cand
	}
	if parent, child, ok := strings.Cut(rawID, "."); ok {
		pCand, cCand := m.resolve(prefix+parent), m.resolve(prefix+child)
		if m.Nodes[pCand] == nil {
			pCand, cCand = m.resolve(parent), m.resolve(child)
		}
		if m.Nodes[pCand] != nil && m.Nodes[cCand] != nil && m.InSubtree(cCand, pCand) {
			return cCand
		}
	}
	return ""
}

// MirrorsFor returns every node that id declares a `| mirror:` to or that declares a `| mirror:` to id.
func (m *Model) MirrorsFor(id string) []MirrorItem {
	seen := map[string]bool{}
	var out []MirrorItem
	add := func(node, reason string) {
		if node == "" || node == id || seen[node] {
			return
		}
		seen[node] = true
		out = append(out, MirrorItem{Node: node, Reason: reason})
	}
	if n := m.Nodes[id]; n != nil {
		for _, d := range n.Detail {
			if target, reason, ok := m.parseMirrorDetail(n, d); ok && target != "" {
				add(target, reason)
			}
		}
	}
	for _, otherID := range m.Order {
		if otherID == id {
			continue
		}
		other := m.Nodes[otherID]
		for _, d := range other.Detail {
			if target, reason, ok := m.parseMirrorDetail(other, d); ok && target == id {
				add(otherID, reason)
			}
		}
	}
	return out
}

// MirroredBy returns the nodes that declare `| mirror: <id> : <reason>` pointing at id.
func (m *Model) MirroredBy(id string) []MirrorItem {
	var out []MirrorItem
	seen := map[string]bool{}
	for _, otherID := range m.Order {
		if otherID == id || seen[otherID] {
			continue
		}
		other := m.Nodes[otherID]
		for _, d := range other.Detail {
			if target, reason, ok := m.parseMirrorDetail(other, d); ok && target == id {
				seen[otherID] = true
				out = append(out, MirrorItem{Node: otherID, Reason: reason})
				break
			}
		}
	}
	return out
}

func (m *Model) parseMirrorDetail(n *Node, detail string) (target, reason string, ok bool) {
	key, rest, valid := detailKey(detail)
	if !valid || key != detailMirror {
		return "", "", false
	}
	rawTarget, rawReason, hasColon := strings.Cut(rest, ":")
	rawTarget, rawReason = strings.TrimSpace(rawTarget), strings.TrimSpace(rawReason)
	if !hasColon || rawTarget == "" || rawReason == "" {
		return "", "", false
	}
	return m.resolveDetailNode(n, rawTarget), rawReason, true
}

// WriteChain traces the deepest upstream data-production chain ending at storeID
// (for example [vendor catalog_sync catalog_store bar_pool bar_writer bar_store]).
func (m *Model) WriteChain(storeID string) []string {
	ix := m.idx()
	if chain, ok := ix.writeChain[storeID]; ok {
		return chain
	}
	writers := m.StoreWriters(storeID)
	if len(writers) == 0 {
		ix.writeChain[storeID] = nil
		return nil
	}
	var best []string
	for _, w := range writers {
		chain := []string{w, storeID}
		visited := map[string]bool{storeID: true, w: true}
		cur := w
		for step := 0; step < 6; step++ {
			next := m.upstreamProducer(cur, visited)
			if next == "" {
				chain = append(m.externalSourcePull(cur, visited), chain...)
				break
			}
			visited[next] = true
			chain = append([]string{next}, chain...)
			cur = next
		}
		if len(chain) > len(best) {
			best = chain
		}
	}
	ix.writeChain[storeID] = best
	return best
}

func (m *Model) upstreamProducer(id string, visited map[string]bool) string {
	// 1. Prefer another fed core store that id reads synchronously (e.g. bar_pool -> catalog_store).
	for _, pos := range m.idx().out[id] {
		e := m.Edges[pos]
		if m.reads(e) && e.From == id && !visited[e.To] && len(m.StoreWriters(e.To)) > 0 {
			return e.To
		}
	}
	// 2. If id is a fed core store, step to its first unvisited async writer (e.g. catalog_sync ~> catalog_store).
	for _, w := range m.StoreWriters(id) {
		if !visited[w] {
			return w
		}
	}
	// 3. Prefer a biz node that feeds or is called by id (e.g. bar_pool -> bar_writer)
	// when that biz node itself reads a fed core store.
	positions := append(append([]int(nil), m.idx().in[id]...), m.idx().out[id]...)
	sort.Ints(positions) // preserve first-match order across incoming and outgoing edges
	for _, pos := range positions {
		e := m.Edges[pos]
		cand := ""
		if e.To == id && !visited[e.From] {
			cand = e.From
		} else if !e.Async && e.From == id && !visited[e.To] {
			cand = e.To
		}
		if cand != "" && m.Nodes[cand] != nil && m.Nodes[cand].Kind == Biz {
			for _, rp := range m.idx().out[cand] {
				re := m.Edges[rp]
				if m.reads(re) && re.From == cand && len(m.StoreWriters(re.To)) > 0 {
					return cand
				}
			}
		}
	}
	return ""
}

// externalSourcePull traces the terminal external data source that id pulls from,
// either directly (id -> vendor) or via a biz gateway (id -> rpc_gateway -> vendor).
func (m *Model) externalSourcePull(id string, visited map[string]bool) []string {
	for _, pos := range m.idx().out[id] {
		e := m.Edges[pos]
		if !e.Async && e.From == id && !visited[e.To] && m.Nodes[e.To] != nil && m.Nodes[e.To].Kind == Ext {
			return []string{e.To}
		}
	}
	var fallback []string
	for _, pos := range m.idx().out[id] {
		e := m.Edges[pos]
		if !e.Async && e.From == id && !visited[e.To] && m.Nodes[e.To] != nil && m.Nodes[e.To].Kind == Biz && len(m.StoreWriters(e.To)) == 0 {
			for _, rp := range m.idx().out[e.To] {
				re := m.Edges[rp]
				if !re.Async && re.From == e.To && !visited[re.To] && m.Nodes[re.To] != nil && m.Nodes[re.To].Kind == Ext {
					if m.declaresGateway(m.Nodes[re.To], e.To) {
						return []string{re.To, e.To}
					}
					if len(fallback) == 0 {
						fallback = []string{re.To, e.To}
					}
				}
			}
		}
	}
	return fallback
}

func (m *Model) declaresGateway(target *Node, gwID string) bool {
	if target == nil {
		return false
	}
	for _, detail := range target.Detail {
		key, value, ok := detailKey(detail)
		if !ok || key != detailGateway {
			continue
		}
		for _, tok := range strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t'
		}) {
			if gw := m.resolveDetailNode(target, tok); gw != "" && (m.InSubtree(gwID, gw) || m.InSubtree(gw, gwID)) {
				return true
			}
		}
	}
	return false
}

// NodeStoreJoin returns the StoreJoin for consumer id when id synchronously reads two or more
// independently fed shared (core) stores that have no direct edge between them.
func (m *Model) NodeStoreJoin(id string) *StoreJoin {
	n := m.Nodes[id]
	if n == nil {
		return nil
	}
	seenStore := map[string]bool{}
	var stores []string
	for _, pos := range m.idx().out[id] {
		e := m.Edges[pos]
		if !m.reads(e) || e.From != id || seenStore[e.To] {
			continue
		}
		writers := m.StoreWriters(e.To)
		if len(writers) == 0 {
			continue
		}
		// Skip a store if id is itself one of its writers or sits on its upstream write chain.
		isFeeder := false
		for _, w := range writers {
			if w == id {
				isFeeder = true
				break
			}
		}
		for _, c := range m.WriteChain(e.To) {
			if c == id {
				isFeeder = true
				break
			}
		}
		if isFeeder {
			continue
		}
		seenStore[e.To] = true
		stores = append(stores, e.To)
	}
	if len(stores) < 2 {
		return nil
	}
	// Check that at least two stores have distinct writer sets and no direct edge between them.
	independent := false
	for i := 0; i < len(stores) && !independent; i++ {
		for j := i + 1; j < len(stores); j++ {
			a, b := stores[i], stores[j]
			if strings.Join(m.StoreWriters(a), ",") == strings.Join(m.StoreWriters(b), ",") {
				continue
			}
			if m.hasDependency(a, b) || m.hasDependency(b, a) {
				continue
			}
			independent = true
			break
		}
	}
	if !independent {
		return nil
	}
	var branches []StoreBranch
	for _, s := range stores {
		branches = append(branches, StoreBranch{
			Store:   s,
			Writers: m.StoreWriters(s),
			Chain:   m.WriteChain(s),
			Scope:   DetailValue(m.Nodes[s], "scope:"),
		})
	}
	return &StoreJoin{
		Consumer: id,
		Join:     DetailValue(n, "join:"),
		Stores:   branches,
	}
}

func sortedKeys[T any](set map[string]T) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
