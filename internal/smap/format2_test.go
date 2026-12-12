package smap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestExplicitStoreImpactAndFlowEvidence(t *testing.T) {
	m := mustParse(t, `# sysmap-format: 2
biz data
  | store: records
~ biz writer
biz reader
biz publisher
biz consumer
writer -> data
  | access: write
reader ~> data
  | access: read
publisher -> data
  | access: write
data ~> consumer
flow consume
  data -> consumer
flow unrelated
  publisher -> data
`)
	imp := m.Impact()
	if !reflect.DeepEqual(imp.Affected, []string{"consumer", "data", "reader"}) {
		t.Fatalf("write propagation = %v", imp.Affected)
	}
	item := imp.Items[0]
	if !reflect.DeepEqual(item.Flows, []string{"consume"}) || item.Reasons["reader"].Hops[1].Role != "store" {
		t.Fatalf("flow/typed evidence = %+v", item)
	}
	if err := m.WhatIf("data"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(m.Impact().Affected, "publisher") {
		t.Fatal("direct store edits must inspect all callers")
	}
	show, _ := m.Show("consume")
	if !strings.Contains(show, "data ~> consumer") {
		t.Fatalf("actual transport missing: %s", show)
	}

	legacy := mustParse(t, "core bus\n~ biz producer\nbiz subscriber\nproducer ~> bus\nbus ~> subscriber\n")
	if !slices.Contains(legacy.Impact().Affected, "subscriber") {
		t.Fatal("legacy async chain stopped at store")
	}
	ordinary := mustParse(t, "# sysmap-format: 2\nbiz db\n  | store: data\n~ biz writer\nbiz reader\nwriter ~> db\nreader -> db\n  | access: read\n")
	if len(ordinary.Impact().Affected) != 0 {
		t.Fatal("transport alone inferred a write in format 2")
	}
}

func TestPlanGraphsDoNotSpliceEdgesAndRemovalWiresCallers(t *testing.T) {
	m := mustParse(t, `# sysmap-format: 2
~ biz target
biz middle
biz caller
- middle -> target
+ caller -> middle
`)
	imp := m.Impact()
	if slices.Contains(imp.Items[0].Dependents, "caller") {
		t.Fatal("spliced before/after edges into a nonexistent path")
	}
	if len(imp.Items) != 3 {
		t.Fatalf("planned edges must mark sources: %+v", imp.Items)
	}
	removed := mustParse(t, `# sysmap-format: 2
biz area
  - biz old
    biz child
biz direct
biz coarse
direct -> child
coarse -> area
`)
	i := removed.Impact()
	if !reflect.DeepEqual(i.Summary.Wired, []string{"direct"}) || !slices.Contains(i.Summary.Inspect, "coarse") {
		t.Fatalf("removal callers = %+v", i.Summary)
	}
}

func TestAnchoredRefsAndMetadataOwners(t *testing.T) {
	dir := t.TempDir()
	writeMapFile(t, dir, "code.txt", "AlphaSuffix _Alpha Alpha_\nAlpha Alpha\n(Alpha)\nαAlpha\nA+B\n")
	file := writeMapFile(t, dir, "map.smap", `# sysmap-format: 2
biz a
biz b
a -> b
  | unverified: confirm behavior
  @ code.txt#Alpha
flow work
  | open: unresolved ownership
  @ code.txt#A+B
  a -> b
`)
	m, _ := loadModel(t, file)
	diags, refs := m.CheckReferences()
	if len(diags) != 0 || len(refs) != 2 || !reflect.DeepEqual(refs[0].Lines, []int{2, 3}) || !reflect.DeepEqual(refs[1].Lines, []int{5}) {
		t.Fatalf("literal whole-word matches: %+v %+v", diags, refs)
	}
	if d := m.CheckCoverage([]string{"code.txt"}); len(d) != 0 {
		t.Fatalf("edge/flow ownership not covered: %+v", d)
	}
	caveats := m.FindCaveats()
	if !strings.Contains(caveats, "edge a -> b") || !strings.Contains(caveats, "flow work") {
		t.Fatalf("owner missing: %s", caveats)
	}
	show, _ := m.Show("a")
	if !strings.Contains(show, "@ code.txt#Alpha") {
		t.Fatalf("edge refs hidden: %s", show)
	}
	var data struct {
		Edges []struct{ Refs []string }
		Flows []struct{ Refs []string }
	}
	if err := json.Unmarshal(m.JSON("", nil), &data); err != nil || len(data.Edges[0].Refs) != 1 || len(data.Flows[0].Refs) != 1 {
		t.Fatalf("metadata JSON = %+v, %v", data, err)
	}
	writeMapFile(t, dir, "code.txt#Alpha", "legacy literal path")
	legacyFile := writeMapFile(t, dir, "legacy.smap", "biz a\n  @ code.txt#Alpha\n")
	legacy, _ := loadModel(t, legacyFile)
	if d, r := legacy.CheckReferences(); len(d) != 0 || len(r) != 0 {
		t.Fatalf("legacy # changed meaning: %v %v", d, r)
	}
	writeMapFile(t, dir, "code.txt", "AlphaSuffix\n")
	if d := m.CheckRefs(); !HasErrors(d) {
		t.Fatal("stale anchors not detected")
	}
	for _, format := range []string{"2", "3"} {
		t.Run("declaration literal format "+format, func(t *testing.T) {
			dir := t.TempDir()
			code := "restock_item!(item)\ndefp  restock_item!(item)\ndefp restock_item!extra(item)\ndefp restock_item!(item)\n# defp restock_item!(item)\n"
			writeMapFile(t, dir, "inventory.ex", code)
			file := writeMapFile(t, dir, "map.smap", "# sysmap-format: "+format+"\ncore inventory\n  @ inventory.ex#defp restock_item!\n")
			m, _ := loadModel(t, file)
			diags, refs := m.CheckReferences()
			// Literal matching excludes calls and longer names, but includes a comment
			// and now tolerates formatter spacing: `defp  restock_item!` on line 2 is
			// the same definition after a formatter run.
			if HasErrors(diags) || len(refs) != 1 || refs[0].Ref != "inventory.ex#defp restock_item!" || !reflect.DeepEqual(refs[0].Lines, []int{2, 4, 5}) {
				t.Fatalf("declaration literal: %+v %+v", diags, refs)
			}
			writeMapFile(t, dir, "inventory.ex", "# inserted line\n"+code)
			if d, r := m.CheckReferences(); HasErrors(d) || len(r) != 1 || !reflect.DeepEqual(r[0].Lines, []int{3, 5, 6}) {
				t.Fatalf("moved declaration literal: %+v %+v", d, r)
			}
			// Every `defp` gets formatter-style double spacing; the anchor still holds.
			writeMapFile(t, dir, "inventory.ex", strings.ReplaceAll(code, "defp restock", "defp  restock"))
			if d, r := m.CheckReferences(); HasErrors(d) || len(r) != 1 || !reflect.DeepEqual(r[0].Lines, []int{2, 4, 5}) {
				t.Fatalf("formatter spacing must not break the anchor: %+v %+v", d, r)
			}
			// A multi-token anchor wrapped across lines is still the same definition.
			writeMapFile(t, dir, "config.ex", "config :app,\n  :key\n")
			wrapFile := writeMapFile(t, dir, "wrap.smap", "# sysmap-format: "+format+"\ncore cfg\n  @ config.ex#config :app, :key\n")
			wm, _ := loadModel(t, wrapFile)
			wd, wr := wm.CheckReferences()
			if HasErrors(wd) || len(wr) != 1 || !reflect.DeepEqual(wr[0].Lines, []int{1}) {
				t.Fatalf("wrapped multi-token anchor: %+v %+v", wd, wr)
			}
		})
	}
}

func TestFormat2ValidationAndMixedMounts(t *testing.T) {
	for _, body := range []string{
		"biz a\n  | store:\n",
		"biz a\n  | access: read\n",
		"biz a\nbiz b\na -> b\n  | access: read\n",
		"biz a\nbiz b\n  | store: values\na -> b\n  | access: unknown\n",
		"biz a\nbiz b\n  | store: values\na -> b\n  | access: read\n  | access: write\n",
	} {
		m, d := Parse("# sysmap-format: 2\n" + body)
		if !HasErrors(append(d, m.Check()...)) {
			t.Fatalf("accepted invalid format2: %s", body)
		}
	}
	for _, source := range []string{"- biz a\n", "biz a\nbiz b\n+ a -> b\n"} {
		_, d := Parse(source)
		if !HasErrors(d) {
			t.Fatalf("format1 accepted new syntax: %s", source)
		}
	}
	dir := t.TempDir()
	writeMapFile(t, dir, "child.smap", "biz child\n")
	root := writeMapFile(t, dir, "root.smap", "# sysmap-format: 2\nbiz parent\n  mount child.smap\n")
	_, _, d, err := Load(root)
	if err != nil || !HasErrors(d) {
		t.Fatalf("mixed formats allowed: %v %v", err, d)
	}
}

func TestAcceptRemovalPreservesUnrelatedTextAndDetachedSource(t *testing.T) {
	dir := t.TempDir()
	childSource := "# sysmap-format: 2\n+ biz child\n  | open: do not accept detached source\n"
	child := writeMapFile(t, dir, "child.smap", childSource)
	source := `# sysmap-format: 2
# keep this comment
- biz old
  | unverified: retiring
  @ absent.txt
  biz inner
biz caller
biz target
caller -> inner
  | unverified: incident metadata
+ caller -> target
- biz detached
  mount child.smap
`
	file := writeMapFile(t, dir, "root.smap", source)
	m, _ := loadModel(t, file)
	if _, _, err := AcceptFiles(m.Files); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(file)
	want := "# sysmap-format: 2\n# keep this comment\nbiz caller\nbiz target\ncaller -> target\n"
	if string(got) != want {
		t.Fatalf("accepted source = %q, want %q", got, want)
	}
	childData, _ := os.ReadFile(child)
	if string(childData) != childSource {
		t.Fatal("detached mount source was edited")
	}
}

func TestAcceptPrevalidatesAllFilesAndRawBoundStubs(t *testing.T) {
	for _, dangling := range []string{
		"flow still_needed\n  caller -> old\n",
		"biz owner\n  | gateway: old\n",
		"biz owner\n  | mirror: old : retained copy\n",
	} {
		dir := t.TempDir()
		childSource := "# sysmap-format: 2\n~ biz child\n"
		child := writeMapFile(t, dir, "child.smap", childSource)
		source := "# sysmap-format: 2\nbiz mount_node\n  mount child.smap\n- biz old\nbiz caller\ncaller -> old\n" + dangling
		file := writeMapFile(t, dir, "root.smap", source)
		m, _ := loadModel(t, file)
		if _, _, err := AcceptFiles(m.Files); err == nil {
			t.Fatalf("accepted dangling reference: %s", dangling)
		}
		for f, want := range map[string]string{file: source, child: childSource} {
			data, _ := os.ReadFile(f)
			if string(data) != want {
				t.Fatalf("wrote %s before prevalidation", f)
			}
		}
	}
	dir := t.TempDir()
	child := writeMapFile(t, dir, "child.smap", "# sysmap-format: 2\n+ ext stub\n  | open: needs decision\n")
	file := writeMapFile(t, dir, "root.smap", "# sysmap-format: 2\ncore target\nbiz parent\n  mount child.smap\n  bind stub = target\n")
	m, _ := loadModel(t, file)
	if _, _, err := AcceptFiles(m.Files); err == nil || !strings.Contains(err.Error(), "open:") {
		t.Fatalf("bound raw stub bypassed gate: %v", err)
	}
	writeMapFile(t, dir, filepath.Base(child), "# sysmap-format: 2\n+ ext stub\n  @ missing.txt\n")
	if _, _, err := AcceptFiles(m.Files); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("bound raw stub bypassed ref gate: %v", err)
	}
}

