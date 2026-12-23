package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/trembon/switch-library-manager/backend/pipeline"
)

// spaceMargin is kept free on every output volume (64 MiB).
const spaceMargin = 64 << 20

// preflight checks every action before anything runs and marks the ones that
// must not run as blocked (status and reason). Actions depending on a blocked
// action are blocked too. It never changes the disk, except that in apply
// mode it probes output folders for write access with a temporary file it
// creates and removes itself.
func preflight(actions []ActionReport, opts Options, deps Deps) []SpaceCheck {
	byID := map[int]*ActionReport{}
	for i := range actions {
		byID[actions[i].ID] = &actions[i]
	}
	block := func(a *ActionReport, why string) {
		if a.Status != StatusBlocked {
			a.Status, a.BlockedReason = StatusBlocked, why
		}
	}
	outputs := map[string]int{}
	writable := map[string]error{}
	needed := map[string]int64{}
	var dirs []string

	for i := range actions {
		a := &actions[i]
		if a.Status == StatusSkipped {
			continue // not selected: nothing to check
		}
		switch a.Kind {
		case string(pipeline.ActionMerge):
			if deps.Builder == nil {
				block(a, "no XCI builder: keys (prod.keys) were not loaded")
			}
			for _, s := range a.Sources {
				switch strings.ToLower(filepath.Ext(s)) {
				case ".nsz":
					block(a, "NSZ sources must be decompressed to NSP first: "+filepath.Base(s))
				case ".xcz":
					block(a, "XCZ sources must be decompressed to XCI first: "+filepath.Base(s))
				}
				if err := regularFile(s); err != nil {
					block(a, err.Error())
				}
				if why := truncatedNSPReason(s); why != "" {
					block(a, why)
				}
				if why, bad := opts.unreadableXCI[pathKey(s)]; bad {
					block(a, "source XCI looks truncated or damaged ("+why+"): "+filepath.Base(s))
				}
			}
			// Read-only look at the key generations the game needs.
			if a.Status != StatusBlocked {
				if kc, ok := deps.Builder.(keyChecker); ok && deps.Builder != nil {
					if short := kc.CheckKeys(a.Sources); short != nil {
						block(a, keyShortfallReason(short))
					}
				}
			}
			k := pathKey(a.Output)
			if other, dup := outputs[k]; dup {
				block(a, fmt.Sprintf("same output file as action %d", other))
			} else {
				outputs[k] = a.ID
			}
			dir := filepath.Dir(a.Output)
			if err := isDir(dir); err != nil {
				block(a, "output folder: "+err.Error())
			} else {
				if _, err := os.Lstat(a.Output); err == nil {
					block(a, "output already exists: "+a.Output)
				} else if !errors.Is(err, os.ErrNotExist) {
					block(a, "cannot check output: "+err.Error())
				}
				if _, err := os.Lstat(a.Output + ".part"); err == nil {
					block(a, "a leftover partial file exists: "+a.Output+".part")
				}
				if opts.Apply {
					if _, done := writable[dir]; !done {
						writable[dir] = probeWritable(dir)
					}
					if err := writable[dir]; err != nil {
						block(a, "output folder is not writable: "+err.Error())
					}
				}
			}
			if a.Status != StatusBlocked {
				if _, ok := needed[dir]; !ok {
					dirs = append(dirs, dir)
				}
				needed[dir] += a.Bytes
			}
		case string(pipeline.ActionTrim):
			if !strings.EqualFold(filepath.Ext(a.Sources[0]), ".xci") {
				block(a, "only .xci files can be trimmed")
			} else if err := regularFile(a.Sources[0]); err != nil {
				block(a, err.Error())
			}
		case string(pipeline.ActionTrash):
			src := a.Sources[0]
			if err := regularFile(src); err != nil {
				block(a, err.Error())
				break
			}
			if fi, err := os.Stat(a.TrashDir); err == nil && !fi.IsDir() {
				block(a, "trash folder path is a file: "+a.TrashDir)
				break
			}
			if !deps.SameVolume(src, existingAncestor(a.TrashDir)) {
				block(a, "trash folder "+a.TrashDir+" is on another drive; set library_pipeline.trash_folder to a folder on the same drive")
			}
		default:
			block(a, "unknown action kind "+a.Kind)
		}
	}

	// Free space, per output folder, in action order.
	var checks []SpaceCheck
	sort.Strings(dirs)
	for _, dir := range dirs {
		c := SpaceCheck{Dir: dir, Needed: needed[dir], OK: true}
		free, err := deps.FreeSpace(dir)
		if err == nil {
			c.Known, c.Free = true, int64(free)
			c.OK = c.Needed+spaceMargin <= c.Free
		}
		if c.Known && !c.OK {
			var used int64
			for i := range actions {
				a := &actions[i]
				if a.Kind != string(pipeline.ActionMerge) || a.Status == StatusBlocked || a.Status == StatusSkipped || filepath.Dir(a.Output) != dir {
					continue
				}
				if used+a.Bytes+spaceMargin > c.Free {
					block(a, fmt.Sprintf("not enough free space in %s (needs about %d bytes, %d free)", dir, a.Bytes, c.Free-used))
					continue
				}
				used += a.Bytes
			}
		}
		checks = append(checks, c)
	}

	// Propagate blocks to dependent actions (dependencies point backwards).
	for i := range actions {
		a := &actions[i]
		if a.After == 0 || a.Status == StatusBlocked {
			continue
		}
		if dep := byID[a.After]; dep != nil && dep.Status == StatusBlocked {
			block(a, fmt.Sprintf("depends on blocked action %d", a.After))
		}
	}
	if checks == nil {
		checks = []SpaceCheck{}
	}
	return checks
}

func regularFile(p string) error {
	fi, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("file no longer exists: " + p)
		}
		return fmt.Errorf("cannot read %s: %v", p, err)
	}
	if !fi.Mode().IsRegular() {
		return errors.New("not a regular file: " + p)
	}
	return nil
}

func isDir(p string) error {
	fi, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("does not exist: " + p)
		}
		return err
	}
	if !fi.IsDir() {
		return errors.New("not a folder: " + p)
	}
	return nil
}

func probeWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".slm-write-check-*")
	if err != nil {
		return err
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Remove(name)
}
