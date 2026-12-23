package xcibuild

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRequiredKeyGeneration(t *testing.T) {
	g := newGameFixture(t)
	want := []int{0x0A, 0x10, 0x00} // base keyGen 0x0B, update 0x11, DLC 1 -> revisions
	for i, s := range g.sources {
		got, err := RequiredKeyGeneration(s, g.keys)
		if err != nil {
			t.Fatal(err)
		}
		if got != want[i] {
			t.Errorf("%s: need %d, want %d", filepath.Base(s), got, want[i])
		}
	}
}

func TestRequiredKeyGenerationStandardCryptoNeedsNone(t *testing.T) {
	keys := fakeKeys(t)
	dir := t.TempDir()
	n := makeNCA(t, keys, ncaSpec{keyGen: 0x11})
	m := makeNCA(t, keys, ncaSpec{keyGen: 0x11, contentType: 1})
	p := writeFile(t, dir, "plain.nsp", buildNSP([]nspFile{{"a.nca", n.data}, {"a.cnmt.nca", m.data}}))
	got, err := RequiredKeyGeneration(p, keys)
	if err != nil || got != -1 {
		t.Fatalf("got %d, %v", got, err)
	}
}

func TestBuilderCheckKeys(t *testing.T) {
	g := newGameFixture(t)
	b := &Builder{Keys: g.keys}
	if s := b.CheckKeys(g.sources); s != nil {
		t.Fatalf("good keys: %+v", s)
	}
	// Drop generation 0x10 (the update's) and everything above it.
	for rev := 0x10; rev <= 0x11; rev++ {
		delete(g.keys, "titlekek_"+hex2(rev))
		delete(g.keys, "key_area_key_application_"+hex2(rev))
	}
	s := b.CheckKeys(g.sources)
	if s == nil || s.Need != 0x10 || s.Have != 0x0F || s.Source != g.sources[1] {
		t.Fatalf("shortfall %+v", s)
	}
	// Only the key-area key missing for the needed generation also counts.
	g2 := newGameFixture(t)
	delete(g2.keys, "key_area_key_application_0a")
	if s := (&Builder{Keys: g2.keys}).CheckKeys(g2.sources); s == nil || s.Need != 0x0A || s.Have != 0x11 {
		t.Fatalf("shortfall %+v", s)
	}
	// Same answer the real build gives.
	if err := (&Builder{Keys: g.keys}).Build(g.sources, filepath.Join(t.TempDir(), "o.xci")); err == nil {
		t.Fatal("build should fail with the missing keys")
	}
}

func TestCheckKeysWritesNothingAndIgnoresUnreadable(t *testing.T) {
	g := newGameFixture(t)
	bad := writeFile(t, t.TempDir(), "junk.nsp", []byte("not an nsp at all, really"))
	before, _ := os.ReadDir(g.dir)
	if s := (&Builder{Keys: g.keys}).CheckKeys(append([]string{bad}, g.sources...)); s != nil {
		t.Fatalf("%+v", s)
	}
	after, _ := os.ReadDir(g.dir)
	if len(before) != len(after) {
		t.Fatal("files changed")
	}
	var nb *Builder
	if nb.CheckKeys(g.sources) != nil {
		t.Fatal("nil builder")
	}
}

func hex2(n int) string {
	const d = "0123456789abcdef"
	return string([]byte{d[n>>4], d[n&15]})
}