func TestFlowEvidenceRetainsAlternatePathsAndTransport(t *testing.T) {
	m := mustParse(t, "~ biz target\nbiz left\nbiz right\nbiz watcher\nleft -> target\nright -> target\nwatcher -> left\nwatcher ~> right\nflow alternate\n  watcher -> right\n")
	if !slices.Contains(m.Impact().Items[0].Flows, "alternate") {
		t.Fatal("discarded a relevant edge outside the first display path")
	}
	show, _ := m.Show("alternate")
	if !strings.Contains(show, "watcher ~> right") {
		t.Fatalf("flow did not resolve actual transport: %s", show)
	}
}

func TestAcceptSharedMountAliasesAndRemovedRefSafety(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	childSource := "# sysmap-format: 2\n~ biz one\nbiz two\none -> two\n"
	child := writeMapFile(t, dir, "child.smap", childSource)
	if err := os.Symlink(child, filepath.Join(dir, "alias.smap")); err != nil {
		t.Fatal(err)
	}
	file := writeMapFile(t, dir, "root.smap", "# sysmap-format: 2\n- biz detached\n  mount child.smap\nbiz retained\n  mount alias.smap\n")
	m, _ := loadModel(t, file)
	if _, _, err := AcceptFiles(m.Files); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(child)
	if string(got) != strings.Replace(childSource, "~ biz one", "biz one", 1) {
		t.Fatalf("shared source lost edges during detachment: %s", got)
	}

	for _, ref := range []string{"../escape.txt", "/outside.txt", "https://example.invalid/code"} {
		source := "# sysmap-format: 2\n- biz old\n  @ " + ref + "\n"
		writeMapFile(t, dir, "root.smap", source)
		m, _ := loadModel(t, file)
		if _, _, err := AcceptFiles(m.Files); err == nil {
			t.Fatalf("removal accepted unsafe ref %s", ref)
		}
		got, _ := os.ReadFile(file)
		if string(got) != source {
			t.Fatal("unsafe acceptance wrote source")
		}
	}
}

