package smap

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// All domain data here is fictional and independent of any real project map.
const vocabularyFixture = `{
  "schema": 1,
  "context": {
    "id": "shop",
    "language": "zh-CN",
    "names": {"zh-cn": "商店", "en": "Shop"},
    "description": "购买与退回，不涉及运输。"
  },
  "terms": [{
    "id": "return",
    "names": {"zh-cn": "退回", "en": "Return"},
    "aliases": {"zh-CN": ["退货"], "en": ["Send back"]},
    "definition": "将已购买的物品交还。",
    "exclusions": ["交还不代表退款完成。"],
    "distinctions": [{"term": "shop.refund", "note": "退款处理款项。"}],
    "examples": ["物品已退回，款项仍处理中。"],
    "refs": ["src/shop.go#Return"],
    "caveats": ["unverified: 尚未核对客服场景", "open: 待确认特殊物品"]
  }, {
    "id": "refund",
    "names": {"zh-CN": "退款", "en": "Refund"},
    "definition": "退还款项。"
  }]
}
`

func vocabularyWrite(t *testing.T, root, name, text string) string {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func vocabularyLoad(t *testing.T, file string) (string, *Model) {
	t.Helper()
	src, m, diags, err := Load(file)
	if err != nil || HasErrors(diags) {
		t.Fatalf("Load: err=%v diags=%+v", err, diags)
	}
	return src, m
}

func TestVocabularyLoadNamesLocationsAndReferences(t *testing.T) {
	for _, language := range []string{"zh-CN", "EN"} {
		t.Run(language, func(t *testing.T) {
			root := t.TempDir()
			text := strings.Replace(vocabularyFixture, `"language": "zh-CN"`, `"language": "`+language+`"`, 1)
			vocab := vocabularyWrite(t, root, "domain/shop.json", text)
			vocabularyWrite(t, root, "src/shop.go", "package shop\nfunc Return() {}\n")
			file := vocabularyWrite(t, root, "system.smap", "# sysmap-format: 3\nsystem \"Shop\"\nvocab \"domain/shop.json\"\ncore checkout\n  | terms: shop.return, shop.refund\n  | terms: shop.return\n  @ src\n")
			src, m := vocabularyLoad(t, file)
			if len(m.Vocabulary) != 1 || !reflect.DeepEqual(m.Files, []string{file}) || !strings.Contains(src, text) {
				t.Fatalf("inputs/model: %+v", m)
			}
			v := m.Vocabulary[0]
			if v.File != vocab || v.MapFile != file || v.Context.Language != language || v.Terms[0].Names["en"] != "Return" {
				t.Fatalf("vocabulary: %+v", v)
			}
			if got := m.Nodes["checkout"].Terms; len(got) != 2 || got[0].Line != 5 || got[1].Line != 5 {
				t.Fatalf("merged refs: %+v", got)
			}
			term := v.Terms[0]
			if !reflect.DeepEqual(term.Nodes, []string{"checkout"}) || term.Line != 9 || term.Lines["refs[0]"] != 17 || v.Lines["terms[0].refs[0]"] != 17 {
				t.Fatalf("term/positions: %+v / %+v", term, v.Lines)
			}
			if diags := m.Check(); HasErrors(diags) {
				t.Fatalf("Check: %+v", diags)
			}
			diags, anchors := m.CheckReferences()
			if HasErrors(diags) || len(anchors) != 1 || anchors[0].File != vocab || anchors[0].Line != 17 || !reflect.DeepEqual(anchors[0].Lines, []int{2}) {
				t.Fatalf("refs: %+v / %+v", diags, anchors)
			}
			// The term's exact-file evidence must not outrank the node's directory ownership.
			touched := m.CheckTouched([]string{"src/shop.go"})
			if len(touched) != 1 || !strings.Contains(touched[0].Msg, `unmarked node "checkout"`) || touched[0].File != file {
				t.Fatalf("ownership stolen: %+v", touched)
			}
		})
	}
}

func TestVocabularyStrictSourceDiagnostics(t *testing.T) {
	tests := []struct {
		name, source, address string
		line                  int
	}{
		{"unknown", strings.Replace(vocabularyFixture, `"definition":`, `"summary":`, 1), "terms[0].summary", 13},
		{"derived nodes", strings.Replace(vocabularyFixture, `"definition":`, `"nodes": [], "definition":`, 1), "terms[0].nodes", 13},
		{"duplicate", strings.Replace(vocabularyFixture, `"schema": 1,`, "\"schema\": 1,\n  \"schema\": 1,", 1), "schema", 3},
		{"language duplicate", strings.Replace(vocabularyFixture, `"zh-cn": "商店"`, `"zh-cn": "商店", "ZH-CN": "店铺"`, 1), "context.names.ZH-CN", 6},
		{"alias language duplicate", strings.Replace(vocabularyFixture, `"zh-CN": ["退货"]`, `"zh-CN": ["退货"], "ZH-cn": ["退物"]`, 1), "terms[0].aliases.ZH-cn", 12},
		{"null root", "null", "object", 1},
		{"null context", strings.Replace(vocabularyFixture, `"context": {`, `"context": null, "extra": {`, 1), "context", 3},
		{"null array", strings.Replace(vocabularyFixture, `"examples": ["物品已退回，款项仍处理中。"]`, `"examples": null`, 1), "terms[0].examples", 16},
		{"null element", strings.Replace(vocabularyFixture, `"examples": ["物品已退回，款项仍处理中。"]`, `"examples": [null]`, 1), "terms[0].examples[0]", 16},
		{"null term", `{"schema":1,"context":{"id":"shop","language":"en","names":{"en":"Shop"},"description":"Scope"},"terms":[null]}`, "terms[0]", 1},
		{"wrong type", strings.Replace(vocabularyFixture, `"definition": "将已购买的物品交还。"`, `"definition": 1`, 1), "terms[0].definition", 13},
		{"empty string", strings.Replace(vocabularyFixture, `"definition": "将已购买的物品交还。"`, `"definition": "  "`, 1), "terms[0].definition", 13},
		{"missing field", strings.Replace(vocabularyFixture, `"definition": "将已购买的物品交还。",`, "", 1), "missing required field definition", 9},
		{"schema", strings.Replace(vocabularyFixture, `"schema": 1`, `"schema": 2`, 1), "schema", 2},
		{"context id", strings.Replace(vocabularyFixture, `"id": "shop"`, `"id": "shop.sub"`, 1), "context.id", 4},
		{"term id", strings.Replace(vocabularyFixture, `"id": "return"`, `"id": "return.item"`, 1), "terms[0].id", 10},
		{"duplicate term", strings.Replace(vocabularyFixture, `"id": "refund"`, `"id": "return"`, 1), "duplicate term ID", 20},
		{"authority name", strings.Replace(vocabularyFixture, `"zh-cn": "退回", `, "", 1), "terms[0].names", 11},
		{"context authority name", strings.Replace(vocabularyFixture, `"zh-cn": "商店", `, "", 1), "context.names", 6},
		{"distinction id", strings.Replace(vocabularyFixture, `"term": "shop.refund"`, `"term": "refund"`, 1), "terms[0].distinctions[0].term", 15},
		{"distinction target", strings.Replace(vocabularyFixture, `"term": "shop.refund"`, `"term": "shop.missing"`, 1), "unknown term", 15},
		{"caveat", strings.Replace(vocabularyFixture, `unverified: 尚未核对客服场景`, `anything: 未知`, 1), "terms[0].caveats[0]", 18},
		{"trailing", vocabularyFixture + "{}", "trailing JSON value", 25},
		{"multiline trailing", vocabularyFixture + "{\n}", "trailing JSON value", 25},
		{"syntax", strings.Replace(vocabularyFixture, `"schema": 1`, `"schema": !`, 1), "invalid character", 2},
		{"syntax after Chinese", strings.Replace(vocabularyFixture, `"definition": "将已购买的物品交还。"`, `"definition": !`, 1), "terms[0].definition", 13},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			vocab := vocabularyWrite(t, root, "shop.json", tt.source)
			file := vocabularyWrite(t, root, "system.smap", "# sysmap-format: 3\nvocab \"shop.json\"\ncore checkout\n")
			_, _, diags, err := Load(file)
			if err != nil {
				t.Fatalf("sidecar must use diagnostics, not Go error: %v", err)
			}
			for _, d := range diags {
				if d.Level == "error" && d.File == vocab && d.Line == tt.line && strings.Contains(d.Msg, tt.address) {
					return
				}
			}
			t.Fatalf("want %s:%d %q, got %+v", vocab, tt.line, tt.address, diags)
		})
	}
}

