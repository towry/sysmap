package smap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSpecSectionsCoverTheWholeSpec keeps the section list and the headings in
// Spec from drifting: the worked example plus every declared section must
// reproduce Spec word for word, and the index must name each section.
func TestSpecSectionsCoverTheWholeSpec(t *testing.T) {
	sections := SpecSections()
	if len(sections) != len(specSectionTitles)+1 || sections[0].Name != "example" {
		t.Fatalf("got %d sections, first %q; want example plus %d headings", len(sections), sections[0].Name, len(specSectionTitles))
	}
	var joined strings.Builder
	for _, section := range sections {
		if !strings.Contains(SpecIndex, section.Name) {
			t.Errorf("SpecIndex lacks %q", section.Name)
		}
		if _, err := SpecSectionBody(section.Name); err != nil {
			t.Errorf("SpecSectionBody(%q) = %v", section.Name, err)
		}
		joined.WriteString(section.Body)
	}
	for i, section := range sections[1:] {
		title := specSectionTitles[i]
		if section.Name != title.name {
			t.Fatalf("section %d = %q, want %q", i, section.Name, title.name)
		}
		if !strings.HasPrefix(section.Body, title.title+"\n") {
			t.Fatalf("section %q does not start with %q", section.Name, title.title)
		}
	}
	got := strings.Join(strings.Fields(joined.String()), " ")
	want := strings.Join(strings.Fields(Spec), " ")
	if got != want {
		t.Fatal("section bodies do not reproduce Spec exactly (gap, overlap, or reordering)")
	}
}

func TestSpecSectionBodyMatchesPrefixes(t *testing.T) {
	for _, name := range []string{"example", "stores", "sto", "STORES", "mount", "vocab", "voc"} {
		if body, err := SpecSectionBody(name); err != nil || body == "" {
			t.Errorf("SpecSectionBody(%q) = %q, %v", name, body, err)
		}
	}
	if _, err := SpecSectionBody("m"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("ambiguous prefix = %v", err)
	}
	if _, err := SpecSectionBody("nope"); err == nil || !strings.Contains(err.Error(), "unknown spec section") {
		t.Errorf("unknown section = %v", err)
	}
}

func TestGuideVocabularyEntryFitsDefaultOutput(t *testing.T) {
	visible := []rune(Guide)
	if len(visible) > 1000 {
		visible = visible[:1000]
	}
	for _, trigger := range []string{
		"sysmap version", "vocab -h", "sysmap vocab sales.cancel_order",
		"sysmap vocab --find 撤单 --context sales", "exact context.term ID",
		"Stop when", "only as needed", "do not preload the sidecar",
		"same core/page and fields", "No match is not business absence",
		"not copied definitions",
	} {
		if !strings.Contains(string(visible), trigger) {
			t.Errorf("default guide must expose %q before the 1000-rune cap", trigger)
		}
	}
}

func TestSpecVocabularyExampleLoadsAndAnswers(t *testing.T) {
	body, err := SpecSectionBody("vocab")
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the actual fictional schema printed by spec, not a duplicate fixture.
	_, source, ok := strings.Cut(body, "Fictional minimal source for sales.json:\n")
	if !ok {
		t.Fatal("missing vocabulary example")
	}
	source, _, ok = strings.Cut(source, "\n  Context requires")
	if !ok {
		t.Fatal("missing example end")
	}
	dir := t.TempDir()
	for name, data := range map[string]string{
		"sales.json": source,
		"shop.smap":  "# sysmap-format: 3\nvocab \"sales.json\"\nbiz checkout \"Checkout\"\n  | terms: sales.cancel_order\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	_, m, diags, err := Load(filepath.Join(dir, "shop.smap"))
	if err != nil || HasErrors(diags) {
		t.Fatalf("spec example: %v, %v", err, diags)
	}
	for _, query := range []VocabQuery{
		{Find: "撤单", Context: "sales"},
		{Selector: "sales.cancel_order"},
		{Selector: "sales.cancel_order", Part: "nodes"},
	} {
		result := m.Vocab(query)
		if result.Code != 0 {
			t.Fatalf("guide query %+v: %+v", query, result)
		}
		want := "sales.cancel_order"
		if query.Selector != "" && query.Part == "" {
			want = "取消不代表退款完成。"
		}
		if query.Part == "nodes" {
			want = "checkout"
		}
		if !strings.Contains(result.Output, want) {
			t.Fatalf("query %+v lacks %q: %+v", query, want, result)
		}
	}
}