func TestAcceptBlocksRemovingLastFlowCandidate(t *testing.T) {
	dir := t.TempDir()
	source := "# sysmap-format: 2\nbiz a\nbiz b\n- a -> b : old\na -> b : retained\nflow use\n  a -> b\n"
	file := writeMapFile(t, dir, "root.smap", source)
	m, _ := loadModel(t, file)
	if _, _, err := AcceptFiles(m.Files); err != nil {
		t.Fatalf("surviving flow candidate rejected: %v", err)
	}
	source = strings.Replace(source, "a -> b : retained\n", "", 1)
	writeMapFile(t, dir, "root.smap", source)
	m, _ = loadModel(t, file)
	if _, _, err := AcceptFiles(m.Files); err == nil {
		t.Fatal("accepted flow after removing its last candidate")
	}
	got, _ := os.ReadFile(file)
	if string(got) != source {
		t.Fatal("last-candidate validation wrote source")
	}
}

func TestStoreDataArrivalDoesNotAffectOtherWriters(t *testing.T) {
	for _, header := range []string{"", "# sysmap-format: 1\n", "# sysmap-format: 2\n"} {
		t.Run(strings.TrimSpace(header), func(t *testing.T) {
			source := "core first\ncore second\n~ biz writer\nbiz peer\nbiz reader\nbiz caller\nwriter ~> first\nfirst ~> second\npeer ~> second\nreader -> second\ncaller -> reader\n"
			if strings.Contains(header, "2") {
				source = strings.NewReplacer("core first\n", "core first\n  | store: first records\n", "core second\n", "core second\n  | store: second records\n", "~> first\n", "~> first\n  | access: write\n", "~> second\n", "~> second\n  | access: write\n", "reader -> second\n", "reader -> second\n  | access: read\n").Replace(source)
			}
			m := mustParse(t, header+source)
			imp := m.Impact()
			if slices.Contains(imp.Affected, "peer") || !slices.Contains(imp.Affected, "reader") || !slices.Contains(imp.Affected, "caller") {
				t.Fatalf("data arrival: affected=%v", imp.Affected)
			}
			if err := m.WhatIf("second"); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(m.Impact().Affected, "peer") {
				t.Fatal("direct store edit must still inspect every caller")
			}
		})
	}
}

func TestDataCauseSurvivesFeedbackAndMixedArrivals(t *testing.T) {
	source := `# sysmap-format: 2
~ biz writer
core first
  | store: records
core second
  | store: derived records
core untouched
  | store: unrelated records
biz peer
biz observer
biz indirect
writer -> first
  | access: write
first -> second
  | access: write
second ~> first
  | access: write
peer -> second
  | access: write
second ~> observer : first subscription
second ~> observer : parallel subscription
indirect -> observer
second -> indirect : feedback
first ~> untouched : no access annotation
`
	m := mustParse(t, source)
	imp := m.Impact()
	if !reflect.DeepEqual(imp.Affected, []string{"first", "indirect", "observer", "second"}) {
		t.Fatalf("feedback lost data provenance: %v", imp.Affected)
	}
	for _, reason := range imp.Items[0].Reasons {
		seen := map[string]bool{}
		for _, hop := range reason.Hops {
			if seen[hop.ID] || (hop.ID == "observer" && hop.Role != "node") {
				t.Fatalf("cyclic or mistyped display path: %+v", reason.Hops)
			}
			seen[hop.ID] = true
		}
	}
	// The same store also has an independent ordinary arrival, even when its
	// data state was queued first. Co-writers must now be inspected.
	m = mustParse(t, source+"second -> writer : direct code dependency\n")
	if !slices.Contains(m.Impact().Affected, "peer") {
		t.Fatal("data state suppressed an independent ordinary arrival")
	}
	m = mustParse(t, source)
	if err := m.WhatIf("observer"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(m.Impact().Affected, "peer") {
		t.Fatal("direct subscriber edit lost ordinary caller propagation")
	}
}

func TestIndirectTerminalStoreVisibilityFollowsConsumers(t *testing.T) {
	source := "# sysmap-format: 2\n~ biz writer\ncore first\n  | store: records\ncore terminal\n  | store: derived records\nwriter -> first\n  | access: write\nfirst -> terminal\n  | access: write\n"
	for _, tc := range []struct {
		name, extra string
		visible     bool
	}{
		{"no consumer", "", false},
		{"reader", "biz reader\nreader -> terminal\n  | access: read\n", true},
		{"subscriber", "biz subscriber\nterminal ~> subscriber\n", true},
		{"downstream write", "core last\n  | store: final records\nterminal -> last\n  | access: write\n", true},
		{"removed reader remains visible before", "biz reader\n- reader -> terminal\n  | access: read\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := mustParse(t, source+tc.extra)
			imp := m.Impact()
			if !slices.Contains(imp.Affected, "first") || slices.Contains(imp.Affected, "terminal") != tc.visible {
				t.Fatalf("terminal store visibility: %+v", imp)
			}
			if slices.Contains(imp.Summary.Reused, "terminal") {
				t.Fatal("hidden changed data is not unchanged reuse")
			}
		})
	}
}