func TestVocabularyMountIdentityAndCollision(t *testing.T) {
	root := t.TempDir()
	vocabularyWrite(t, root, "shop.json", vocabularyFixture)
	child := vocabularyWrite(t, root, "child.smap", "# sysmap-format: 3\nvocab \"shop.json\"\ncore local\n  | terms: shop.return\n")
	vocabularyLoad(t, child) // No system header, and independently checkable.
	file := vocabularyWrite(t, root, "system.smap", "# sysmap-format: 3\ncore first\n  mount child.smap\ncore second\n  mount child.smap\n")
	src, m := vocabularyLoad(t, file)
	if len(m.Vocabulary) != 1 || strings.Count(src, "# vocabulary:") != 1 || !reflect.DeepEqual(m.Vocabulary[0].Terms[0].Nodes, []string{"first.local", "second.local"}) {
		t.Fatalf("shared identity: %+v", m.Vocabulary)
	}
	if len(m.Files) != 2 {
		t.Fatalf("sidecar leaked to map files: %v", m.Files)
	}
	if err := os.Symlink(filepath.Join(root, "shop.json"), filepath.Join(root, "alias.json")); err != nil {
		t.Fatal(err)
	}
	vocabularyWrite(t, root, "child.smap", "# sysmap-format: 3\nvocab \"shop.json\"\nvocab \"alias.json\"\ncore local\n  | terms: shop.return\n")
	_, m = vocabularyLoad(t, file)
	if len(m.Vocabulary) != 1 {
		t.Fatal("canonical alias was not deduplicated")
	}
	vocabularyWrite(t, root, "other.json", vocabularyFixture)
	vocabularyWrite(t, root, "child.smap", "# sysmap-format: 3\nvocab \"shop.json\"\nvocab \"other.json\"\ncore local\n")
	_, _, diags, err := Load(file)
	if err != nil || !HasErrors(diags) || !strings.Contains(fmt.Sprint(diags), "conflicts with different source") {
		t.Fatalf("collision: %v %+v", err, diags)
	}
}

func TestVocabularySafeResolutionAndMissingFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	vocabularyWrite(t, root, "shop.json", vocabularyFixture)
	file := vocabularyWrite(t, root, "maps/system.smap", "# sysmap-format: 3\nvocab \"shop.json\"\ncore checkout\n")
	_, m := vocabularyLoad(t, file)
	if m.Vocabulary[0].File != filepath.Join(root, "shop.json") {
		t.Fatal("repository fallback not used")
	}
	localText := strings.Replace(vocabularyFixture, `"id": "shop"`, `"id": "local"`, 1)
	localText = strings.ReplaceAll(localText, "shop.refund", "local.refund")
	vocabularyWrite(t, root, "maps/shop.json", localText)
	_, m = vocabularyLoad(t, file)
	if m.Vocabulary[0].Context.ID != "local" {
		t.Fatal("map-relative source must win")
	}
	outside := vocabularyWrite(t, t.TempDir(), "outside.json", vocabularyFixture)
	if err := os.Symlink(outside, filepath.Join(root, "escape.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "directory.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"escape.json", "../escape.json", "../../outside.json", outside, "https://example.test/shop.json", "missing.json", "directory.json"} {
		t.Run(ref, func(t *testing.T) {
			vocabularyWrite(t, root, "maps/system.smap", "# sysmap-format: 3\nvocab \""+ref+"\"\ncore checkout\n")
			_, _, diags, err := Load(file)
			if err != nil || !HasErrors(diags) {
				t.Fatalf("unsafe/missing source accepted: %v %+v", err, diags)
			}
			if diags[0].File == "" || diags[0].Line < 1 || !strings.Contains(diags[0].Msg, "vocabulary") {
				t.Fatalf("lost sidecar source: %+v", diags)
			}
		})
	}
}

