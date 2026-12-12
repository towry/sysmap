package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/towry/sysmap/internal/smap"
)

func TestVocabularyCLIBilingualCoreAndCapacity(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "system.smap")
	write := func(name, source string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("system.smap", "# sysmap-format: 3\nvocab \"sales.json\"\nbiz checkout\n  | terms: sales.smap\n")
	term := map[string]any{"id": "smap", "names": map[string]string{"zh-CN": "取消订单", "en": "Cancel order"}, "aliases": map[string][]string{"zh-CN": {"撤单"}}, "definition": "停止订单继续履约。", "exclusions": []string{"不代表退款已经完成。"}, "examples": []string{strings.Repeat("example", 15000)}}
	store := func() {
		data, err := json.Marshal(map[string]any{"schema": 1, "context": map[string]any{"id": "sales", "language": "zh-CN", "names": map[string]string{"zh-CN": "销售", "en": "Sales"}, "description": "销售履约，不含仓储。"}, "terms": []any{term}})
		if err != nil {
			t.Fatal(err)
		}
		write("sales.json", string(data))
	}
	store()
	for _, word := range []string{"撤单", "CANCEL ORDER"} {
		code, out, stderr := captureRun(t, "vocab", "--find", word, "--context", "sales", file)
		if code != 0 || !strings.Contains(out, "sales.smap") || strings.Contains(out, "停止订单") || stderr != "" {
			t.Fatalf("search: %d %q %q", code, out, stderr)
		}
	}
	for _, flags := range [][]string{nil, {"--full"}, {"--json"}} {
		args := append([]string{"vocab", "sales.smap", file}, flags...)
		code, out, stderr := captureRun(t, args...)
		if code != 0 || !strings.Contains(out, "不代表退款已经完成。") || !strings.Contains(out, "Cancel order") || strings.Contains(out, "exampleexample") || utf8.RuneCountInString(out) > outputLimit || stderr != "" {
			t.Fatalf("core: %v: %d %q %q", flags, code, out, stderr)
		}
	}
	if code, out, _ := captureRun(t, "show", "checkout", file); code != 0 || !strings.Contains(out, "Cancel order") {
		t.Fatalf("node terms: %d %q", code, out)
	}
	term["definition"] = strings.Repeat("定义", 600)
	store()
	for _, flags := range [][]string{nil, {"--json"}} {
		args := append([]string{"vocab", "sales.smap", file}, flags...)
		if code, out, stderr := captureRun(t, args...); code != 2 || out != "" || !strings.Contains(stderr, "--full") {
			t.Fatalf("atomic rejection: %d %q %q", code, out, stderr)
		}
		code, out, stderr := captureRun(t, append(args, "--full")...)
		if code != 0 || !strings.Contains(out, "不代表退款已经完成。") || strings.Contains(out, "exampleexample") || stderr != "" {
			t.Fatalf("core-only recovery: %d %q %q", code, out, stderr)
		}
	}
}