func TestAcceptRejectsContradictoryRemovalPlansWithoutWriting(t *testing.T) {
	for _, plan := range []string{"- biz old\n  + biz fresh\n", "- biz old\n  ~ biz edited\n", "- biz old\nbiz caller\n+ caller -> old\n"} {
		dir := t.TempDir()
		source := "# sysmap-format: 2\n" + plan
		file := writeMapFile(t, dir, "root.smap", source)
		m, diags := loadModel(t, file)
		if !HasErrors(diags) {
			t.Errorf("check accepted contradictory plan: %s", plan)
		}
		if _, _, err := AcceptFiles(m.Files); err == nil {
			t.Errorf("accept accepted contradictory plan: %s", plan)
		}
		got, _ := os.ReadFile(file)
		if string(got) != source {
			t.Errorf("accept changed rejected plan: %q", got)
		}
	}
}

func TestLegacyStoreAndAccessDetailsRemainOrdinaryText(t *testing.T) {
	for _, header := range []string{"", "# sysmap-format: 1\n"} {
		m, diags := Parse(header + "biz a\n  | store: data\n  | access: internal only\n")
		if HasErrors(append(diags, m.Check()...)) || len(m.Nodes["a"].Detail) != 2 || len(m.StoreWriters("a")) != 0 {
			t.Fatalf("legacy details changed semantics: %v %+v", diags, m.Nodes["a"])
		}
	}
}

func TestImpactUsesEdgesAndEffectivePlanMarks(t *testing.T) {
	removed := mustParse(t, "# sysmap-format: 2\n- biz writer\ncore data\n  | store: records\nwriter -> data\n  | access: write\n")
	if imp := removed.Impact(); len(imp.Summary.Wired) != 0 || !slices.Contains(imp.Summary.Inspect, "data") {
		t.Fatalf("writer's store is not its caller: %+v", imp.Summary)
	}
	for _, mark := range []string{"+", "-"} {
		m := mustParse(t, "# sysmap-format: 2\n~ biz caller\ncore hub\ncore dependency\ncaller -> hub\n"+mark+" hub -> dependency\n")
		imp := m.Impact()
		if !slices.Contains(imp.Summary.ChangedCore, "hub") || slices.Contains(imp.Summary.Reused, "hub") {
			t.Fatalf("planned edge source reported unchanged: %+v", imp.Summary)
		}
	}
	for _, header := range []string{"", "# sysmap-format: 2\n"} {
		m := mustParse(t, header+"biz area\n  ~ biz changed\n  biz peer\nbiz sink\npeer -> sink\nflow unrelated\n  area -> sink\nflow direct\n  changed -> sink\n")
		if flows := m.Impact().Items[0].Flows; !reflect.DeepEqual(flows, []string{"direct"}) {
			t.Fatalf("shared-container flow falsely touched: %v", flows)
		}
	}
}

func TestRemovedOwnersKeepOnlyRefSafetyAndCountAsTouched(t *testing.T) {
	dir := t.TempDir()
	file := writeMapFile(t, dir, "root.smap", "# sysmap-format: 2\n- biz old\n  @ old.go\n  biz child\n    @ child.go\n    @ old.mmd\nbiz caller\ncaller -> child\n  @ edge.go\n")
	m, diagnostics := loadModel(t, file)
	if HasErrors(diagnostics) {
		t.Fatalf("removed diagrams still require files: %v", diagnostics)
	}
	if diags := m.CheckRefs(); len(diags) != 0 {
		t.Fatalf("removed owners still require files: %v", diags)
	}
	if diags := m.CheckTouched([]string{"old.go", "child.go", "edge.go"}); len(diags) != 0 {
		t.Fatalf("removed owners reported unmarked: %v", diags)
	}
	for _, ref := range []string{"../escape.go", "../escape.mmd"} {
		writeMapFile(t, dir, "root.smap", "# sysmap-format: 2\n- biz old\n  biz child\n    @ "+ref+"\n")
		m, _ = loadModel(t, file)
		if !HasErrors(m.CheckRefs()) {
			t.Fatal("inherited deletion bypassed reference path safety")
		}
	}
}

