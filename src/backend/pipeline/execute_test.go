package pipeline

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type fakeBuilder struct {
	err   error
	calls int
}

func (f *fakeBuilder) Build(src []string, out string) error {
	f.calls++
	if f.err != nil {
		return f.err
	}
	return os.WriteFile(out, []byte("xci"), 0o644)
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mergePlan(dir string) Plan {
	return Plan{Actions: []Action{
		{ID: 1, Kind: ActionMerge, Sources: []string{filepath.Join(dir, "a.nsp")}, Output: filepath.Join(dir, "a.xci")},
		{ID: 2, Kind: ActionTrash, Sources: []string{filepath.Join(dir, "a.nsp")}, After: 1},
	}}
}

func TestExecuteMergeThenTrash(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.nsp"), "nsp")
	b := &fakeBuilder{}
	res := Execute(mergePlan(dir), ExecOptions{TrashDir: filepath.Join(dir, "_to_delete"), Builder: b})
	for _, o := range res {
		if o.Err != nil {
			t.Fatalf("%+v", o)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a.xci")); err != nil {
		t.Fatal("xci missing")
	}
	if _, err := os.Stat(filepath.Join(dir, "_to_delete", "a.nsp")); err != nil {
		t.Fatal("source not moved to trash")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.xci.part")); err == nil {
		t.Fatal("temp file left behind")
	}
}

func TestFailedBuildKeepsSources(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.nsp"), "nsp")
	b := &fakeBuilder{err: errors.New("boom")}
	res := Execute(mergePlan(dir), ExecOptions{TrashDir: filepath.Join(dir, "_to_delete"), Builder: b})
	if res[0].Err == nil || res[1].Err == nil {
		t.Fatalf("expected both to fail: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.nsp")); err != nil {
		t.Fatal("source must remain after failed build")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.xci")); err == nil {
		t.Fatal("no xci should exist")
	}
}

func TestNoBuilderAndNoOverwrite(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.nsp"), "nsp")
	res := Execute(mergePlan(dir), ExecOptions{TrashDir: filepath.Join(dir, "t")})
	if !errors.Is(res[0].Err, ErrNoBuilder) {
		t.Fatalf("%v", res[0].Err)
	}
	write(t, filepath.Join(dir, "a.xci"), "existing")
	b := &fakeBuilder{}
	res = Execute(mergePlan(dir), ExecOptions{TrashDir: filepath.Join(dir, "t"), Builder: b})
	if res[0].Err == nil || b.calls != 0 {
		t.Fatalf("should refuse to overwrite: %+v", res[0])
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.xci")); string(data) != "existing" {
		t.Fatal("existing xci modified")
	}
}

func TestTrashNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	trash := filepath.Join(dir, "_to_delete")
	os.MkdirAll(trash, 0o755)
	write(t, filepath.Join(trash, "x.nsp"), "old")
	write(t, filepath.Join(dir, "x.nsp"), "new")
	res := Execute(Plan{Actions: []Action{{ID: 1, Kind: ActionTrash, Sources: []string{filepath.Join(dir, "x.nsp")}}}}, ExecOptions{TrashDir: trash})
	if res[0].Err != nil {
		t.Fatal(res[0].Err)
	}
	if b, _ := os.ReadFile(filepath.Join(trash, "x.nsp")); string(b) != "old" {
		t.Fatal("previous trash entry overwritten")
	}
	if b, _ := os.ReadFile(filepath.Join(trash, "x (1).nsp")); string(b) != "new" {
		t.Fatal("second file not stored under a unique name")
	}
}

func TestUnknownActionAndMissingTrashDir(t *testing.T) {
	res := Execute(Plan{Actions: []Action{{ID: 1, Kind: "weird"}, {ID: 2, Kind: ActionTrash, Sources: []string{"a"}}}}, ExecOptions{})
	if res[0].Err == nil || res[1].Err == nil {
		t.Fatalf("%+v", res)
	}
}
