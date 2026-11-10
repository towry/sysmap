package smap

import (
	"strings"
	"testing"
)

func TestReservedDetailTyposWarnWithoutChangingSemantics(t *testing.T) {
	src := `ext vendor
  | Gateway: gw
  | unverified : pricing rule
  | Open: who owns this
  | opening hours: 9-5
biz gw
biz other
gw -> vendor
other -> vendor
`
	m, diags := Parse(src)
	diags = append(diags, m.Check()...)
	if len(diags) != 3 || HasErrors(diags) || m.FindCaveats() != "" {
		t.Fatalf("typos: diagnostics=%v caveats=%q", diags, m.FindCaveats())
	}
	for i, d := range diags {
		if d.Line != i+2 || !strings.Contains(d.Msg, "reserved keyword") {
			t.Fatalf("diagnostic: %+v", d)
		}
	}
	src = strings.NewReplacer("Gateway:", "gateway:", "unverified :", "unverified:", "Open:", "open:").Replace(src)
	m, _ = Parse(src)
	diags = m.Check()
	if len(diags) != 1 || !strings.Contains(diags[0].Msg, "bypasses gateway") || !strings.Contains(m.FindCaveats(), "pricing rule") {
		t.Fatalf("valid keys: diagnostics=%v caveats=%q", diags, m.FindCaveats())
	}
}