func TestAcceptDoesNotWriteDetachedExternalRepository(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"local", "external"} {
		if err := os.MkdirAll(filepath.Join(dir, name, ".git"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	childSource := "# sysmap-format: 2\n+ biz child\n  | open: detached source must stay untouched\n"
	child := writeMapFile(t, dir, "external/child.smap", childSource)
	file := writeMapFile(t, dir, "local/root.smap", "# sysmap-format: 2\n- biz plugin\n  mount ../external/child.smap\n")
	m, _ := loadModel(t, file)
	if _, _, err := AcceptFiles(m.Files); err != nil {
		t.Fatalf("read-only detachment rejected: %v", err)
	}
	got, _ := os.ReadFile(child)
	if string(got) != childSource {
		t.Fatal("detachment edited external source")
	}
	source := "# sysmap-format: 2\nbiz plugin\n  mount ../external/child.smap\n"
	for _, mark := range []string{"-", "~", "+"} {
		external := "# sysmap-format: 2\n" + mark + " biz child\n"
		writeMapFile(t, dir, "external/child.smap", external)
		writeMapFile(t, dir, "local/root.smap", source+"~ biz local\n")
		m, _ = loadModel(t, file)
		if _, _, err := AcceptFiles(m.Files); err == nil {
			t.Errorf("external rewrite accepted: %s", mark)
		}
		for path, want := range map[string]string{file: source + "~ biz local\n", child: external} {
			got, _ := os.ReadFile(path)
			if string(got) != want {
				t.Errorf("cross-repository rejection wrote %s: %q", path, got)
			}
		}
	}
	writeMapFile(t, dir, "external/child.smap", "# sysmap-format: 2\nbiz child\n")
	writeMapFile(t, dir, "local/root.smap", source+"- biz local\n")
	m, _ = loadModel(t, file)
	if _, _, err := AcceptFiles(m.Files); err != nil {
		t.Fatalf("unchanged retained external mount blocked local accept: %v", err)
	}
}

func TestAcceptPreservesIndentWithMarkerWhitespace(t *testing.T) {
	for _, separator := range []string{"  ", "\t"} {
		dir := t.TempDir()
		file := writeMapFile(t, dir, "root.smap", "+"+separator+"biz parent\n  ~"+separator+"biz child\n")
		m, _ := loadModel(t, file)
		if _, _, err := AcceptFiles(m.Files); err != nil {
			t.Fatalf("valid marker separator %q rejected: %v", separator, err)
		}
		got, _ := os.ReadFile(file)
		if string(got) != "biz parent\n  biz child\n" {
			t.Fatalf("accept changed declaration indent: %q", got)
		}
	}
}

func TestAcceptKeepsSurvivingSharedMountDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name, child string
		wantError   bool
	}{
		{"bound edge", "biz worker\next stub\nworker -> stub : required\n", false},
		{"added edge", "biz worker\next stub\n+ worker -> stub : required\n", false},
		{"missing planned ref", "+ biz worker\n  @ missing.go\next stub\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			root := "# sysmap-format: 2\n- biz old\nbiz target\n- biz gone\n  mount child.smap\n  bind stub = old\nbiz kept\n  mount child.smap\n  bind stub = target\n"
			file := writeMapFile(t, dir, "root.smap", root)
			child := writeMapFile(t, dir, "child.smap", "# sysmap-format: 2\n"+tc.child)
			_, _, err := AcceptFiles([]string{file})
			if (err != nil) != tc.wantError {
				t.Fatalf("accept error = %v, want error %v", err, tc.wantError)
			}
			got, _ := os.ReadFile(child)
			want := "# sysmap-format: 2\n" + tc.child
			if !tc.wantError {
				want = strings.Replace(want, "+ worker", "worker", 1)
			}
			if string(got) != want {
				t.Fatalf("surviving source changed incorrectly: %q, want %q", got, want)
			}
			if tc.wantError {
				got, _ := os.ReadFile(file)
				if string(got) != root {
					t.Fatal("gate failure partially wrote root")
				}
			}
		})
	}
}

func TestRemovedDiagramKeepsMapRelativeResolution(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	writeMapFile(t, dir, "docs/state.mmd", "graph LR\n  a --> b\n")
	file := writeMapFile(t, dir, "maps/root.smap", "# sysmap-format: 2\n- biz old\n  @ ../docs/state.mmd\n")
	for _, exists := range []bool{true, false} {
		if !exists {
			if err := os.Remove(filepath.Join(dir, "docs/state.mmd")); err != nil {
				t.Fatal(err)
			}
		}
		m, diags := loadModel(t, file)
		if HasErrors(diags) || HasErrors(m.CheckRefs()) || HasErrors(m.CheckAccept()) {
			t.Fatalf("safe removed diagram rejected (exists=%v): load=%v refs=%v accept=%v", exists, diags, m.CheckRefs(), m.CheckAccept())
		}
	}
}

func TestImpactKeepsHiddenDataOutOfReuseAndTraversesNestedStores(t *testing.T) {
	m := mustParse(t, "# sysmap-format: 2\n~ biz writer\ncore first\n  | store: records\ncore terminal\n  | store: derived\nwriter -> first\n  | access: write\nfirst -> terminal\n  | access: write\nwriter -> terminal\n")
	if imp := m.Impact(); slices.Contains(imp.Summary.Reused, "terminal") {
		t.Fatalf("hidden changed data reported unchanged: %+v", imp.Summary)
	}
	m = mustParse(t, "# sysmap-format: 2\n~ biz writer\ncore outer\n  | store: records\n  core inner\n    | store: derived\nbiz reader\nwriter -> outer\n  | access: write\nouter -> inner\n  | access: write\nreader -> inner\n  | access: read\n")
	if !slices.Contains(m.Impact().Affected, "reader") {
		t.Fatal("explicit write to nested store lost its reader")
	}
}

func TestFlowImpactResolvesEachPlanGraph(t *testing.T) {
	m := mustParse(t, "# sysmap-format: 2\nbiz area\n  biz reader\n~ biz writer\ncore data\n  | store: records\nwriter -> data\n  | access: write\nreader -> data\n  | access: read\n+ area -> data\n  | access: write\nflow consume\n  area -> data\n")
	for _, item := range m.Impact().Items {
		if item.ID == "writer" && !slices.Contains(item.Flows, "consume") {
			t.Fatal("added exact edge hid the before-graph flow evidence")
		}
	}
}

func TestAcceptSharedEdgesRequireConsistentSurvivingInstances(t *testing.T) {
	for _, nested := range []bool{false, true} {
		for _, bothRemoved := range []bool{false, true} {
			dir := t.TempDir()
			childSource := "# sysmap-format: 2\nbiz worker\next stub\nworker -> stub : shared\n  | unverified: metadata belongs to the edge\n"
			if bothRemoved {
				childSource = strings.Replace(childSource, "worker ->", "- worker ->", 1)
			}
			child := writeMapFile(t, dir, "child.smap", childSource)
			mount := "child.smap"
			if nested {
				writeMapFile(t, dir, "wrapper.smap", "# sysmap-format: 2\next stub\nbiz inner\n  mount child.smap\n  bind stub = stub\n")
				mount = "wrapper.smap"
			}
			first := "old"
			if bothRemoved {
				first = "target"
			}
			root := "# sysmap-format: 2\n- biz old\nbiz target\nbiz first\n  mount " + mount + "\n  bind stub = " + first + "\nbiz second\n  mount " + mount + "\n  bind stub = target\n"
			file := writeMapFile(t, dir, "root.smap", root)
			_, written, err := AcceptFiles([]string{file})
			if !bothRemoved {
				if err == nil || !strings.Contains(err.Error(), "different surviving mount instances") || len(written) != 0 {
					t.Fatalf("conflicting source accepted: nested=%v, written=%v, error=%v", nested, written, err)
				}
				for path, want := range map[string]string{file: root, child: childSource} {
					got, _ := os.ReadFile(path)
					if string(got) != want {
						t.Fatalf("conflict changed %s: %q", path, got)
					}
				}
			} else {
				if err != nil || len(written) != 2 {
					t.Fatalf("consistent removal rejected: nested=%v, written=%v, error=%v", nested, written, err)
				}
				got, _ := os.ReadFile(child)
				if string(got) != "# sysmap-format: 2\nbiz worker\next stub\n" {
					t.Fatalf("shared edge or its metadata survived removal: %q", got)
				}
			}
		}
	}
}