func TestVocabularyCLIUnknownTermExplainsMapScope(t *testing.T) {
	dir := t.TempDir()
	write := func(name, source string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("sales.json", `{"schema":1,"context":{"id":"sales","language":"en","names":{"en":"Sales"},"description":"Orders"},"terms":[{"id":"return","names":{"en":"Return"},"definition":"Return goods.","distinctions":[{"term":"payments.refund","note":"Money is handled separately."}]}]}`)
	write("payments.json", `{"schema":1,"context":{"id":"payments","language":"en","names":{"en":"Payments"},"description":"Money"},"terms":[{"id":"refund","names":{"en":"Refund"},"definition":"Return money."}]}`)
	area := write("sales.smap", "# sysmap-format: 3\nvocab \"sales.json\"\nbiz returns\n  | terms: sales.return\n")
	root := write("system.smap", "# sysmap-format: 3\nvocab \"payments.json\"\nbiz sales\n  mount sales.smap\n")
	for _, flags := range [][]string{nil, {"--json"}} {
		code, out, stderr := captureRun(t, append([]string{"check", area}, flags...)...)
		text := out + stderr
		if code != 1 || !strings.Contains(text, "unknown term") || !strings.Contains(text, "payments.refund") || !strings.Contains(text, "selected map and its mounts") || !strings.Contains(text, "composed root map") || !strings.Contains(text, "term ID") {
			t.Fatalf("partial map diagnostic: exit %d, stdout %q, stderr %q", code, out, stderr)
		}
		code, out, stderr = captureRun(t, append([]string{"check", root}, flags...)...)
		if code != 0 || stderr != "" || strings.Contains(out, "unknown term") {
			t.Fatalf("composed map: exit %d, stdout %q, stderr %q", code, out, stderr)
		}
	}
	write("sales.smap", "# sysmap-format: 3\nvocab \"sales.json\"\nbiz returns\n  | terms: payments.missing\n")
	code, out, stderr := captureRun(t, "check", root)
	if code != 1 || out != "" || !strings.Contains(stderr, "terms: on node") || !strings.Contains(stderr, "payments.missing") || !strings.Contains(stderr, "term ID") || !strings.Contains(stderr, "selected map and its mounts") {
		t.Fatalf("genuinely missing term: exit %d, stdout %q, stderr %q", code, out, stderr)
	}
}

func TestVocabularyCLIStablePagesAndDiscovery(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "system.smap")
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var terms []any
	for i := 0; i < 23; i++ {
		name := fmt.Sprintf("Order %02d", i)
		if i == 11 {
			name = strings.Repeat("<\\\"", 400)
		}
		terms = append(terms, map[string]any{"id": fmt.Sprintf("t%02d", i), "names": map[string]string{"en": name, "zh-CN": "订单"}, "definition": "Move goods, not money.", "examples": []string{"First example", "Different second example"}, "aliases": map[string][]string{"en": {"purchase"}, "zh-CN": {"订单"}}})
	}
	for _, ctx := range []string{"sales", "warehouse"} {
		data, err := json.Marshal(map[string]any{"schema": 1, "context": map[string]any{"id": ctx, "language": "en", "names": map[string]string{"en": "Orders"}, "description": "Scope for " + ctx}, "terms": terms})
		if err != nil {
			t.Fatal(err)
		}
		write(ctx+".json", data)
	}
	mapSource := "# sysmap-format: 3\nvocab \"sales.json\"\nvocab \"warehouse.json\"\n"
	for i := 0; i < 25; i++ {
		mapSource += fmt.Sprintf("biz n%d \"Order node %s\"\n", i, strings.Repeat("x", 80))
	}
	write("system.smap", []byte(mapSource))
	for _, jsonMode := range []bool{false, true} {
		seen := map[string]bool{}
		oversized := 0
		for page := 1; page < 30; page++ {
			args := []string{"vocab", "sales", file, "--page", fmt.Sprint(page)}
			if jsonMode {
				args = append(args, "--json")
			}
			code, out, stderr := captureRun(t, args...)
			fullCode, full, fullErr := captureRun(t, append(args, "--full")...)
			if fullCode != 0 || fullErr != "" {
				t.Fatalf("full page: %d %q", fullCode, fullErr)
			}
			if code == 2 {
				oversized++
				if out != "" || !strings.Contains(stderr, "--page "+fmt.Sprint(page)) || !strings.Contains(full, `sales.t11`) {
					t.Fatalf("same-page recovery: %d %q %q", code, out, stderr)
				}
			} else if code != 0 || stderr != "" || out != full || utf8.RuneCountInString(out) > 1000 {
				t.Fatalf("page %d: %d %q %q", page, code, out, stderr)
			}
			var ids []string
			done := false
			if jsonMode {
				var report struct {
					Items    []struct{ ID string }
					NextPage *int `json:"next_page"`
					Total    int
				}
				if err := json.Unmarshal([]byte(full), &report); err != nil || report.Total != 23 || len(report.Items) > 10 {
					t.Fatalf("page envelope: %s %v", full, err)
				}
				for _, item := range report.Items {
					ids = append(ids, item.ID)
				}
				done = report.NextPage == nil
			} else {
				for _, line := range strings.Split(full, "\n") {
					if strings.HasPrefix(line, "sales.t") {
						ids = append(ids, strings.Fields(line)[0])
					}
				}
				done = strings.Contains(full, "End of results.")
			}
			for _, id := range ids {
				if seen[id] {
					t.Fatalf("duplicate page item %s", id)
				}
				seen[id] = true
			}
			if done {
				break
			}
		}
		if len(seen) != 23 || oversized != 1 {
			t.Fatalf("page coverage: %d IDs, %d oversized", len(seen), oversized)
		}
	}
	code, out, stderr := captureRun(t, "vocab", "--find", "订单", file, "--json")
	if code != 0 || stderr != "" || !strings.Contains(out, "sales.t00") || !strings.Contains(out, "sales.t01") || strings.Contains(out, "definition") {
		t.Fatalf("disambiguation: %d %q %q", code, out, stderr)
	}
	for _, ctx := range []string{"sales", "warehouse"} {
		code, out, _ := captureRun(t, "vocab", "--find", "purchase", "--context", ctx, file)
		if code != 0 || !strings.Contains(out, ctx+".t00") || strings.Contains(out, "Move goods") {
			t.Fatalf("context search %s: %d %q", ctx, code, out)
		}
	}
	for _, part := range []string{"examples", "aliases", "refs", "nodes"} {
		code, out, stderr := captureRun(t, "vocab", "sales.t00", "--part", part, "--json", file)
		if code != 0 || stderr != "" || !strings.Contains(out, `"kind":"`+part+`"`) || strings.Contains(out, "Move goods") {
			t.Fatalf("part %s: %d %q %q", part, code, out, stderr)
		}
	}
	code, out, _ = captureRun(t, "vocab", file, "--json")
	if code != 0 || !strings.Contains(out, "Scope for sales") || !strings.Contains(out, "Scope for warehouse") {
		t.Fatalf("context scopes: %d %q", code, out)
	}
	code, out, _ = captureRun(t, "find", "Order", file)
	if code != 0 || utf8.RuneCountInString(out) > 1000 || !strings.Contains(out, "n0 [biz]") || !strings.Contains(out, "[term] sales.t00") || !strings.Contains(out, "omitted") {
		t.Fatalf("mixed discovery: %d %q", code, out)
	}
	for _, args := range [][]string{{"sales.t00", "--page", "1"}, {"--part", "core"}, {"--context", "sales"}, {"sales.t00", "--find", "Order"}, {"--find", ""}, {"sales.t00", "--part", "missing"}, {"sales", "--page", "0"}, {"order"}, {"--find", "Order", "--context", ""}, {"sales.t00", "--part", ""}, {"sales", "warehouse"}, {"--refs"}} {
		code, out, stderr := captureRun(t, append(append([]string{"vocab"}, args...), file)...)
		if code != 2 || out != "" || stderr == "" {
			t.Fatalf("invalid %v: %d %q %q", args, code, out, stderr)
		}
	}
	// Execute the emitted commands, not only a hand-built equivalent: a bare
	// system.smap is also a valid context.term selector in the new grammar.
	t.Chdir(dir)
	for _, env := range []string{"", "system.smap"} {
		t.Setenv("SYSMAP_FILE", env)
		for _, scenario := range []struct {
			args     []string
			prefix   string
			wantCode int
		}{
			{[]string{"vocab", "sales"}, "Next: ", 0},
			{[]string{"vocab", "sales.t11", "--json"}, "retry: ", 2},
			{[]string{"find", "Order"}, "Vocabulary details: ", 0},
		} {
			code, out, stderr := captureRun(t, scenario.args...)
			if code != scenario.wantCode {
				t.Fatalf("command source %v: %d %q %q", scenario.args, code, out, stderr)
			}
			_, command, found := strings.Cut(out+stderr, scenario.prefix)
			if !found {
				t.Fatalf("missing command: %q %q", out, stderr)
			}
			command = strings.SplitN(command, "\n", 2)[0]
			// This fixture's command words contain neither whitespace nor quotes.
			words := strings.Fields(command)
			for i := range words {
				words[i] = strings.Trim(words[i], "'")
			}
			code, recovered, errOut := captureRun(t, words[1:]...)
			if code != 0 || recovered == "" || errOut != "" {
				t.Fatalf("emitted command %q: %d %q %q", command, code, recovered, errOut)
			}
			if scenario.wantCode == 2 && !strings.Contains(recovered, "Move goods, not money.") {
				t.Fatalf("lost core: %q", recovered)
			}
		}
	}
}

