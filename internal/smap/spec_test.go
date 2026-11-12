package smap

import (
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
	for _, name := range []string{"example", "stores", "sto", "STORES", "mount"} {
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