func TestAcceptOpenGatesUseEffectiveRawOwners(t *testing.T) {
	for _, tc := range []struct {
		source string
		blocks bool
	}{
		{"- biz old\n  | open: choose retirement\n", true},
		{"- biz old\n  biz inner\n    | open: choose retirement\n", true},
		{"- biz old\nbiz caller\ncaller -> old\n  | open: choose replacement\n", true},
		{"biz retained\n  | open: unrelated\n~ biz changed\n", false},
	} {
		dir := t.TempDir()
		file := writeMapFile(t, dir, "root.smap", "# sysmap-format: 2\n"+tc.source)
		_, written, err := AcceptFiles([]string{file})
		if (err != nil) != tc.blocks || (tc.blocks && (len(written) != 0 || !strings.Contains(err.Error(), "open:"))) {
			t.Fatalf("source=%q, written=%v, error=%v", tc.source, written, err)
		}
	}
}

func TestFlowJSONCountsEveryResolvedPlannedCandidate(t *testing.T) {
	m := mustParse(t, "# sysmap-format: 2\nbiz a\nbiz b\nbiz c\na -> b : existing one\na -> b : existing two\n+ a -> b : planned\n- a -> b : retired\nflow work\n  a -> b\n  a -> b\n  b -> c\n")
	var v struct {
		Flows []struct {
			Steps []struct {
				MarkCounts map[string]int `json:"markCounts"`
				Async      *bool          `json:"async"`
				Unresolved bool           `json:"unresolved"`
			}
		}
	}
	if err := json.Unmarshal(m.JSON("source", nil), &v); err != nil {
		t.Fatal(err)
	}
	steps := v.Flows[0].Steps
	for _, i := range []int{0, 1} {
		if !reflect.DeepEqual(steps[i].MarkCounts, map[string]int{"unchanged": 2, "added": 1, "removed": 1}) || steps[i].Async == nil || *steps[i].Async || steps[i].Unresolved {
			t.Fatalf("matched step %d lost candidate instances: %+v", i, steps[i])
		}
	}
	if !reflect.DeepEqual(steps[2].MarkCounts, map[string]int{"unchanged": 0, "added": 0, "removed": 0}) || steps[2].Async != nil || !steps[2].Unresolved {
		t.Fatalf("unresolved step inferred an edge: %+v", steps[2])
	}
}

func TestImpactPlanGraphsRespectBoundMountLifetimes(t *testing.T) {
	for _, tc := range []struct {
		root, item string
		want       []string
	}{
		{"biz caller\nbiz observer\n+ biz fresh\n- biz old_mount\n  mount child.smap\n  bind upstream = caller\n  bind watcher = observer\ncaller -> fresh\n", "fresh", []string{"caller"}},
		{"biz caller\nbiz observer\n~ biz target\n+ biz new_mount\n  mount child.smap\n  bind upstream = caller\n  bind watcher = observer\n- caller -> target\n", "target", nil},
	} {
		dir := t.TempDir()
		writeMapFile(t, dir, "child.smap", "# sysmap-format: 2\next upstream\next watcher\nwatcher -> upstream\n")
		file := writeMapFile(t, dir, "root.smap", "# sysmap-format: 2\n"+tc.root)
		m, _ := loadModel(t, file)
		found := false
		for _, item := range m.Impact().Items {
			if item.ID == tc.item {
				found = true
				if !slices.Equal(item.Dependents, tc.want) {
					t.Fatalf("mount lifetime spliced a bound edge into %s: %+v", tc.item, item.Dependents)
				}
			}
		}
		if !found {
			t.Fatalf("missing planned item %s", tc.item)
		}
	}
}

func TestImpactReachesReadersContainedByExplicitStores(t *testing.T) {
	for _, access := range []string{"read", "readwrite", "write", ""} {
		source := "# sysmap-format: 2\n~ biz writer\nbiz data\n  | store: records\n  biz reader\nwriter -> data\n  | access: write\nreader -> data\n"
		if access != "" {
			source += "  | access: " + access + "\n"
		}
		m := mustParse(t, source)
		want := access == "read" || access == "readwrite"
		if got := slices.Contains(m.Impact().Affected, "reader"); got != want {
			t.Fatalf("contained reader access=%q: affected=%v, want reader=%v", access, m.Impact().Affected, want)
		}
	}
}

