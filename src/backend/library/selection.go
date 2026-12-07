package library

import (
	"regexp"
	"strings"
)

// ActionKey is the stable identity of a planned action: its kind, output and
// sources. The GUI sends the keys of the actions the person ticked, so the
// selection still applies to a fresh plan of the same files (action numbers
// can change between plans, keys do not).
func ActionKey(kind, output string, sources []string) string {
	return kind + "|" + output + "|" + strings.Join(sources, "|")
}

const notSelectedReason = "not selected"

var fullTitleID = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)

// matchesOnly reports whether the action mentions text (any source or the
// output, case-insensitive). A 16-digit title ID also matches its update and
// DLC IDs, which share its first 13 digits.
func matchesOnly(a ActionReport, text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return false
	}
	needles := []string{text}
	if fullTitleID.MatchString(text) {
		needles = append(needles, text[:13])
	}
	haystacks := append([]string{a.Output}, a.Sources...)
	for _, h := range haystacks {
		h = strings.ToLower(h)
		for _, n := range needles {
			if strings.Contains(h, n) {
				return true
			}
		}
	}
	return false
}

// applySelection marks every action that is not selected as skipped
// ("not selected") so neither preflight nor execute touches it.
//
// With opts.Selected set, exactly those keys are selected; an action that
// waits for a deselected action is deselected too (its move or trim only
// makes sense after that merge). With opts.Only set, the actions that match
// the text are selected together with the merge they wait for and the
// actions that wait for a selected merge, so a game's whole set stays
// together. Without either, everything stays selected.
func applySelection(actions []ActionReport, opts Options) {
	if opts.Selected == nil && strings.TrimSpace(opts.Only) == "" {
		return
	}
	selected := map[int]bool{}
	byID := map[int]*ActionReport{}
	for i := range actions {
		byID[actions[i].ID] = &actions[i]
	}
	if opts.Selected != nil {
		keys := map[string]bool{}
		for _, k := range opts.Selected {
			keys[k] = true
		}
		for _, a := range actions {
			if keys[a.Key] {
				selected[a.ID] = true
			}
		}
	}
	if strings.TrimSpace(opts.Only) != "" {
		for _, a := range actions {
			if matchesOnly(a, opts.Only) {
				selected[a.ID] = true
			}
		}
		// Pull in prerequisites, then the actions that follow a selected one.
		for changed := true; changed; {
			changed = false
			for _, a := range actions {
				if selected[a.ID] && a.After != 0 && !selected[a.After] {
					selected[a.After], changed = true, true
				}
				if !selected[a.ID] && a.After != 0 && selected[a.After] {
					selected[a.ID], changed = true, true
				}
			}
		}
	}
	// An action never runs without the action it waits for.
	for changed := true; changed; {
		changed = false
		for _, a := range actions {
			if selected[a.ID] && a.After != 0 && !selected[a.After] {
				selected[a.ID], changed = false, true
			}
		}
	}
	for i := range actions {
		if !selected[actions[i].ID] {
			actions[i].Status, actions[i].BlockedReason = StatusSkipped, notSelectedReason
		}
	}
}
