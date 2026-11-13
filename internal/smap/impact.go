package smap

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// PlanItem is what one planned node (+ new, ~ changed) touches.
type PlanItem struct {
	ID         string            `json:"id"`
	Mark       string            `json:"mark"`
	Kind       Kind              `json:"kind"`
	Title      string            `json:"title"`
	File       string            `json:"file,omitempty"`
	Line       int               `json:"line,omitempty"`
	Refs       []string          `json:"refs,omitempty"`
	Terms      []string          `json:"terms,omitempty"`
	Caveats    []string          `json:"caveats,omitempty"`
	Mirrors    []MirrorItem      `json:"mirrors,omitempty"`
	Scopes     map[string]string `json:"scopes,omitempty"`
	ReusesCore []string          `json:"reusesCore"`
	DependsBiz []string          `json:"dependsBiz"`
	DependsExt []string          `json:"dependsExt"`
	Dependents []string          `json:"dependents"`
	// Paths gives, for each existing dependent, the chain from it to this node, so a viewer can
	// say who a node is affected by and through which nodes: ["checkout","payment","ledger"].
	Paths   map[string][]string       `json:"paths"`
	Reasons map[string]DependencyPath `json:"reasons"`
	Wired   []string                  `json:"wired"`
	Flows   []string                  `json:"flows"`
	Notes   []Note                    `json:"notes"`
}

// Note is a warning about a planned node. The viewer words it from Code; Text is for the CLI.
type Note struct {
	Code string `json:"code"` // "cross-area-biz" | "no-dependency"
	Node string `json:"node,omitempty"`
	Area string `json:"area,omitempty"`
}

func (n Note) Text() string {
	if n.Code == "cross-area-biz" {
		area := n.Area
		if area == "" {
			area = "the top level"
		}
		return fmt.Sprintf("depends on business node %q in another area (%s)", n.Node, area)
	}
	return "declares no dependency, so it is unclear which shared nodes it reuses"
}

// Impact summarises how far the planned nodes reach into the rest of the system.
type Impact struct {
	// Level is "none", "extension" (only new business nodes), "contained"
	// (changes business nodes or adds a shared node) or "wide" (changes a shared node).
	Level    string     `json:"level"`
	Verdict  string     `json:"verdict"`
	Summary  Summary    `json:"summary"`
	Items    []PlanItem `json:"items"`
	Affected []string   `json:"affected"` // existing nodes the change reaches: dependents of ~ nodes, and nodes wired to + nodes
}

// Summary groups the planned nodes by what they do, so a viewer can phrase the verdict
// in its own language instead of parsing Verdict.
type Summary struct {
	ChangedCore []string `json:"changedCore"`
	NewCore     []string `json:"newCore"`
	ChangedBiz  []string `json:"changedBiz"`
	ChangedExt  []string `json:"changedExt"`
	NewOther    []string `json:"newOther"`
	Removed     []string `json:"removed"`
	Reused      []string `json:"reused"`  // distinct unmarked shared (core) nodes that planned nodes depend on
	Wired       []string `json:"wired"`   // unmarked existing nodes with a direct edge to a new (+) node, so they must change too
	Inspect     []string `json:"inspect"` // other existing nodes reached by the planned change (Affected minus Wired)
}

// WhatIf overlays a change in memory without overwriting existing plan marks.
func (m *Model) WhatIf(id string) error {
	id = m.resolve(id)
	n := m.Nodes[id]
	if n == nil {
		return m.unknownID(id, false)
	}
	if n.Mark == "" {
		n.Mark = "~"
	}
	return nil
}

