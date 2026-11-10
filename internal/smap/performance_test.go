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
