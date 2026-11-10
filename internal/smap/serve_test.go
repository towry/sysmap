package smap

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestServeFollowsEditsAndKeepsLastGoodModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "map.smap")
	write := func(src string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("biz a\n")
	h := serveHandler(path, "")
	read := func() viewData {
		t.Helper()
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest("GET", "/data.json", nil))
		var v viewData
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &v) != nil {
			t.Errorf("response: %d %s", r.Code, r.Body.String())
		}
		return v
	}
	first := read()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); read() }()
	}
	wg.Wait()
	write("biz b\n")
	next := read()
	if len(next.Nodes) != 1 || next.Nodes[0].ID != "b" || next.Version == first.Version {
		t.Fatalf("edit was not followed: %+v", next)
	}
	write("bad syntax\n")
	bad := read()
	if bad.Version != next.Version || len(bad.Nodes) != 1 || bad.Nodes[0].ID != "b" || !HasErrors(bad.Diags) {
		t.Fatalf("last good model/diagnostics lost: %+v", bad)
	}
	write("biz b\n")
	if recovered := read(); len(recovered.Diags) != 0 {
		t.Fatalf("stale errors after recovery: %+v", recovered.Diags)
	}
}