func (m *Model) Impact() Impact {
	imp := Impact{Level: "none", Verdict: "No planned nodes. Mark a node with `+` (new) or `~` (changed) to see its impact.", Items: []PlanItem{}, Affected: []string{},
		Summary: Summary{ChangedCore: []string{}, NewCore: []string{}, ChangedBiz: []string{}, ChangedExt: []string{}, NewOther: []string{}, Removed: []string{}, Reused: []string{}, Wired: []string{}, Inspect: []string{}}}
	affected := map[string]bool{}
	wired := map[string]bool{}
	rank := map[string]int{"none": 0, "extension": 1, "contained": 2, "wide": 3}
	raise := func(level string) {
		if rank[level] > rank[imp.Level] {
			imp.Level = level
		}
	}

	before, after := m.planGraph(false), m.planGraph(true)
	marks := map[string]string{}
	eligible := map[string]bool{}
	for _, id := range m.Order {
		// A detached source keeps its plan declarations, but accepting this root
		// does not apply them. The mount itself belongs to its parent source.
		eligible[id] = !m.removed(m.Nodes[m.RootOf(id)].Parent)
		if eligible[id] {
			marks[id] = m.Nodes[id].Mark
		}
	}
	for _, graph := range []*Model{before, after} {
		for _, e := range graph.Edges {
			if e.Mark != "" && eligible[e.From] && marks[e.From] == "" {
				marks[e.From] = "~"
			}
		}
	}
	for _, id := range m.Order {
		n := m.Nodes[id]
		mark := marks[id]
		if mark == "" {
			continue
		}
		item := PlanItem{ID: id, Mark: mark, Kind: n.Kind, Title: n.Title,
			File: n.File, Line: n.Line, Refs: append([]string(nil), n.Refs...), Caveats: caveatLines(n), Mirrors: m.MirrorsFor(id),
			Terms:      m.nodeTermNames(n),
			ReusesCore: []string{}, DependsBiz: []string{}, DependsExt: []string{}, Dependents: []string{}, Paths: map[string][]string{}, Reasons: map[string]DependencyPath{}, Wired: []string{}, Flows: []string{}, Notes: []Note{}}

		paths := map[string]DependencyPath{}
		depSet := map[string]bool{}
		relevantEdges := map[*Model][]Edge{}
		if mark != "+" {
			for d, p := range before.dependentPaths(id) {
				depSet[d] = true
				relevantEdges[before] = append(relevantEdges[before], p.Edges...)
				if p.dataSink {
					continue
				}
				p.Graph = "before"
				paths[d] = p
			}
		}
		if mark != "-" {
			for d, p := range after.dependentPaths(id) {
				depSet[d] = true
				relevantEdges[after] = append(relevantEdges[after], p.Edges...)
				if p.dataSink {
					continue
				}
				p.Graph = "after"
				paths[d] = p
			}
		}
		var dependents []string
		for d := range paths {
			dependents = append(dependents, d)
		}
		sort.Strings(dependents)
		for _, d := range dependents {
			if marks[d] == "" && !m.removed(d) {
				depSet[d] = true
				item.Dependents = append(item.Dependents, d)
				item.Reasons[d] = paths[d]
				for _, h := range paths[d].Hops {
					item.Paths[d] = append(item.Paths[d], h.ID)
				}
				if sc := DetailValue(m.Nodes[d], "scope:"); sc != "" {
					if item.Scopes == nil {
						item.Scopes = map[string]string{}
					}
					item.Scopes[d] = sc
				}
			}
		}

		dependencies := map[string]bool{}
		if mark != "+" {
			for _, to := range before.FanOut(id) {
				dependencies[to] = true
			}
		}
		if mark != "-" {
			for _, to := range after.FanOut(id) {
				dependencies[to] = true
			}
		}
		for _, to := range sortedKeys(dependencies) {
			switch m.Nodes[to].Kind {
			case Core:
				if !depSet[to] && marks[to] == "" && !m.removed(to) {
					item.ReusesCore = append(item.ReusesCore, to)
				}
			case Biz:
				item.DependsBiz = append(item.DependsBiz, to)
				if area := m.Area(to); area != m.Area(id) {
					item.Notes = append(item.Notes, Note{Code: "cross-area-biz", Node: to, Area: area})
				}
			default:
				item.DependsExt = append(item.DependsExt, to)
			}
		}
		for _, d := range item.Dependents {
			affected[d] = true
			if mark == "+" || mark == "-" {
				graph := before
				if mark == "+" {
					graph = after
				}
				for _, pos := range graph.idx().out[d] {
					if graph.InSubtree(graph.Edges[pos].To, id) {
						wired[d] = true
						item.Wired = append(item.Wired, d)
						break
					}
				}
				raise("contained")
			}
		}
		touchedFlows := map[string]bool{}
		for _, graph := range []*Model{before, after} {
			if (graph == before && mark == "+") || (graph == after && mark == "-") {
				continue
			}
			for _, f := range graph.Flows {
				for _, s := range f.Steps {
					touched := graph.InSubtree(s.From, id) || graph.InSubtree(s.To, id)
					for _, candidate := range graph.stepEdges(s) {
						if graph.InSubtree(candidate.From, id) || graph.InSubtree(candidate.To, id) {
							touched = true
						}
						for _, e := range relevantEdges[graph] {
							if e.From == candidate.From && e.To == candidate.To && e.Async == candidate.Async && e.Label == candidate.Label {
								touched = true
							}
						}
					}
					if touched {
						touchedFlows[f.ID] = true
						break
					}
				}
			}
		}
		for _, f := range m.Flows {
			if touchedFlows[f.ID] {
				item.Flows = append(item.Flows, f.ID)
			}
		}
		if mark == "+" && len(dependencies) == 0 {
			item.Notes = append(item.Notes, Note{Code: "no-dependency"})
		}

		switch {
		case (mark == "~" || mark == "-") && n.Kind == Core:
			raise("wide")
		case mark == "+" && n.Kind == Core, mark == "~", mark == "-":
			raise("contained")
		default:
			raise("extension")
		}
		imp.Items = append(imp.Items, item)
	}
	imp.Affected = sortedKeys(affected)
	imp.Summary.Wired = sortedKeys(wired)
	inspect := map[string]bool{}
	for d := range affected {
		if !wired[d] {
			inspect[d] = true
		}
	}
	imp.Summary.Inspect = sortedKeys(inspect)
	m.summarize(&imp)
	imp.Verdict = verdict(imp)
	return imp
}