func TestImpactFlowInstancesFollowMountLifetimes(t *testing.T) {
	for _, tc := range []struct {
		itemMark, mountMark string
		shared, nested      bool
		want                []string
	}{
		{"+", "-", false, false, nil},
		{"-", "+", false, false, nil},
		{"~", "-", false, false, []string{"plugin.work"}},
		{"~", "+", false, false, []string{"plugin.work"}},
		{"+", "-", true, false, []string{"kept.work"}},
		{"+", "-", false, true, nil},
	} {
		dir := t.TempDir()
		writeMapFile(t, dir, "child.smap", "# sysmap-format: 2\next upstream\next watcher\nwatcher -> upstream\nflow work\n  watcher -> upstream\n")
		mount := "child.smap"
		if tc.nested {
			writeMapFile(t, dir, "wrapper.smap", "# sysmap-format: 2\next upstream\next watcher\nbiz inner\n  mount child.smap\n  bind upstream = upstream\n  bind watcher = watcher\n")
			mount = "wrapper.smap"
		}
		source := "# sysmap-format: 2\nbiz caller\n" + tc.itemMark + " biz target\n" + tc.mountMark + " biz plugin\n  mount " + mount + "\n  bind upstream = target\n  bind watcher = caller\ncaller -> target\n"
		if tc.shared {
			source += "biz kept\n  mount child.smap\n  bind upstream = target\n  bind watcher = caller\n"
		}
		file := writeMapFile(t, dir, "root.smap", source)
		m, _ := loadModel(t, file)
		for _, item := range m.Impact().Items {
			if item.ID == "target" && !slices.Equal(item.Flows, tc.want) {
				t.Fatalf("flow lifetime item=%s mount=%s shared=%v nested=%v: got %v, want %v", tc.itemMark, tc.mountMark, tc.shared, tc.nested, item.Flows, tc.want)
			}
		}
	}
}

func TestImpactPlanSummariesFollowEdgeLifetimes(t *testing.T) {
	for _, tc := range []struct {
		name, itemMark, edgeMark, mountMark string
		shared                              bool
		wantCaller, wantReuse               bool
		wantLevel                           string
	}{
		{"detached addition", "", "+", "-", false, false, false, "contained"},
		{"unborn deletion", "", "-", "+", false, false, false, "extension"},
		{"surviving shared addition", "", "+", "-", true, true, true, "wide"},
		{"surviving shared deletion", "", "-", "+", true, true, true, "wide"},
		{"new item ignores before-only dependency", "+", "", "-", false, true, false, "contained"},
		{"removed item ignores after-only dependency", "-", "", "+", false, true, false, "wide"},
		{"changed item keeps before dependency", "~", "", "-", false, true, true, "wide"},
		{"changed item keeps after dependency", "~", "", "+", false, true, true, "wide"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			edge := "source -> destination\n"
			if tc.edgeMark != "" {
				edge = tc.edgeMark + " " + edge
			}
			writeMapFile(t, dir, "child.smap", "# sysmap-format: 2\next source\next destination\n"+edge)
			caller := "core caller\n"
			if tc.itemMark != "" {
				caller = tc.itemMark + " " + caller
			}
			source := "# sysmap-format: 2\n" + caller + "core target\n" + tc.mountMark + " biz plugin\n  mount child.smap\n  bind source = caller\n  bind destination = target\n"
			if tc.shared {
				source += "biz kept\n  mount child.smap\n  bind source = caller\n  bind destination = target\n"
			}
			file := writeMapFile(t, dir, "root.smap", source)
			m, _ := loadModel(t, file)
			imp := m.Impact()
			var ids []string
			for _, item := range imp.Items {
				ids = append(ids, item.ID)
				if item.ID == "caller" {
					want := []string{}
					if tc.wantReuse {
						want = append(want, "target")
					}
					if !slices.Equal(item.ReusesCore, want) {
						t.Fatalf("caller reuses=%v, want %v", item.ReusesCore, want)
					}
				}
			}
			wantIDs := []string{"plugin"}
			if tc.wantCaller {
				wantIDs = append([]string{"caller"}, wantIDs...)
			}
			if !slices.Equal(ids, wantIDs) {
				t.Fatalf("items=%v, want %v", ids, wantIDs)
			}
			wantChanged, wantReused := []string{}, []string{}
			if tc.wantCaller && (tc.itemMark == "" || tc.itemMark == "~") {
				wantChanged = append(wantChanged, "caller")
			}
			if tc.wantReuse {
				wantReused = append(wantReused, "target")
			}
			if imp.Level != tc.wantLevel || !slices.Equal(imp.Summary.ChangedCore, wantChanged) || !slices.Equal(imp.Summary.Reused, wantReused) {
				t.Fatalf("level=%s changedCore=%v reused=%v, want %s / %v / %v", imp.Level, imp.Summary.ChangedCore, imp.Summary.Reused, tc.wantLevel, wantChanged, wantReused)
			}
		})
	}
}

func TestImpactNodePlansFollowDeclaringMountLifetimes(t *testing.T) {
	for _, tc := range []struct {
		name, mountMark, nodeMark string
		shared, nested, edge      bool
		want                      []string
		level                     string
	}{
		{"detached change", "-", "~", false, false, false, []string{"plugin"}, "contained"},
		{"detached addition", "-", "+", false, false, false, []string{"plugin"}, "contained"},
		{"detached deletion", "-", "-", false, false, false, []string{"plugin"}, "contained"},
		{"shared source", "-", "~", true, false, false, []string{"plugin", "kept.cache"}, "wide"},
		{"nested detached change", "-", "~", false, true, false, []string{"plugin"}, "contained"},
		{"added mount keeps change", "+", "~", false, false, false, []string{"plugin", "plugin.cache"}, "wide"},
		{"detached implicit change", "-", "", false, false, true, []string{"plugin"}, "contained"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			child := "# sysmap-format: 2\n"
			if tc.nodeMark != "" {
				child += tc.nodeMark + " "
			}
			child += "core cache\next peer\n"
			if tc.edge {
				child += "- cache -> peer\n"
			}
			writeMapFile(t, dir, "child.smap", child)
			mount := "child.smap"
			if tc.nested {
				writeMapFile(t, dir, "wrapper.smap", "# sysmap-format: 2\nbiz inner\n  mount child.smap\n")
				mount = "wrapper.smap"
			}
			root := "# sysmap-format: 2\n" + tc.mountMark + " biz plugin\n  mount " + mount + "\n"
			if tc.shared {
				root += "biz kept\n  mount child.smap\n"
			}
			m, _ := loadModel(t, writeMapFile(t, dir, "root.smap", root))
			imp := m.Impact()
			var ids []string
			for _, item := range imp.Items {
				ids = append(ids, item.ID)
			}
			if !slices.Equal(ids, tc.want) || imp.Level != tc.level {
				t.Fatalf("items=%v level=%s, want %v / %s", ids, imp.Level, tc.want, tc.level)
			}
		})
	}
	// A removal declared in the root source is not a detached child-source plan.
	m := mustParse(t, "# sysmap-format: 2\n- biz parent\n  - core cache\n")
	imp := m.Impact()
	if len(imp.Items) != 2 || !slices.Equal(imp.Summary.Removed, []string{"parent", "cache"}) {
		t.Fatalf("same-source removals = %+v", imp)
	}
}

