package tools

import "testing"

// TestModelCache: an entry is reused until the watcher reports a change; a change during the
// load leaves the stored entry stale, so the next call loads again.
func TestModelCache(t *testing.T) {
	d := NewDeps(nil, nil)
	loads := 0
	load := func() (int, error) { loads++; return loads, nil }
	m := map[string]cached[int]{}
	call := func(f func() (int, error)) int {
		v, err := fromModelCache(d, m, "dev", f)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if call(load) != 1 || call(load) != 1 {
		t.Fatal("second call must reuse the entry")
	}
	d.modelChanged("dev")
	if call(load) != 2 {
		t.Fatal("a model change must invalidate the entry")
	}
	d.modelChanged("other")
	if call(load) != 2 {
		t.Fatal("a change of another instance must not invalidate")
	}
	d.modelChanged("dev")
	call(func() (int, error) { d.modelChanged("dev"); return load() }) // change while loading
	if call(load) != 4 {
		t.Fatalf("entry loaded during a change must be stale, loads=%d", loads)
	}
}
