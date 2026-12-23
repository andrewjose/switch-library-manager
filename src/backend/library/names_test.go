package library

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestOutputNameTemplates(t *testing.T) {
	base := filepath.Join("lib", "Game [0100000000010000][v0].nsp")
	for tpl, want := range map[string]string{
		"":                                      "Game [0100000000010000][v0].xci",
		"{TITLE_NAME} [{TITLE_ID}][v{VERSION}]": "Cool_ Game [0100000000010000][v65536].xci",
		"   ":                                   "Game [0100000000010000][v0].xci",
		"{TITLE_ID}?":                           "0100000000010000_.xci",
	} {
		if got := outputFileName(tpl, base, "0100000000010000", "Cool: Game", 65536); got != want {
			t.Errorf("%q: got %q want %q", tpl, got, want)
		}
	}
	if got := outputFileName("{TITLE_NAME}", base, "0100000000010000", "", 0); got != "Game [0100000000010000][v0].xci" {
		t.Errorf("empty name fallback: %q", got)
	}
	if got := outputFileName("{TITLE_NAME}", filepath.Join("lib", "...nsp"), "0100000000010000", "...", 0); got != "0100000000010000.xci" {
		t.Errorf("title ID fallback: %q", got)
	}
}

func TestValidate(t *testing.T) {
	for _, ok := range []string{"", "{BASE_NAME}", "x {TITLE_ID}", "{TITLE_NAME}"} {
		if err := ValidateOutputName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"a/{BASE_NAME}", `a\{TITLE_ID}`, "{VERSION}"} {
		if ValidateOutputName(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	abs, _ := filepath.Abs("trash")
	for _, ok := range []string{"", "_to_delete", "a/b", abs} {
		if err := ValidateTrashFolder(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"../x", `a\..\b`, " . ", "./"} {
		if ValidateTrashFolder(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestSafeFileName(t *testing.T) {
	for in, want := range map[string]string{"a<b>c": "a_b_c", "con": "_con", "x. ": "x", "tab\tx": "tab_x", "ok": "ok"} {
		if got := SafeFileName(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestTrashDirFor(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	abs := filepath.Join(root, "bin")
	if got := TrashDirFor(filepath.Join(sub, "a", "x.nsp"), []string{root, sub}, ""); got != filepath.Join(sub, "_to_delete") {
		t.Errorf("deepest root: %s", got)
	}
	if got := TrashDirFor(filepath.Join(root, "x.nsp"), []string{root}, "old"); got != filepath.Join(root, "old") {
		t.Errorf("relative: %s", got)
	}
	if got := TrashDirFor(filepath.Join(root, "x.nsp"), []string{root}, abs); got != abs {
		t.Errorf("absolute: %s", got)
	}
	other := filepath.Join(t.TempDir(), "x.nsp")
	if got := TrashDirFor(other, []string{root}, ""); got != filepath.Join(filepath.Dir(other), "_to_delete") {
		t.Errorf("outside: %s", got)
	}
	if !InTrash(filepath.Join(root, "_to_delete", "x.nsp"), []string{root}, "") || InTrash(filepath.Join(root, "x.nsp"), []string{root}, "") {
		t.Error("InTrash relative")
	}
	if !InTrash(filepath.Join(abs, "q"), []string{root}, abs) {
		t.Error("InTrash absolute")
	}
	if within(filepath.Join(root, "..", "elsewhere"), root) || !within(root, root) {
		t.Error("within")
	}
	if rootOf("/nowhere/x", []string{"", root}) != "" {
		t.Error("rootOf")
	}
	if !strings.HasSuffix(pathKey(root+string(filepath.Separator)), filepath.Base(pathKey(root))) {
		t.Error("pathKey")
	}
}

func TestBumpVersionTag(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"G [0100000000010000] [v262144] (1G+1U+10D).xci", "G [0100000000010000] [v655360] (1G+1U+10D).xci"},
		{"G [v0] (2).xci", "G [v655360].xci"},
		{"G [v655360].xci", "G [v655360].xci"},
		{"G [v720896].xci", "G [v720896].xci"},
		{"G.xci", "G.xci"},
		{"G [v0][v65536].xci", "G [v0][v65536].xci"},
	} {
		if got := bumpVersionTag(c.in, 655360); got != c.want {
			t.Errorf("bumpVersionTag(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
