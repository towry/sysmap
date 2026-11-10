package smap

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkLoadAsyncMap exercises the synthetic stress case from BUG-1 without
// imposing a machine-dependent wall-clock limit on ordinary test runs.
func BenchmarkLoadAsyncMap(b *testing.B) {
	var src strings.Builder
	const jobs, stores = 1000, 38
	for s := 0; s < stores; s++ {
		fmt.Fprintf(&src, "core store%d\n", s)
	}
	for i := 0; i < jobs; i++ {
		fmt.Fprintf(&src, "biz job%d\n", i)
	}
	for i := 0; i < jobs; i++ {
		fmt.Fprintf(&src, "job%d ~> store%d\njob%d -> store%d\njob%d -> store%d\n", i, i%stores, i, (i+1)%stores, i, (i+7)%stores)
		if i > 0 {
			fmt.Fprintf(&src, "job%d -> job%d\n", i, i-1)
		}
	}
	path := filepath.Join(b.TempDir(), "stress.smap")
	if err := os.WriteFile(path, []byte(src.String()), 0o600); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, m, diags, err := Load(path)
		if err != nil || HasErrors(diags) || len(m.Nodes) != jobs+stores || len(m.Edges) != 3999 {
			b.Fatalf("Load: %v, %v", err, diags)
		}
	}
}

// BenchmarkOutlineConvergence measures the default outline on a hub-heavy map:
// many stores, each fed by several jobs. The convergence section must resolve
// each edge's owning hub once, so this stays a benchmark rather than a
// machine-dependent wall-clock test.
func BenchmarkOutlineConvergence(b *testing.B) {
	var src strings.Builder
	const hubs, feeders = 120, 4
	for h := 0; h < hubs; h++ {
		fmt.Fprintf(&src, "core store%d\n", h)
	}
	for h := 0; h < hubs; h++ {
		for f := 0; f < feeders; f++ {
			fmt.Fprintf(&src, "biz job%d_%d\njob%d_%d -> store%d : read\n", h, f, h, f, h)
		}
	}
	m, diags := Parse(src.String())
	if HasErrors(diags) {
		b.Fatalf("parse: %v", diags)
	}
	want := hubs * feeders
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := m.OutlineWithOptions("", 2, OutlineOptions{Convergence: true})
		if err != nil || !strings.Contains(out, "convergence:") || strings.Count(out, " : read") != want {
			b.Fatalf("outline: %v, %d rows", err, strings.Count(out, " : read"))
		}
	}
}