func (m *Model) removed(id string) bool {
	return m.markedAncestor(id, "-")
}

func (m *Model) markedAncestor(id, mark string) bool {
	for n := m.Nodes[id]; n != nil; n = m.Nodes[n.Parent] {
		if n.Mark == mark {
			return true
		}
	}
	return false
}

// Keep the pre-change and accepted graphs separate so no reported chain can
// splice a removed edge together with a newly added edge.
func (m *Model) planGraph(after bool) *Model {
	g := *m
	g.index, g.Edges, g.Flows = nil, nil, nil
	for _, e := range m.Edges {
		if after {
			if e.Mark == "-" || m.removed(e.Scope) || m.removed(e.From) || m.removed(e.To) {
				continue
			}
		} else {
			if e.Mark == "+" || m.markedAncestor(e.Scope, "+") || m.markedAncestor(e.From, "+") || m.markedAncestor(e.To, "+") {
				continue
			}
		}
		g.Edges = append(g.Edges, e)
	}
	for _, f := range m.Flows {
		if (after && m.removed(f.Scope)) || (!after && m.markedAncestor(f.Scope, "+")) {
			continue
		}
		g.Flows = append(g.Flows, f)
	}
	return &g
}

// summarize fills imp.Summary from the plan items.
func (m *Model) summarize(imp *Impact) {
	affected := map[string]bool{}
	for _, d := range imp.Affected {
		affected[d] = true
	}
	reused := map[string]bool{}
	for _, it := range imp.Items {
		for _, c := range it.ReusesCore {
			if !affected[c] {
				reused[c] = true
			}
		}
		switch {
		case it.Mark == "-":
			imp.Summary.Removed = append(imp.Summary.Removed, it.ID)
		case it.Mark == "~" && it.Kind == Core:
			imp.Summary.ChangedCore = append(imp.Summary.ChangedCore, it.ID)
		case it.Mark == "+" && it.Kind == Core:
			imp.Summary.NewCore = append(imp.Summary.NewCore, it.ID)
		case it.Mark == "~" && it.Kind == Ext:
			imp.Summary.ChangedExt = append(imp.Summary.ChangedExt, it.ID)
		case it.Mark == "~":
			imp.Summary.ChangedBiz = append(imp.Summary.ChangedBiz, it.ID)
		default:
			imp.Summary.NewOther = append(imp.Summary.NewOther, it.ID)
		}
	}
	imp.Summary.Reused = sortedKeys(reused)
}

func verdict(imp Impact) string {
	s := imp.Summary
	var parts []string
	if len(s.Removed) > 0 {
		parts = append(parts, "removes node(s) "+strings.Join(s.Removed, ", "))
	}
	if len(s.ChangedCore) > 0 {
		parts = append(parts, fmt.Sprintf("changes shared node(s) %s", strings.Join(s.ChangedCore, ", ")))
	}
	if len(s.NewCore) > 0 {
		parts = append(parts, fmt.Sprintf("adds shared node(s) %s, a new common point", strings.Join(s.NewCore, ", ")))
	}
	if len(s.ChangedBiz) > 0 {
		parts = append(parts, fmt.Sprintf("changes business node(s) %s", strings.Join(s.ChangedBiz, ", ")))
	}
	if len(s.ChangedExt) > 0 {
		parts = append(parts, fmt.Sprintf("changes external system(s) %s", strings.Join(s.ChangedExt, ", ")))
	}
	noExistingEdited := len(parts) == 0 && len(s.Wired) == 0 && len(s.Inspect) == 0
	if len(s.NewOther) > 0 {
		tail := ""
		if noExistingEdited && len(s.Reused) == 0 {
			tail = " and changes no existing node"
		}
		parts = append(parts, fmt.Sprintf("adds node(s) %s%s", strings.Join(s.NewOther, ", "), tail))
	}
	if len(s.Reused) > 0 {
		tail := ""
		if noExistingEdited {
			tail = ", and changes no existing node"
		}
		parts = append(parts, fmt.Sprintf("reuses shared node(s) %s (unchanged)%s", strings.Join(s.Reused, ", "), tail))
	}
	if len(s.Wired) > 0 {
		target := "new node(s)"
		if len(s.Removed) > 0 {
			target = "added or removed node(s)"
		}
		parts = append(parts, fmt.Sprintf("existing node(s) %s depend on the %s and must change too", strings.Join(s.Wired, ", "), target))
	}
	if len(s.Inspect) > 0 {
		parts = append(parts, fmt.Sprintf("inspect existing dependent(s) %s", strings.Join(s.Inspect, ", ")))
	}
	if len(parts) == 0 {
		return imp.Verdict
	}
	label := map[string]string{"extension": "EXTENSION", "contained": "CONTAINED", "wide": "WIDE"}[imp.Level]
	return label + ": " + strings.Join(parts, "; ")
}