func TestVocabularyTermsRemovedBindAndAccept(t *testing.T) {
	root := t.TempDir()
	vocab := vocabularyWrite(t, root, "shop.json", vocabularyFixture)
	vocabularyWrite(t, root, "src/shop.go", "package shop\nfunc Return() {}\n")
	file := vocabularyWrite(t, root, "system.smap", "# sysmap-format: 3\nvocab \"shop.json\"\n~ core checkout\n  | terms: shop.return\n- core obsolete\n  | terms: shop.missing\n  core descendant\n    | terms: shop.missing\n")
	_, m := vocabularyLoad(t, file)
	if HasErrors(m.Check()) {
		t.Fatalf("removed refs checked: %+v", m.Check())
	}
	markers, written, err := AcceptFiles(m.Files)
	if err != nil || markers != 2 || !reflect.DeepEqual(written, []string{file}) {
		t.Fatalf("accept: %d %v %v", markers, written, err)
	}
	bytes, err := os.ReadFile(vocab)
	if err != nil || string(bytes) != vocabularyFixture {
		t.Fatal("accept changed JSON bytes")
	}
	_, m = vocabularyLoad(t, file)
	if len(m.Nodes) != 1 || len(m.Nodes["checkout"].Terms) != 1 {
		t.Fatalf("accept terms metadata: %+v", m.Nodes)
	}
	vocabularyWrite(t, root, "system.smap", "# sysmap-format: 3\nvocab \"shop.json\"\ncore checkout\n  | terms: shop.missing\n")
	_, _, diags, err := Load(file)
	if err != nil || !HasErrors(diags) || diags[0].Line != 4 {
		t.Fatalf("dangling node term: %v %+v", err, diags)
	}
	vocabularyWrite(t, root, "child.smap", "# sysmap-format: 3\nvocab \"shop.json\"\next stub\n  | terms: shop.missing\ncore local\n  | terms: shop.return\n")
	vocabularyWrite(t, root, "system.smap", "# sysmap-format: 3\ncore target\ncore module\n  mount child.smap\n  bind stub = target\n")
	_, m = vocabularyLoad(t, file)
	if !reflect.DeepEqual(m.Vocabulary[0].Terms[0].Nodes, []string{"module.local"}) {
		t.Fatalf("bound stub survived: %+v", m.Vocabulary[0].Terms[0].Nodes)
	}
}

func TestVocabularyReferenceErrorsAndTouchedIsolation(t *testing.T) {
	root := t.TempDir()
	vocabularyWrite(t, root, "src/shop.go", "package shop\nfunc Return() {}\n")
	outside := vocabularyWrite(t, t.TempDir(), "outside.go", "package outside\n")
	if err := os.Symlink(outside, filepath.Join(root, "escape.go")); err != nil {
		t.Fatal(err)
	}
	file := vocabularyWrite(t, root, "system.smap", "# sysmap-format: 3\nvocab \"domain/shop.json\"\ncore checkout\n")
	for _, ref := range []string{"src/shop.go#Return", "src/shop.go:2", "src/shop.go#Missing", "src/shop.go:3", "missing.go", "escape.go", "../escape.go", "/absolute.go", "https://example.test/a.go", "missing.mmd"} {
		t.Run(ref, func(t *testing.T) {
			text := strings.Replace(vocabularyFixture, "src/shop.go#Return", ref, 1)
			vocab := vocabularyWrite(t, root, "domain/shop.json", text)
			_, m := vocabularyLoad(t, file)
			diags, _ := m.CheckReferences()
			valid := ref == "src/shop.go#Return" || ref == "src/shop.go:2"
			if HasErrors(diags) == valid {
				t.Fatalf("refs: %+v", diags)
			}
			if !valid && (diags[0].File != vocab || diags[0].Line != 17 || !strings.Contains(diags[0].Msg, "terms[0]")) {
				t.Fatalf("ref locations: %+v", diags)
			}
			if coverage := m.CheckCoverage([]string{"src/shop.go"}); len(coverage) != 1 || !strings.Contains(coverage[0].Msg, "not covered") {
				t.Fatalf("term owns code: %+v", coverage)
			}
		})
	}
}

func TestVocabularyOnlyExplicitRegistrationsAndEmptyTerms(t *testing.T) {
	root := t.TempDir()
	vocabularyWrite(t, root, "unregistered.json", "invalid JSON must not be read")
	text := "# sysmap-format: 3\ncore checkout\n"
	file := vocabularyWrite(t, root, "system.smap", text)
	src, m := vocabularyLoad(t, file)
	if src != text || len(m.Vocabulary) != 0 {
		t.Fatal("unregistered JSON affected the model/hash")
	}
	vocabularyWrite(t, root, "empty.json", `{"schema":1,"context":{"id":"shop","language":"en","names":{"en":"Shop"},"description":"Scope"},"terms":[]}`)
	vocabularyWrite(t, root, "system.smap", "# sysmap-format: 3\nvocab \"empty.json\"\ncore checkout\n")
	_, m = vocabularyLoad(t, file)
	if len(m.Vocabulary) != 1 || len(m.Vocabulary[0].Terms) != 0 {
		t.Fatal("empty vocabulary rejected")
	}
}