func TestCheckStrictJSONAndCommandFlags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "map.smap")
	if err := os.WriteFile(path, []byte("biz checkout\n  | Open: undecided\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, strict := range []bool{false, true} {
		args := []string{"check", path, "--json"}
		want := 0
		if strict {
			args = append(args, "--strict")
			want = 1
		}
		code, out, stderr := captureRun(t, args...)
		var report struct {
			OK          bool               `json:"ok"`
			Nodes       int                `json:"nodes"`
			Diagnostics []smap.Diag        `json:"diagnostics"`
			Versions    []smap.FileVersion `json:"versions"`
		}
		if json.Unmarshal([]byte(out), &report) != nil || code != want || report.OK == strict || report.Nodes != 1 || len(report.Diagnostics) != 1 || len(report.Versions) != 1 || stderr != "" {
			t.Fatalf("strict=%v: %d %s %s", strict, code, out, stderr)
		}
	}
	missing := filepath.Join(t.TempDir(), "missing.smap")
	for _, args := range [][]string{
		{"check", missing, "--json"},
		{"check", path, "--json", "--tasks", missing},
	} {
		code, out, stderr := captureRun(t, args...)
		var report struct {
			OK          bool
			Diagnostics []smap.Diag
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil || code != 1 || report.OK || len(report.Diagnostics) == 0 || !smap.HasErrors(report.Diagnostics) || stderr != "" {
			t.Errorf("I/O failure must remain JSON: %v: %d %q %q, %v", args, code, out, stderr, err)
		}
	}
	for _, args := range [][]string{
		{"check", path, "foo"}, {"check", path, "-d", "9"},
		{"check", path, "-o", "x.html"}, {"check", path, "-addr", "z"},
		{"outline", path, "--json=false"}, {"check", path, "--coverage"},
	} {
		if code, _, stderr := captureRun(t, args...); code == 0 || stderr == "" {
			t.Fatalf("accepted invalid arguments %v: %d %q", args, code, stderr)
		}
	}
	if code, _, stderr := captureRun(t, "show", "chekout", path); code == 0 || !strings.Contains(stderr, `did you mean "checkout"?`) {
		t.Fatalf("suggestion: %d %q", code, stderr)
	}
	if code, _, stderr := captureRun(t, "serve", filepath.Join(t.TempDir(), "absent.smap")); code == 0 || !strings.Contains(stderr, "no such file") {
		t.Fatalf("missing serve file: %d %q", code, stderr)
	}
	noExtension := filepath.Join(t.TempDir(), "mymap")
	if err := os.WriteFile(noExtension, []byte("biz a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := captureRun(t, "check", noExtension); code != 0 {
		t.Fatalf("extensionless file: %d %q", code, stderr)
	}
}

func TestCheckRefsOnlyFailsWithTheFlag(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "root.smap")
	if err := os.WriteFile(path, []byte("biz a \"A\"\n  @ a.txt:9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"check", path}); code != 0 {
		t.Fatalf("check without --refs = %d, want 0", code)
	}
	if code := run([]string{"check", "--refs", path}); code != 1 {
		t.Fatalf("check --refs = %d, want 1", code)
	}
}

func TestCheckReportsAMissingDiagramWithItsLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "root.smap")
	if err := os.WriteFile(path, []byte("biz a \"A\"\n  @ docs/state.mmd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := captureRun(t, "check", path)
	if code != 1 || out != "" {
		t.Fatalf("check = exit %d, stdout %q", code, out)
	}
	if !strings.Contains(errOut, path+":2: error:") || !strings.Contains(errOut, `diagram "docs/state.mmd" does not exist`) {
		t.Fatalf("check stderr = %q", errOut)
	}
}

func TestAcceptDoesNotWriteWhenAnyFileHasErrors(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "root.smap")
	child := filepath.Join(dir, "child.smap")
	rootSource := "+ biz parent\n  mount child.smap\n"
	for _, childSource := range []string{"# sysmap-format: 99\n+ biz child\n", "not valid syntax\n+ biz child\n"} {
		if err := os.WriteFile(root, []byte(rootSource), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(child, []byte(childSource), 0o644); err != nil {
			t.Fatal(err)
		}
		code, _, stderr := captureRun(t, "accept", root)
		if code != 1 || !strings.Contains(stderr, "error:") {
			t.Fatalf("accept: %d %q", code, stderr)
		}
		for path, want := range map[string]string{root: rootSource, child: childSource} {
			got, err := os.ReadFile(path)
			if err != nil || string(got) != want {
				t.Fatalf("%s changed: %q (%v)", path, got, err)
			}
		}
	}
	if err := os.Remove(child); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := captureRun(t, "accept", root); code != 1 {
		t.Fatalf("accept missing mount: %d", code)
	}
	if got, _ := os.ReadFile(root); string(got) != rootSource {
		t.Fatalf("root changed: %q", got)
	}
}

func captureRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	rOut, wOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	rErr, wErr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = wOut, wErr
	code := run(args)
	wOut.Close()
	wErr.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	out, err := io.ReadAll(rOut)
	if err != nil {
		t.Fatal(err)
	}
	errOut, err := io.ReadAll(rErr)
	if err != nil {
		t.Fatal(err)
	}
	rOut.Close()
	rErr.Close()
	return code, string(out), string(errOut)
}

func TestDiagnosticLinesQuietsWarningsOutsideCheck(t *testing.T) {
	diags := []smap.Diag{
		{File: "/tmp/a.smap", Line: 2, Level: "warn", Msg: "warning one"},
		{File: "/tmp/a.smap", Line: 3, Level: "error", Msg: "error one"},
	}
	checkLines := diagnosticLines("/tmp/a.smap", true, diags)
	wantCheck := []string{
		"/tmp/a.smap:2: warn: warning one",
		"/tmp/a.smap:3: error: error one",
	}
	if strings.Join(checkLines, "\n") != strings.Join(wantCheck, "\n") {
		t.Fatalf("check lines = %q, want %q", checkLines, wantCheck)
	}

	quiet := diagnosticLines("/tmp/a.smap", false, diags)
	wantQuiet := []string{
		"/tmp/a.smap:3: error: error one",
		"note: 1 warning (run 'sysmap check' to see them)",
	}
	if strings.Join(quiet, "\n") != strings.Join(wantQuiet, "\n") {
		t.Fatalf("non-check lines = %q, want %q", quiet, wantQuiet)
	}

	two := diagnosticLines("/tmp/a.smap", false, []smap.Diag{
		{File: "/tmp/a.smap", Line: 1, Level: "warn", Msg: "a"},
		{File: "/tmp/a.smap", Line: 2, Level: "warn", Msg: "b"},
	})
	if len(two) != 1 || two[0] != "note: 2 warnings (run 'sysmap check' to see them)" {
		t.Fatalf("two-warning summary = %q", two)
	}

	if got := diagnosticLines("/tmp/a.smap", false, nil); len(got) != 0 {
		t.Fatalf("no diagnostics = %q, want no lines", got)
	}

	three := []smap.Diag{
		{File: "/tmp/a.smap", Line: 1, Level: "error", Msg: "same"},
		{File: "/tmp/a.smap", Line: 2, Level: "error", Msg: "same"},
		{File: "/tmp/a.smap", Line: 3, Level: "error", Msg: "same"},
	}
	if got := diagnosticLines("/tmp/a.smap", true, three); len(got) != 3 || strings.Contains(strings.Join(got, "\n"), "more like this") {
		t.Fatalf("three identical diagnostics must not collapse: %q", got)
	}
	four := append(append([]smap.Diag(nil), three...), smap.Diag{File: "/tmp/a.smap", Line: 4, Level: "error", Msg: "same"})
	if got := diagnosticLines("/tmp/a.smap", true, four); !strings.Contains(strings.Join(got, "\n"), "(and 1 more like this in /tmp/a.smap)") {
		t.Fatalf("four identical diagnostics must collapse: %q", got)
	}
}

func TestDiagnosticLinesCollapseRepeatedMessagesPerFile(t *testing.T) {
	var diags []smap.Diag
	for line := 1; line <= 5; line++ {
		diags = append(diags, smap.Diag{File: "/tmp/a.smap", Line: line, Level: "error", Msg: "same message"})
	}
	diags = append(diags, smap.Diag{File: "/tmp/a.smap", Line: 6, Level: "error", Msg: "other message"})
	got := diagnosticLines("/tmp/a.smap", true, diags)
	want := []string{
		"/tmp/a.smap:1: error: same message",
		"/tmp/a.smap:2: error: same message",
		"/tmp/a.smap:3: error: same message",
		"(and 2 more like this in /tmp/a.smap)",
		"/tmp/a.smap:6: error: other message",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("collapsed lines = %q, want %q", got, want)
	}

	var perFile []smap.Diag
	for _, file := range []string{"/tmp/a.smap", "/tmp/b.smap"} {
		for line := 1; line <= 4; line++ {
			perFile = append(perFile, smap.Diag{File: file, Line: line, Level: "error", Msg: "same"})
		}
	}
	got = diagnosticLines("/tmp/root.smap", true, perFile)
	if strings.Count(strings.Join(got, "\n"), "same") != 6 {
		t.Fatalf("each file keeps three lines, got %q", got)
	}
	for _, want := range []string{
		"(and 1 more like this in /tmp/a.smap)",
		"(and 1 more like this in /tmp/b.smap)",
	} {
		if !strings.Contains(strings.Join(got, "\n"), want) {
			t.Fatalf("collapsed lines = %q, want %q", got, want)
		}
	}
}

func TestRunPrintsOnlyAWarningSummaryOutsideCheck(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "root.smap")
	if err := os.WriteFile(path, []byte("core shared \"S\"\n  biz app \"A\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := captureRun(t, "outline", path)
	if code != 0 {
		t.Fatalf("outline exit = %d", code)
	}
	if !strings.Contains(out, `[biz] app "A"`) {
		t.Fatalf("outline stdout = %q", out)
	}
	if errOut != "note: 1 warning (run 'sysmap check' to see them)\n" {
		t.Fatalf("outline stderr = %q", errOut)
	}

	// --no-convergence turns the section off; without it, outline prints it.
	code, out, errOut = captureRun(t, "outline", "--no-convergence", path)
	if code != 0 || strings.Contains(out, "convergence:") {
		t.Fatalf("outline --no-convergence = exit %d, stdout %q", code, out)
	}
	if errOut != "note: 1 warning (run 'sysmap check' to see them)\n" {
		t.Fatalf("outline --no-convergence stderr = %q", errOut)
	}
	// Default stays on: a hub-less map still lets outline exit 0, but the
	// --no-convergence gate is the only difference.
	code, out, errOut = captureRun(t, "outline", path)
	if code != 0 || strings.Contains(out, "convergence:") {
		t.Fatalf("outline default = exit %d, stdout %q", code, out)
	}
	// Default on: a map with a hub prints the section.
	hub := filepath.Join(dir, "hub.smap")
	if err := os.WriteFile(hub, []byte("biz a\nbiz b\ncore hub\na -> hub\nb -> hub\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := captureRun(t, "outline", hub); code != 0 || !strings.Contains(out, "convergence:") {
		t.Fatalf("outline default with hub = exit %d, stdout %q", code, out)
	}

	code, out, errOut = captureRun(t, "check", path)
	if code != 0 {
		t.Fatalf("check exit = %d", code)
	}
	if !strings.Contains(errOut, `business node "app" sits inside shared node "shared"`) || strings.Contains(errOut, "note:") {
		t.Fatalf("check stderr = %q", errOut)
	}
	if !strings.Contains(out, "ok: 2 nodes") {
		t.Fatalf("check stdout = %q", out)
	}
}

func TestRunStillPrintsErrorsAndCollapsesRepeats(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.smap")
	if err := os.WriteFile(bad, []byte("biz a \"A\"\nbiz b \"B\"\na -> ghost\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := captureRun(t, "outline", bad)
	if code != 1 || out != "" {
		t.Fatalf("outline with an error = exit %d, stdout %q", code, out)
	}
	if !strings.Contains(errOut, `unknown node "ghost"`) || strings.Contains(errOut, "note:") {
		t.Fatalf("error stderr = %q", errOut)
	}

	repeated := filepath.Join(dir, "repeated.smap")
	if err := os.WriteFile(repeated, []byte("core root\n   core a\n   core b\n   core c\n   core d\n   core e\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut = captureRun(t, "check", repeated)
	if code != 1 {
		t.Fatalf("repeated check exit = %d", code)
	}
	if got := strings.Count(errOut, "indent must be a multiple of 2 spaces"); got != 3 {
		t.Fatalf("printed %d repeated messages, want 3:\n%s", got, errOut)
	}
	if !strings.Contains(errOut, "(and 2 more like this in "+repeated+")") {
		t.Fatalf("stderr lacks the collapse line:\n%s", errOut)
	}
}

func TestCheckTasksFlagWarnsButDoesNotFail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "root.smap")
	if err := os.WriteFile(path, []byte("+ biz new \"New\"\nbiz with \"With\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tasksPath := filepath.Join(dir, "tasks.md")
	if err := os.WriteFile(tasksPath, []byte("- [ ] ghost: missing task\n- [x] with: finished task\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := captureRun(t, "check", path, "--tasks", tasksPath)
	if code != 0 {
		t.Fatalf("check --tasks = %d, want 0", code)
	}
	if !strings.Contains(out, "ok:") {
		t.Fatalf("check stdout = %q", out)
	}
	for _, want := range []string{"task names unknown node \"ghost\"", "planned node \"new\" has no task"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("check stderr = %q, want %q", errOut, want)
		}
	}

	if code, _, errOut := captureRun(t, "check", path); code != 0 || errOut != "" {
		t.Fatalf("check without tasks = exit %d, stderr %q", code, errOut)
	}

	if code, _, errOut := captureRun(t, "check", path, "--tasks", filepath.Join(dir, "missing.md")); code != 1 || !strings.Contains(errOut, "cannot read tasks") {
		t.Fatalf("missing tasks file = exit %d, stderr %q", code, errOut)
	}
}

func TestTasksAreNotAutoDetectedAndBuildIncludesThem(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "root.smap")
	if err := os.WriteFile(path, []byte("biz a \"A\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tasksPath := filepath.Join(dir, "root.tasks.md")
	if err := os.WriteFile(tasksPath, []byte("- [~] a: doing the work\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := captureRun(t, "json", path)
	if code != 0 || errOut != "" {
		t.Fatalf("json without tasks = exit %d, stderr %q", code, errOut)
	}
	if strings.Contains(out, `"progress"`) || strings.Contains(out, `"tasks"`) {
		t.Fatalf("a tasks file next to the map was auto-detected: %s", out)
	}

	code, out, errOut = captureRun(t, "json", path, "--tasks", tasksPath)
	if code != 0 || !strings.Contains(out, `"progress"`) || !strings.Contains(out, `"doing the work"`) {
		t.Fatalf("json --tasks = exit %d, stderr %q, output %s", code, errOut, out)
	}

	outPath := filepath.Join(dir, "map.html")
	if code, _, errOut := captureRun(t, "build", path, "--tasks", tasksPath, "-o", outPath); code != 0 {
		t.Fatalf("build --tasks = exit %d, stderr %q", code, errOut)
	}
	page, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), `class="taskbadge"`) || !strings.Contains(string(page), `doing the work`) ||
		strings.Count(string(page), `${taskBadge(n)}`) < 2 || !strings.Contains(string(page), `${taskDetail(n)}`) ||
		strings.Contains(string(page), "__TASK_BADGE__") || strings.Contains(string(page), "__TASK_DETAIL__") || strings.Contains(string(page), "__DIAG_BADGE__") {
		t.Fatal("built page does not wire the task badge and detail placeholders")
	}
}

func TestFindCaveatsFlag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "caveats.smap")
	src := "biz a \"A\"\n  | unverified: no load test\nbiz b \"B\"\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := captureRun(t, "find", "--caveats", path)
	if code != 0 || errOut != "" {
		t.Fatalf("find --caveats = exit %d, stderr %q", code, errOut)
	}
	want := "a [biz] \"A\" " + path + ":1\n  unverified: no load test\n"
	if out != want {
		t.Fatalf("find --caveats = %q, want %q", out, want)
	}
	code, _, errOut = captureRun(t, "find", "--caveats", "word", path)
	if code != 1 || !strings.Contains(errOut, "takes no search word") {
		t.Fatalf("find --caveats with a word = exit %d, stderr %q", code, errOut)
	}
}

func TestCheckTouchedAndAcceptGatesCLI(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app/api.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "root.smap")
	initial := "core api \"API\"\n  @ app/api.go\n+ biz gate \"Gate\"\n  | open: settle input contract\n  @ app/gate.go\n"
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	// check --refs passes during planning even though app/gate.go does not exist yet on + gate.
	if code, _, errOut := captureRun(t, "check", "--refs", path); code != 0 || errOut != "" {
		t.Fatalf("check --refs with planned + ref = exit %d, stderr %q", code, errOut)
	}
	// --touched is rejected on non-check commands, and empty --touched "" passes cleanly.
	if code, _, errOut := captureRun(t, "outline", "--touched", "app/api.go", path); code != 1 || !strings.Contains(errOut, "--touched is only supported by check") {
		t.Fatalf("outline --touched = exit %d, stderr %q", code, errOut)
	}
	if code, _, errOut := captureRun(t, "check", "--touched", "", path); code != 0 || errOut != "" {
		t.Fatalf("check --touched empty = exit %d, stderr %q", code, errOut)
	}
	// Touching app/api.go warns because api is unmarked; touching app/gate.go does not warn because gate is +.
	code, _, errOut := captureRun(t, "check", "--touched", "app/api.go,app/gate.go", path)
	if code != 0 || !strings.Contains(errOut, `touched file "app/api.go" belongs to unmarked node "api"`) || strings.Contains(errOut, "app/gate.go") {
		t.Fatalf("check --touched = exit %d, stderr %q", code, errOut)
	}

	// accept refuses while + gate still has an open: caveat and missing app/gate.go.
	code, _, errOut = captureRun(t, "accept", path)
	if code != 1 || !strings.Contains(errOut, "still has an open: caveat") || !strings.Contains(errOut, "app/gate.go does not exist") {
		t.Fatalf("accept with open caveat and missing ref = exit %d, stderr %q", code, errOut)
	}

	// Once the open: caveat is resolved and app/gate.go lands, accept strips the + marker.
	ready := "core api \"API\"\n  @ app/api.go\n+ biz gate \"Gate\"\n  @ app/gate.go\n"
	if err := os.WriteFile(path, []byte(ready), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app/gate.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := captureRun(t, "accept", path)
	if code != 0 || errOut != "" || !strings.Contains(out, "removed 1 marker(s)") {
		t.Fatalf("accept when ready = exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestShowPlannedMultiShowFindRefAndImpactTasksCLI(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "root.smap")
	src := `system "Shop"
~ core ledger "Ledger" : money door
  | unverified: batch throughput
  @ app/ledger/ledger.ex:12
biz checkout "Checkout" : order entry
  @ app/orders/checkout.ex:40
+ biz refund "Refund" : new refund path
  | open: partial refund rounding
  @ app/billing/refund.ex
refund -> ledger : reverse
checkout -> ledger : post
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	tasksPath := filepath.Join(dir, "tasks.md")
	tasksSrc := "- [~] ledger: [ws-ledger] add reversal entry\n- [ ] refund: [ws-refund] implement refund service\n"
	if err := os.WriteFile(tasksPath, []byte(tasksSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. find matches @ path:line references (both filename and slash path).
	for _, q := range []string{"checkout.ex", "app/orders/checkout.ex"} {
		code, out, errOut := captureRun(t, "find", q, path)
		if code != 0 || errOut != "" || !strings.Contains(out, "checkout [biz] \"Checkout\" "+path+":5\n  @ app/orders/checkout.ex:40\n") {
			t.Fatalf("find %q = exit %d, stdout %q, stderr %q", q, code, out, errOut)
		}
	}

	// 2. impact --tasks prints file:line, refs, caveats, and tasks for each + and ~ node.
	code, out, errOut := captureRun(t, "impact", path, "--tasks", tasksPath)
	if code != 0 || errOut != "" {
		t.Fatalf("impact --tasks = exit %d, stderr %q", code, errOut)
	}
	for _, want := range []string{
		`~ ledger "Ledger" (` + path + `:2)`,
		`refs: app/ledger/ledger.ex:12`,
		`caveat: unverified: batch throughput`,
		`task: - [~] [ws-ledger] add reversal entry`,
		`+ refund "Refund" (` + path + `:7)`,
		`refs: app/billing/refund.ex`,
		`caveat: open: partial refund rounding`,
		`task: - [ ] [ws-refund] implement refund service`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("impact --tasks lacks %q:\n%s", want, out)
		}
	}

	// 3. show --planned --tasks prints the full Show blocks for all + and ~ nodes with file:line and tasks.
	code, out, errOut = captureRun(t, "show", "--planned", path, "--tasks", tasksPath)
	if code != 0 || errOut != "" {
		t.Fatalf("show --planned --tasks = exit %d, stderr %q", code, errOut)
	}
	for _, want := range []string{
		`~ [core] ledger "Ledger" (` + path + `:2)`,
		`- [~] [ws-ledger] add reversal entry`,
		`+ [biz] refund "Refund" (` + path + `:7)`,
		`- [ ] [ws-refund] implement refund service`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("show --planned --tasks lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, `[biz] checkout "Checkout"`) {
		t.Errorf("show --planned included unmarked node checkout:\n%s", out)
	}

	// 4. show accepts multiple node IDs at once (with --tasks), handles 0 planned nodes, and rejects invalid --planned combos.
	code, out, errOut = captureRun(t, "show", "ledger", "checkout", path, "--tasks", tasksPath)
	if code != 0 || errOut != "" || !strings.Contains(out, `ledger "Ledger"`) || !strings.Contains(out, `- [~] [ws-ledger] add reversal entry`) || !strings.Contains(out, `checkout "Checkout"`) {
		t.Fatalf("multi-id show = exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	noPlanPath := filepath.Join(dir, "noplan.smap")
	if err := os.WriteFile(noPlanPath, []byte("biz checkout \"Checkout\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := captureRun(t, "show", "--planned", noPlanPath); code != 0 || errOut != "" || out != "No planned (+ or ~) nodes.\n" {
		t.Fatalf("show --planned on unmarked map = exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if code, _, errOut := captureRun(t, "show", "--planned", "ledger", path); code != 1 || !strings.Contains(errOut, "show --planned takes no node id") {
		t.Fatalf("show --planned with id = exit %d, stderr %q", code, errOut)
	}
	if code, _, errOut := captureRun(t, "outline", "--planned", path); code != 1 || !strings.Contains(errOut, "--planned is only supported by show") {
		t.Fatalf("outline --planned = exit %d, stderr %q", code, errOut)
	}
}

// TestREADMECommandBlockMatchesUsage keeps the marker-delimited command block in
// README.md identical to the usage text in main.go: edit the usage constant, run the
// tests, then copy the block between the markers back into the README.
func TestREADMECommandBlockMatchesUsage(t *testing.T) {
	data, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	const begin, end = "<!-- sysmap-commands: begin -->", "<!-- sysmap-commands: end -->"
	start, endAt := strings.Index(string(data), begin), strings.Index(string(data), end)
	if start < 0 || endAt < 0 || endAt < start {
		t.Fatal("README.md lacks the sysmap-commands begin/end markers")
	}
	var block []string
	for _, line := range strings.Split(string(data)[start:endAt], "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "sysmap ") {
			block = append(block, strings.Join(strings.Fields(line), " "))
		}
	}
	var want []string
	for _, line := range strings.Split(usage, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "sysmap ") {
			want = append(want, strings.Join(strings.Fields(line), " "))
		}
	}
	if len(block) == 0 || strings.Join(block, "\n") != strings.Join(want, "\n") {
		t.Errorf("README command block drifted from the usage constant;\nusage:\n%s\nREADME:\n%s",
			strings.Join(want, "\n"), strings.Join(block, "\n"))
	}
}

func TestCommandHelpListsOnlyItsOwnFlags(t *testing.T) {
	for _, cmd := range []string{"outline", "show", "find", "check", "impact", "accept", "build", "serve", "json", "spec", "guide", "version"} {
		code, out, stderr := captureRun(t, cmd, "-h")
		if code != 0 || out == "" || stderr != "" {
			t.Fatalf("%s -h = exit %d, stdout %q, stderr %q", cmd, code, out, stderr)
		}
	}
	code, out, stderr := captureRun(t, "outline", "-h")
	if code != 0 || stderr != "" || !strings.Contains(out, "-d int") || !strings.Contains(out, "-no-convergence") || !strings.Contains(out, "-full") {
		t.Fatalf("outline help = exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	if strings.Contains(out, "-addr") || strings.Contains(out, "-caveats") || strings.Contains(out, "-strict") {
		t.Fatalf("outline help lists flags of other commands:\n%s", out)
	}
	code, out, _ = captureRun(t, "check", "-h")
	for _, want := range []string{"-refs", "-touched", "-tasks", "-json", "-strict", "-coverage", "-full"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("check help lacks %s: %q", want, out)
		}
	}
	if strings.Contains(out, "-addr") || strings.Contains(out, "-caveats") {
		t.Fatalf("check help lists flags of other commands:\n%s", out)
	}
	if code, out, _ := captureRun(t, "accept", "-h"); code != 0 || !strings.Contains(out, "(none)") {
		t.Fatalf("accept help = exit %d, stdout %q", code, out)
	}
	if code, _, stderr := captureRun(t, "outline", "-json"); code == 0 || !strings.Contains(stderr, "--json is only supported by vocab, check, impact") {
		t.Fatalf("disallowed flag = exit %d, stderr %q", code, stderr)
	}
	if code, out, stderr := captureRun(t, "-help"); code != 0 || !strings.Contains(out, "sysmap outline") || stderr != "" {
		t.Fatalf("global -help = exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	if code, _, stderr := captureRun(t, "build", "--full"); code == 0 || !strings.Contains(stderr, "outline, show, find, vocab, check, impact, spec, guide") {
		t.Fatalf("--full command list = exit %d, stderr %q", code, stderr)
	}
}

func TestCheckRefsCapsAfterTheRefs(t *testing.T) {
	dir := t.TempDir()
	codePath := filepath.Join(dir, "code.txt")
	mapPath := filepath.Join(dir, "refs.smap")
	var code, source strings.Builder
	source.WriteString("# sysmap-format: 2\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&code, "Token%02d\n", i)
		fmt.Fprintf(&source, "biz n%02d\n  @ code.txt#Token%02d\n", i, i)
	}
	for path, body := range map[string]string{codePath: code.String(), mapPath: source.String()} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	codeVal, out, stderr := captureRun(t, "check", "--refs", mapPath)
	if codeVal != 0 || stderr != "" || !strings.Contains(out, "output truncated") || !strings.HasPrefix(out, mapPath+":3:") {
		t.Fatalf("check --refs = exit %d, stderr %q:\n%s", codeVal, stderr, out)
	}
	codeVal, full, _ := captureRun(t, "check", "--refs", "--full", mapPath)
	if codeVal != 0 || strings.Contains(full, "output truncated") || strings.Count(full, " resolved to ") != 40 || !strings.Contains(full, "ok: 40 nodes") {
		t.Fatalf("check --refs --full = exit %d, %d refs:\n%s", codeVal, strings.Count(full, " resolved to "), full)
	}
	codeVal, raw, _ := captureRun(t, "check", "--refs", "--json", mapPath)
	var report struct {
		ResolvedRefs []smap.ResolvedRef `json:"resolvedRefs"`
	}
	if codeVal != 0 || json.Unmarshal([]byte(raw), &report) != nil || len(report.ResolvedRefs) != 40 || strings.Contains(raw, "output truncated") {
		t.Fatalf("check --refs --json = exit %d, %d refs", codeVal, len(report.ResolvedRefs))
	}
}

func TestSpecPrintsSections(t *testing.T) {
	code, out, stderr := captureRun(t, "spec")
	if code != 0 || stderr != "" || len([]rune(out)) > outputLimit || !strings.Contains(out, "sysmap spec <section>") {
		t.Fatalf("spec index = exit %d, %d runes, stderr %q:\n%s", code, len([]rune(out)), stderr, out)
	}
	for _, name := range []string{"example", "version", "stores", "checks", "links"} {
		if !strings.Contains(out, name) {
			t.Fatalf("spec index lacks %q:\n%s", name, out)
		}
	}
	code, out, _ = captureRun(t, "spec", "stores")
	if code != 0 || !strings.Contains(out, "stores and data access") || !strings.Contains(out, "format 2 to turn the inference off") || strings.Contains(out, "output truncated") || strings.Contains(out, "version declarations") {
		t.Fatalf("spec stores must print one complete section = exit %d:\n%s", code, out)
	}
	if code, out, _ := captureRun(t, "spec", "sto"); code != 0 || !strings.Contains(out, "stores and data access") {
		t.Fatalf("spec prefix = exit %d:\n%s", code, out)
	}
	code, out, _ = captureRun(t, "spec", "example")
	if code != 0 || !strings.Contains(out, "# sysmap-format: 2") || !strings.Contains(out, `biz checkout "Checkout"`) || strings.Contains(out, "version declarations") {
		t.Fatalf("spec example = exit %d:\n%s", code, out)
	}
	code, out, _ = captureRun(t, "spec", "--full")
	if code != 0 || !strings.Contains(out, "# sysmap-format: 2") || !strings.Contains(out, "viewer deep links") || strings.Contains(out, "output truncated") {
		t.Fatalf("spec --full = exit %d", code)
	}
	if code, _, stderr := captureRun(t, "spec", "nope"); code != 1 || !strings.Contains(stderr, "unknown spec section") {
		t.Fatalf("unknown section = exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := captureRun(t, "spec", "m"); code != 1 || !strings.Contains(stderr, "ambiguous spec section") {
		t.Fatalf("ambiguous section = exit %d, stderr %q", code, stderr)
	}
	for _, args := range [][]string{{"spec", ""}, {"spec", " "}} {
		if code, _, stderr := captureRun(t, args...); code != 1 || !strings.Contains(stderr, "unknown spec section") {
			t.Fatalf("%v = exit %d, stderr %q", args, code, stderr)
		}
	}
	if code, _, stderr := captureRun(t, "spec", "", "stores"); code != 1 || !strings.Contains(stderr, `unexpected argument "stores"`) {
		t.Fatalf("extra positional = exit %d, stderr %q", code, stderr)
	}
	if code, out, _ := captureRun(t, "spec", "--", "stores"); code != 0 || !strings.Contains(out, "stores and data access") {
		t.Fatalf("spec -- stores = exit %d:\n%s", code, out)
	}
	if code, out, _ := captureRun(t, "spec", "--full=false"); code != 0 || !strings.Contains(out, "sysmap spec <section>") || strings.Contains(out, "# sysmap-format") {
		t.Fatalf("spec --full=false = exit %d:\n%s", code, out)
	}
	if code, out, _ := captureRun(t, "guide", "--full=false"); code != 0 || !strings.Contains(out, "output truncated") {
		t.Fatalf("guide --full=false = exit %d:\n%s", code, out)
	}
	if code, _, stderr := captureRun(t, "version", "--full"); code != 1 || !strings.Contains(stderr, "spec, guide") {
		t.Fatalf("version --full = exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := captureRun(t, "spec", "--json"); code != 1 || !strings.Contains(stderr, "--json is only supported by vocab, check, impact") {
		t.Fatalf("spec --json = exit %d, stderr %q", code, stderr)
	}
}

func TestHumanOutputStopsAtTheLimitUntilFull(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.smap")
	var source strings.Builder
	source.WriteString("# sysmap-format: 2\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&source, "biz n%02d \"Node %02d\" : description of node %d\n", i, i, i)
	}
	if err := os.WriteFile(path, []byte(source.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := captureRun(t, "outline", path)
	if code != 0 || stderr != "" || !strings.Contains(out, "output truncated") || !strings.Contains(out, "--full") || !strings.Contains(out, "subagent") {
		t.Fatalf("outline without --full = exit %d, stderr %q:\n%s", code, stderr, out)
	}
	if len([]rune(out)) > outputLimit+200 {
		t.Fatalf("outline without --full printed %d runes", len([]rune(out)))
	}
	if shown := strings.SplitN(out, "\n[sysmap: output truncated", 2)[0]; len([]rune(shown)) < 900 {
		t.Fatalf("outline cut at only %d runes", len([]rune(shown)))
	}
	code, full, _ := captureRun(t, "outline", path, "--full")
	if code != 0 || strings.Contains(full, "output truncated") || len(full) <= len(out) {
		t.Fatalf("outline --full = exit %d, %d bytes", code, len(full))
	}
	wide := filepath.Join(dir, "wide.smap")
	var wideSource strings.Builder
	wideSource.WriteString("# sysmap-format: 2\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&wideSource, "biz n%02d \"节点 %02d\" : 这是第 %d 个节点的说明，用来测试多字节截断边界\n", i, i, i)
	}
	if err := os.WriteFile(wide, []byte(wideSource.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ = captureRun(t, "outline", wide)
	shown := strings.SplitN(out, "\n[sysmap: output truncated", 2)[0]
	if code != 0 || !utf8.ValidString(out) || !strings.Contains(out, "output truncated") || len([]rune(shown)) < 900 {
		t.Fatalf("multibyte truncation = exit %d, %d shown runes, valid UTF-8 %v:\n%s", code, len([]rune(shown)), utf8.ValidString(out), out)
	}
	for _, args := range [][]string{{"json", path}, {"check", "--json", path}, {"impact", "--json", "n00", path}} {
		code, raw, _ := captureRun(t, args...)
		var parsed any
		if code != 0 || json.Unmarshal([]byte(raw), &parsed) != nil || strings.Contains(raw, "output truncated") {
			t.Fatalf("%v must stay complete JSON: exit %d, %d bytes", args, code, len(raw))
		}
		if args[0] == "json" && len(raw) <= outputLimit {
			t.Fatalf("%v printed only %d bytes; expected the test to exceed the limit", args, len(raw))
		}
	}
	code, out, _ = captureRun(t, "guide")
	if code != 0 || !strings.Contains(out, "output truncated") {
		t.Fatalf("guide without --full = exit %d:\n%s", code, out)
	}
	code, out, _ = captureRun(t, "guide", "--full")
	if code != 0 || !strings.Contains(out, "Sysmap agent workflow") || !strings.Contains(out, "6. Before updating") || strings.Contains(out, "output truncated") {
		t.Fatalf("guide --full = exit %d", code)
	}
}