// Text renders the impact as the short report agents read.
func (imp Impact) Text() string {
	return imp.TextWithTasks(nil)
}

// TextWithTasks renders the impact report and, when ownTasks is provided, includes each
// planned node's tasks from --tasks.
func (imp Impact) TextWithTasks(ownTasks map[string][]Task) string {
	var b strings.Builder
	fmt.Fprintln(&b, imp.Verdict)
	wired := map[string]bool{}
	for _, d := range imp.Summary.Wired {
		wired[d] = true
	}
	reused := map[string]bool{}
	for _, c := range imp.Summary.Reused {
		reused[c] = true
	}
	for _, it := range imp.Items {
		loc := ""
		if it.File != "" {
			loc = fmt.Sprintf(" (%s:%d)", it.File, it.Line)
		}
		fmt.Fprintf(&b, "\n%s %s %q%s\n", it.Mark, it.ID, it.Title, loc)
		list := func(label string, ids []string) {
			if len(ids) > 0 {
				fmt.Fprintf(&b, "  %s: %s\n", label, strings.Join(ids, ", "))
			}
		}
		list("refs", it.Refs)
		list("terms", it.Terms)
		for _, c := range it.Caveats {
			fmt.Fprintf(&b, "  caveat: %s\n", c)
		}
		for _, t := range ownTasks[it.ID] {
			fmt.Fprintf(&b, "  task: - %s %s\n", t.State.Box(), t.Text)
		}
		var unchangedCore, plannedCore []string
		for _, c := range it.ReusesCore {
			if reused[c] {
				unchangedCore = append(unchangedCore, c)
			} else {
				plannedCore = append(plannedCore, c)
			}
		}
		list("reuses shared (unchanged)", unchangedCore)
		list("depends on changed/new shared", plannedCore)
		list("depends on business", it.DependsBiz)
		list("depends on external", it.DependsExt)
		sort.Strings(it.Flows)
		list("flows touched", it.Flows)
		if len(it.Dependents) > 0 {
			var mustChange, toInspect []string
			for _, d := range it.Dependents {
				if wired[d] && slices.Contains(it.Wired, d) {
					mustChange = append(mustChange, d)
				} else {
					toInspect = append(toInspect, d)
				}
			}
			if len(mustChange) > 0 {
				fmt.Fprintf(&b, "  wired dependents (must change too, %d):\n", len(mustChange))
				for _, d := range mustChange {
					fmt.Fprintf(&b, "    %s\n", d)
				}
			}
			if len(toInspect) > 0 {
				fmt.Fprintf(&b, "  existing dependents to inspect (%d):\n", len(toInspect))
				for _, d := range toInspect {
					scopeSuffix := ""
					if sc := it.Scopes[d]; sc != "" {
						scopeSuffix = fmt.Sprintf(" [scope: %s]", sc)
					}
					if p := it.Paths[d]; len(p) > 2 {
						fmt.Fprintf(&b, "    %s (via %s)%s\n", d, strings.Join(p[1:len(p)-1], " > "), scopeSuffix)
					} else {
						fmt.Fprintf(&b, "    %s%s\n", d, scopeSuffix)
					}
				}
			}
		}
		if len(it.Mirrors) > 0 {
			fmt.Fprintf(&b, "  mirrors to sync (%d):\n", len(it.Mirrors))
			for _, mr := range it.Mirrors {
				fmt.Fprintf(&b, "    %s (%s)\n", mr.Node, mr.Reason)
			}
		}
		for _, n := range it.Notes {
			fmt.Fprintf(&b, "  note: %s\n", n.Text())
		}
	}
	return b.String()
}
