package pipeline

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/trembon/switch-library-manager/backend/xcitool"
)

// Builder creates an XCI from NSP sources. The native implementation is a
// separate piece of work; Execute fails clearly if a merge is planned without one.
type Builder interface {
	Build(sources []string, output string) error
}

// ErrNoBuilder is returned when the plan contains a merge but no Builder was given.
var ErrNoBuilder = errors.New("no XCI builder configured")

// ExecOptions configures Execute.
type ExecOptions struct {
	// TrashDir receives files that cleanup removes. Nothing is ever hard-deleted.
	TrashDir string
	Builder  Builder
}

// Outcome is the result of one action.
type Outcome struct {
	Action Action
	Err    error
	// Moved maps source -> trash destination for trash actions.
	Moved map[string]string
}

// Execute runs the plan in order. A trash action that depends on a merge is
// skipped (with an error outcome) unless that merge succeeded. Execution
// continues past failures so one bad file does not strand the rest, and every
// failure is returned.
func Execute(plan Plan, opts ExecOptions) []Outcome {
	ok := map[int]bool{}
	var out []Outcome
	for _, a := range plan.Actions {
		o := Outcome{Action: a}
		switch {
		case a.After != 0 && !ok[a.After]:
			o.Err = fmt.Errorf("skipped: prerequisite action %d did not succeed", a.After)
		case a.Kind == ActionMerge:
			o.Err = runMerge(a, opts)
		case a.Kind == ActionTrim:
			_, o.Err = xcitool.Trim(a.Sources[0], xcitool.TrimOptions{})
		case a.Kind == ActionTrash:
			o.Moved, o.Err = runTrash(a, opts)
		default:
			o.Err = fmt.Errorf("unknown action kind %q", a.Kind)
		}
		if o.Err == nil {
			ok[a.ID] = true
		}
		out = append(out, o)
	}
	return out
}

func runMerge(a Action, opts ExecOptions) error {
	if opts.Builder == nil {
		return ErrNoBuilder
	}
	if _, err := os.Lstat(a.Output); err == nil {
		return fmt.Errorf("refusing to overwrite existing %s", a.Output)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Build to a temporary name and rename, so a failed build leaves nothing
	// that looks like a finished XCI.
	tmp := a.Output + ".part"
	_ = os.Remove(tmp)
	if err := opts.Builder.Build(a.Sources, tmp); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("build %s: %w", a.Output, err)
	}
	if err := os.Rename(tmp, a.Output); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func runTrash(a Action, opts ExecOptions) (map[string]string, error) {
	if opts.TrashDir == "" {
		return nil, errors.New("no trash folder configured")
	}
	if err := os.MkdirAll(opts.TrashDir, 0o755); err != nil {
		return nil, err
	}
	moved := map[string]string{}
	for _, src := range a.Sources {
		dst, err := uniqueDest(opts.TrashDir, filepath.Base(src))
		if err != nil {
			return moved, err
		}
		if err := os.Rename(src, dst); err != nil {
			return moved, fmt.Errorf("move %s to trash: %w", src, err)
		}
		moved[src] = dst
	}
	return moved, nil
}

// uniqueDest returns a path in dir for name that does not exist yet.
func uniqueDest(dir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; i < 10000; i++ {
		cand := name
		if i > 0 {
			cand = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		p := filepath.Join(dir, cand)
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
			return p, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("no free name for %s in %s", name, dir)
}