func TestFormat2PathLineRefWarns(t *testing.T) {
	dir := t.TempDir()
	writeMapFile(t, dir, "app/a.go", "one\ntwo\nthree\n")
	root := writeMapFile(t, dir, "map.smap", "# sysmap-format: 2\nbiz a \"A\"\n  @ app/a.go:2\n")
	_, m, _, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	diags := m.CheckRefs()
	found := false
	for _, d := range diags {
		if d.Level == "warn" && strings.Contains(d.Msg, "path:line") && strings.Contains(d.Msg, "drifts") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a path:line warning, got %+v", diags)
	}
	if HasErrors(diags) {
		t.Fatalf("path:line must warn, not error: %+v", diags)
	}

	// Format 1 keeps the old line-ref behaviour without the new warning.
	legacy := writeMapFile(t, dir, "legacy.smap", "biz a \"A\"\n  @ app/a.go:2\n")
	_, lm, _, err := Load(legacy)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range lm.CheckRefs() {
		if d.Level == "warn" && strings.Contains(d.Msg, "path:line") {
			t.Fatalf("format 1 must not warn about path:line: %+v", d)
		}
	}
}

func TestCheckWarnsOnDetailBudgets(t *testing.T) {
	long := strings.Repeat("x", 241)
	source := "# sysmap-format: 2\nbiz a \"A\"\n  | " + long + "\n" +
		"  | first stable constraint\n  | second\n  | third\n  | fourth\n  | fifth\n  | sixth\n" +
		"  | unverified: reserved lines do not count\n"
	m, parseDiags := Parse(source)
	if HasErrors(parseDiags) {
		t.Fatalf("parse: %+v", parseDiags)
	}
	diags := m.Check()
	var longWarn, countWarn bool
	for _, d := range diags {
		if d.Level != "warn" {
			continue
		}
		if strings.Contains(d.Msg, "241 runes") {
			longWarn = true
		}
		if strings.Contains(d.Msg, "free-text detail lines") && strings.Contains(d.Msg, "max 5") {
			countWarn = true
		}
	}
	if !longWarn || !countWarn {
		t.Fatalf("expected long-line and count warnings, got %+v", diags)
	}

	// Five free-text lines stay under the per-node budget.
	ok, parseDiags := Parse("# sysmap-format: 2\nbiz b \"B\"\n  | one\n  | two\n  | three\n  | four\n  | five\n  | unverified: not free text\n")
	if HasErrors(parseDiags) {
		t.Fatalf("parse: %+v", parseDiags)
	}
	for _, d := range ok.Check() {
		if d.Level == "warn" && strings.Contains(d.Msg, "free-text detail lines") {
			t.Fatalf("five free-text lines must not warn: %+v", d)
		}
	}
}

func TestCheckDetailBudgetsAreFormat2OnlyAndRuneAware(t *testing.T) {
	long := strings.Repeat("界", 241)
	// Format 1 keeps its old diagnostics: the new prose budgets never fire.
	legacy, parseDiags := Parse("biz a \"A\"\n  | " + long + "\n  | one\n  | two\n  | three\n  | four\n  | five\n  | six\n")
	if HasErrors(parseDiags) {
		t.Fatalf("parse: %+v", parseDiags)
	}
	for _, d := range legacy.Check() {
		if strings.Contains(d.Msg, "runes") || strings.Contains(d.Msg, "free-text detail lines") {
			t.Fatalf("format 1 must not emit prose budgets: %+v", d)
		}
	}

	// Rune counting, not bytes: 240 CJK runes pass, 241 warn.
	atLimit := strings.Repeat("界", 240)
	ok, parseDiags := Parse("# sysmap-format: 2\nbiz b \"B\"\n  | " + atLimit + "\n")
	if HasErrors(parseDiags) {
		t.Fatalf("parse: %+v", parseDiags)
	}
	for _, d := range ok.Check() {
		if strings.Contains(d.Msg, "runes") {
			t.Fatalf("240 CJK runes must pass: %+v", d)
		}
	}
	over, _ := Parse("# sysmap-format: 2\nbiz c \"C\"\n  | " + long + "\n")
	warned := false
	for _, d := range over.Check() {
		if strings.Contains(d.Msg, "241 runes") {
			warned = true
		}
	}
	if !warned {
		t.Fatalf("241 CJK runes must warn: %+v", over.Check())
	}
}

func TestFormat3TermsAreExemptFromProseBudgets(t *testing.T) {
	// A valid (if unresolved) full term ID, long enough to trip the 240-rune budget
	// if terms: were treated as free text.
	longTerms := "terms: sales." + strings.Repeat("t0", 130)
	source := "# sysmap-format: 3\nbiz a \"A\"\n  | one\n  | two\n  | three\n  | four\n  | five\n  | " + longTerms + "\n"
	m, parseDiags := Parse(source)
	if HasErrors(parseDiags) {
		t.Fatalf("parse: %+v", parseDiags)
	}
	for _, d := range m.Check() {
		if d.Level == "warn" && (strings.Contains(d.Msg, "runes") || strings.Contains(d.Msg, "free-text detail lines")) {
			t.Fatalf("format 3 terms: must be exempt from prose budgets: %+v", d)
		}
	}
}

func TestMultiTokenAnchorMatchesConsecutiveLines(t *testing.T) {
	dir := t.TempDir()
	writeMapFile(t, dir, "file.ex", "# def foo\ndef foo\n")
	root := writeMapFile(t, dir, "map.smap", "# sysmap-format: 2\ncore a\n  @ file.ex#def foo\n")
	_, m, _, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	diags, refs := m.CheckReferences()
	if HasErrors(diags) || len(refs) != 1 || !reflect.DeepEqual(refs[0].Lines, []int{1, 2}) {
		t.Fatalf("consecutive multi-token anchors: %+v %+v", diags, refs)
	}
}