func TestVocabularyTruncatedInputDiagnostics(t *testing.T) {
	root := t.TempDir()
	file := vocabularyWrite(t, root, "system.smap", "# sysmap-format: 3\nvocab \"shop.json\"\ncore checkout\n")
	// Interrupt every syntax token, including after multibyte prose. Malformed
	// sidecars must remain diagnostics, never panic or bypass last-good handling.
	for i, r := range vocabularyFixture {
		if !strings.ContainsRune("{}[],:\"\n", r) {
			continue
		}
		if json.Valid([]byte(vocabularyFixture[:i])) {
			continue
		} // Removing final whitespace is valid.
		vocab := vocabularyWrite(t, root, "shop.json", vocabularyFixture[:i])
		_, _, diags, err := Load(file)
		if err != nil || !HasErrors(diags) || diags[0].File != vocab || diags[0].Line < 1 {
			t.Fatalf("truncated at %d: %v %+v", i, err, diags)
		}
	}
}

func TestVocabularyNodeIDDoesNotBecomeRegistration(t *testing.T) {
	for _, format := range []string{"", "1", "2", "3"} {
		t.Run("format="+format, func(t *testing.T) {
			root := t.TempDir()
			header := ""
			if format != "" {
				header = "# sysmap-format: " + format + "\n"
			}
			source := header + "core vocab\ncore records\nvocab -> records : ordinary\nvocab ~> records : asynchronous\n"
			if format == "2" || format == "3" {
				source += "+ vocab -> records : planned\n- vocab ~> records : removed\n"
			}
			source += "flow lookup\n  vocab -> records : lookup\n  vocab ~> records : notification\n"
			file := vocabularyWrite(t, root, "system.smap", source)
			_, m := vocabularyLoad(t, file)
			wantEdges := 2
			if format == "2" || format == "3" {
				wantEdges = 4
			}
			if len(m.Edges) != wantEdges || len(m.VocabDeclarations) != 0 || len(m.Flows) != 1 || len(m.Flows[0].Steps) != 2 {
				t.Fatalf("vocab node misclassified: edges=%+v declarations=%+v flows=%+v", m.Edges, m.VocabDeclarations, m.Flows)
			}
			if m.Edges[0].From != "vocab" || m.Edges[1].From != "vocab" || !m.Edges[1].Async || m.Flows[0].Steps[0].From != "vocab" || !m.Flows[0].Steps[1].Async {
				t.Fatal("vocab edge/step semantics changed")
			}
			if wantEdges == 4 && (m.Edges[2].Mark != "+" || m.Edges[3].Mark != "-") {
				t.Fatal("vocab edge plan marks lost")
			}
		})
	}
	for _, source := range []string{"vocab shop.json", "vocab \"\"", `vocab "a\b.json"`} {
		_, diags := Parse("# sysmap-format: 3\n" + source + "\n")
		if len(diags) != 1 || diags[0].Line != 2 || !strings.Contains(diags[0].Msg, "double-quoted path") {
			t.Fatalf("malformed registration lost its diagnostic: %q %+v", source, diags)
		}
	}
}

