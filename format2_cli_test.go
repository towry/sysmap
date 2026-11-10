package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/towry/sysmap/internal/smap"
)

func TestImpactWhatIfAndFindMiss(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "map.smap")
	source := "# sysmap-format: 2\nbiz a\n+ biz b\n- biz old\nbiz caller\ncaller -> a\n"
	if err := os.WriteFile(file, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := captureRun(t, "impact", "a", "b", "old", file, "--json")
	var imp smap.Impact
	if err := json.Unmarshal([]byte(out), &imp); err != nil || code != 0 || len(imp.Items) != 3 || imp.Items[0].Mark != "~" || imp.Items[1].Mark != "+" || imp.Items[2].Mark != "-" {
		t.Fatalf("what-if: %d %s %s %v", code, out, stderr, err)
	}
	data, _ := os.ReadFile(file)
	if string(data) != source {
		t.Fatal("what-if wrote map")
	}
	if code, _, stderr := captureRun(t, "impact", "missing", file); code == 0 || !strings.Contains(stderr, "unknown node") {
		t.Fatalf("unknown what-if: %d %s", code, stderr)
	}
	if code, out, stderr := captureRun(t, "find", "nonexistent", file); code != 0 || out != "" || !strings.Contains(stderr, `no match for "nonexistent"`) {
		t.Fatalf("find miss: %d %q %q", code, out, stderr)
	}
	if code, out, stderr := captureRun(t, "find", "--caveats", file); code != 0 || out != "" || stderr != "" {
		t.Fatalf("empty caveats: %d %q %q", code, out, stderr)
	}
}

func TestStrictAnchorsReportMatchesWithoutDiagnostics(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "code.txt"), []byte("Unique\nUnique\n"), 0600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "root.smap")
	if err := os.WriteFile(file, []byte("# sysmap-format: 2\nbiz a\n  @ code.txt#Unique\n"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := captureRun(t, "check", "--strict", "--json", "--refs", file)
	var report struct {
		OK           bool
		Diagnostics  []smap.Diag
		ResolvedRefs []smap.ResolvedRef
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil || code != 0 || !report.OK || len(report.Diagnostics) != 0 || len(report.ResolvedRefs) != 1 || len(report.ResolvedRefs[0].Lines) != 2 {
		t.Fatalf("strict successful anchors: %d %s %s %v", code, out, stderr, err)
	}
}

func TestAcceptReportsOnlyWrittenFiles(t *testing.T) {
	for _, tc := range []struct {
		name, root, child, want string
	}{
		{"detach", "- biz plugin\n  mount child.smap\n", "+ biz inner\n", "removed 1 marker(s) in ROOT\n"},
		{"tab detach", "-\tbiz plugin\n  mount child.smap\n", "+ biz inner\n", "removed 1 marker(s) in ROOT\n"},
		{"edge removal", "biz plugin\n  mount child.smap\nbiz a\nbiz b\n- a -> b\n", "biz inner\n", "removed 1 marker(s) in ROOT\n"},
		{"child only", "biz plugin\n  mount child.smap\n", "+ biz inner\n", "removed 1 marker(s) in CHILD\n"},
		{"both", "~ biz plugin\n  mount child.smap\n", "+ biz inner\n", "removed 2 marker(s) in 2 files\n"},
		{"no change", "biz plugin\n  mount child.smap\n", "biz inner\n", "removed 0 marker(s) in 0 files\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			root, child := filepath.Join(dir, "root.smap"), filepath.Join(dir, "child.smap")
			for file, source := range map[string]string{root: tc.root, child: tc.child} {
				if err := os.WriteFile(file, []byte("# sysmap-format: 2\n"+source), 0600); err != nil {
					t.Fatal(err)
				}
			}
			code, out, stderr := captureRun(t, "accept", root)
			want := strings.NewReplacer("ROOT", root, "CHILD", child).Replace(tc.want)
			if code != 0 || out != want {
				t.Fatalf("accept summary: %d %q %s, want %q", code, out, stderr, want)
			}
		})
	}
}
