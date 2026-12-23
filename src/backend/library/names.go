package library

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Output name template tokens.
const (
	TokenBaseName  = "{BASE_NAME}"  // base NSP file name without extension
	TokenTitleID   = "{TITLE_ID}"   // upper-case base title ID
	TokenTitleName = "{TITLE_NAME}" // game name (scan/catalog), else the base name
	TokenVersion   = "{VERSION}"    // highest numeric base/update version
)

// DefaultOutputName is the default merged-XCI name template.
const DefaultOutputName = TokenBaseName

// DefaultTrashFolder is the default name of the per-folder trash folder.
const DefaultTrashFolder = "_to_delete"

// ValidateOutputName checks a template: it must name the game
// ({BASE_NAME}, {TITLE_ID} or {TITLE_NAME}) and must not contain path
// separators.
func ValidateOutputName(tpl string) error {
	if strings.TrimSpace(tpl) == "" {
		return nil // means the default
	}
	if strings.ContainsAny(tpl, `/\`) {
		return errors.New("output name template must not contain / or \\")
	}
	if !strings.Contains(tpl, TokenBaseName) && !strings.Contains(tpl, TokenTitleID) && !strings.Contains(tpl, TokenTitleName) {
		return fmt.Errorf("output name template must contain %s, %s or %s", TokenBaseName, TokenTitleID, TokenTitleName)
	}
	return nil
}

// ValidateTrashFolder checks the trash folder setting: empty (the default
// name), an absolute folder, or a plain relative folder name without "..".
func ValidateTrashFolder(v string) error {
	if v == "" || filepath.IsAbs(v) {
		return nil
	}
	for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return errors.New("trash folder must not contain ..")
		}
	}
	if strings.Trim(v, `/\. `) == "" {
		return errors.New("trash folder must name a folder")
	}
	return nil
}

// outputFileName expands a template and returns a safe file name ending in
// .xci.
func outputFileName(tpl, basePath, titleID, titleName string, version uint32) string {
	if strings.TrimSpace(tpl) == "" {
		tpl = DefaultOutputName
	}
	baseName := strings.TrimSuffix(filepath.Base(basePath), filepath.Ext(basePath))
	if titleName == "" {
		titleName = baseName
	}
	r := strings.NewReplacer(TokenBaseName, baseName, TokenTitleID, strings.ToUpper(titleID),
		TokenTitleName, titleName, TokenVersion, fmt.Sprint(version))
	name := SafeFileName(r.Replace(tpl))
	if name == "" {
		name = SafeFileName(baseName)
	}
	if name == "" {
		name = strings.ToUpper(titleID)
	}
	return name + ".xci"
}

var (
	versionTag = regexp.MustCompile(`\[([vV])([0-9]{1,10})]`)
	copyNumber = regexp.MustCompile(` \(\d+\)\.xci$`)
)

// bumpVersionTag raises an older "[vN]" tag in the name of an XCI that gets a
// newer update, so the new file is not named after the old version (and then
// numbered " (2)" because it clashes with the file it replaces).
func bumpVersionTag(name string, version uint32) string {
	all := versionTag.FindAllStringSubmatchIndex(name, -1)
	if len(all) != 1 {
		return name // none, or one per content: leave the name as it is
	}
	m := all[0]
	old, err := strconv.ParseUint(name[m[4]:m[5]], 10, 32)
	if err != nil || uint32(old) >= version {
		return name
	}
	name = name[:m[4]] + strconv.FormatUint(uint64(version), 10) + name[m[5]:]
	return copyNumber.ReplaceAllString(name, ".xci")
}

// SafeFileName replaces characters that are invalid in Windows file names
// and trims trailing dots and spaces.
func SafeFileName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x20 || r == 0x7f:
			b.WriteRune('_')
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	switch strings.ToUpper(out) {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		out = "_" + out
	}
	return out
}

// caseInsensitiveFS reports whether paths should be compared without case.
var caseInsensitiveFS = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

func pathKey(p string) string {
	p = filepath.Clean(p)
	if caseInsensitiveFS {
		return strings.ToLower(p)
	}
	return p
}

// within reports whether p is root or inside root.
func within(p, root string) bool {
	p, root = pathKey(p), pathKey(root)
	if p == root {
		return true
	}
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// rootOf returns the deepest root that contains p, or "".
func rootOf(p string, roots []string) string {
	best := ""
	for _, r := range roots {
		if r != "" && within(p, r) && len(filepath.Clean(r)) > len(best) {
			best = filepath.Clean(r)
		}
	}
	return best
}

// TrashDirFor returns the trash folder for a file: the setting itself when
// it is absolute, otherwise <scan folder>/<setting> for the scan folder that
// holds the file (or the file's own folder when no scan folder does).
func TrashDirFor(path string, roots []string, setting string) string {
	if setting != "" && filepath.IsAbs(setting) {
		return filepath.Clean(setting)
	}
	name := setting
	if name == "" {
		name = DefaultTrashFolder
	}
	root := rootOf(path, roots)
	if root == "" {
		root = filepath.Dir(path)
	}
	return filepath.Join(root, name)
}

// trashDirs lists every trash folder the run can use (for scan exclusion).
func trashDirs(roots []string, setting string) []string {
	if setting != "" && filepath.IsAbs(setting) {
		return []string{filepath.Clean(setting)}
	}
	name := setting
	if name == "" {
		name = DefaultTrashFolder
	}
	out := make([]string, 0, len(roots))
	for _, r := range roots {
		if r != "" {
			out = append(out, filepath.Join(r, name))
		}
	}
	return out
}

// InTrash reports whether path lies inside one of the run's trash folders.
func InTrash(path string, roots []string, setting string) bool {
	for _, d := range trashDirs(roots, setting) {
		if within(path, d) {
			return true
		}
	}
	return false
}