func TestVocabularyFormatCompatibilityAndGrammar(t *testing.T) {
	for _, format := range []string{"", "1", "2"} {
		header := ""
		if format != "" {
			header = "# sysmap-format: " + format + "\n"
		}
		m, diags := Parse(header + "core checkout\n  | terms: ordinary prose, not an ID\n")
		if HasErrors(diags) || len(m.Nodes["checkout"].Terms) != 0 || len(m.Nodes["checkout"].Detail) != 1 {
			t.Fatalf("legacy terms changed: %s %+v", format, diags)
		}
		_, diags = Parse(header + "vocab \"shop.json\"\n")
		if !HasErrors(diags) {
			t.Fatalf("format %q accepted vocab", format)
		}
	}
	_, diags := Parse("# sysmap-format: 3\ncore checkout\n  | terms: shop.return shop.refund\n")
	if len(diags) != 1 || diags[0].Line != 3 || !strings.Contains(diags[0].Msg, "comma-separated") || !strings.Contains(diags[0].Msg, "repeat terms:") {
		t.Fatalf("space-separated terms need actionable recovery: %+v", diags)
	}
	for _, source := range []string{
		"vocab shop.json", "vocab \"\"", `vocab "a\b.json"`,
		"core checkout\n  vocab \"shop.json\"", "vocab \"shop.json\"\nsystem \"Shop\"",
		"core a\ncore b\na -> b\n  | terms: shop.return", "flow f\n  | terms: shop.return",
		"flow f\nvocab \"shop.json\"", "core a\n  | terms: shop.return,", "core a\n  | terms: wrong",
	} {
		if _, diags := Parse("# sysmap-format: 3\n" + source + "\n"); !HasErrors(diags) {
			t.Fatalf("accepted invalid grammar: %q", source)
		}
	}
	root := t.TempDir()
	for _, pair := range [][2]string{{"", "1"}, {"1", ""}, {"2", "2"}, {"3", "3"}, {"3", "2"}, {"2", "3"}, {"3", ""}} {
		header := func(format string) string {
			if format == "" {
				return ""
			}
			return "# sysmap-format: " + format + "\n"
		}
		vocabularyWrite(t, root, "child.smap", header(pair[1])+"core local\n")
		file := vocabularyWrite(t, root, "system.smap", header(pair[0])+"core module\n  mount child.smap\n")
		_, _, diags, err := Load(file)
		compatible := pair[0] == pair[1] || (pair[0] == "" && pair[1] == "1") || (pair[0] == "1" && pair[1] == "")
		if err != nil || HasErrors(diags) == compatible {
			t.Fatalf("formats %v: %v %+v", pair, err, diags)
		}
	}
	// Format 3 inherits planned edges, removal, flow metadata and access semantics.
	m, diags := Parse("# sysmap-format: 3\ncore a\n- core gone\ncore b\n+ a -> b\n  | access: read\nflow f\n  | open: explanation\n  @ src\n  a -> b\n")
	if HasErrors(diags) || len(m.Edges) != 1 || m.Edges[0].Mark != "+" || len(m.Flows[0].Refs) != 1 || m.Nodes["gone"].Mark != "-" {
		t.Fatalf("format3 inheritance: %+v", diags)
	}
}

func TestVocabularyHashAcceptAndServeLastGood(t *testing.T) {
	root := t.TempDir()
	vocab := vocabularyWrite(t, root, "shop.json", vocabularyFixture)
	file := vocabularyWrite(t, root, "system.smap", "# sysmap-format: 3\nvocab \"shop.json\"\ncore checkout\n  | terms: shop.return\n")
	src, m := vocabularyLoad(t, file)
	var original map[string]any
	if err := json.Unmarshal(m.JSON(src, nil), &original); err != nil {
		t.Fatal(err)
	}
	handler := serveHandler(file, "")
	get := func() (int, map[string]any) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/data.json", nil))
		body := map[string]any{}
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code, body
	}
	if code, body := get(); code != 200 || body["version"] != original["version"] {
		t.Fatalf("initial serve: %d %+v", code, body)
	}
	changed := strings.Replace(vocabularyFixture, "将已购买的物品交还。", "交还已购买物品，但不改变款项状态。", 1)
	vocabularyWrite(t, root, "shop.json", changed)
	src2, _ := vocabularyLoad(t, file)
	if src == src2 {
		t.Fatal("sidecar bytes missing from hash input")
	}
	code, good := get()
	if code != 200 || good["version"] == original["version"] {
		t.Fatalf("sidecar did not change version: %d %+v", code, good)
	}
	vocabularyWrite(t, root, "shop.json", "{invalid")
	vocabularyWrite(t, root, "system.smap", "# sysmap-format: 3\nsystem \"Broken new map\"\nvocab \"shop.json\"\ncore new_node\n")
	code, stale := get()
	if code != 200 || stale["version"] != good["version"] || stale["title"] != good["title"] || !strings.Contains(fmt.Sprint(stale["diags"]), vocab) {
		t.Fatalf("not whole last-good snapshot: %d %+v", code, stale)
	}
	if err := os.Remove(vocab); err != nil {
		t.Fatal(err)
	}
	code, stale = get()
	if code != 200 || stale["version"] != good["version"] {
		t.Fatalf("missing sidecar bypassed last-good: %d %+v", code, stale)
	}
	first := httptest.NewRecorder()
	serveHandler(file, "").ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/data.json", nil))
	if first.Code != 500 || !strings.Contains(first.Body.String(), "no earlier good version") {
		t.Fatalf("bad first snapshot: %d %s", first.Code, first.Body.String())
	}
	vocabularyWrite(t, root, "shop.json", changed)
	code, repaired := get()
	if code != 200 || repaired["version"] == good["version"] || repaired["title"] != "Broken new map" {
		t.Fatalf("repair failed: %d %+v", code, repaired)
	}
}
