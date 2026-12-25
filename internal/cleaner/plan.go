package cleaner

// This file chooses the folders of a saved scan and takes them one at a time. It
// can't remove anything: what to do with a folder that passes the second check
// is handed to it.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

// Outcome is what became of one chosen folder.
type Outcome string

const (
	// OutcomeDeleted is a folder that was removed.
	OutcomeDeleted Outcome = "deleted"
	// OutcomeWouldDelete is a folder that a preview found eligible.
	OutcomeWouldDelete Outcome = "would-delete"
	// OutcomeSkipped is a folder that is kept.
	OutcomeSkipped Outcome = "skipped"
	// OutcomeGone is a folder that no longer existed.
	OutcomeGone Outcome = "gone"
	// OutcomeFailed is a folder that could not be removed, perhaps in part.
	OutcomeFailed Outcome = "failed"
	// OutcomeNotReached is a folder that an interrupt came before.
	OutcomeNotReached Outcome = "not-reached"
)

// Result is what became of one folder.
type Result struct {
	Folder  scanner.Folder
	Outcome Outcome
	// Reason says why a skipped or failed folder is still there.
	Reason string
	// Size is the size measured by the second check.
	Size int64
}

// Plan is the folders of a saved scan that a deletion is about. NewPlan makes
// one.
type Plan struct {
	// Root is the scanned folder.
	Root string
	// Build and Dependencies are the folders to check again and delete.
	Build, Dependencies []scanner.Folder
	// Skipped are the folders that the scan itself skipped.
	Skipped []scanner.Folder
	// others are the scan's folders of types that were not asked for. None is
	// deleted, and neither is a folder that holds one.
	others []scanner.Folder
}

// Confirmed says which kinds of folder the user agreed to delete.
type Confirmed struct {
	Build, Dependencies bool
}

// covers reports whether folders of the kind may be deleted.
func (c Confirmed) covers(kind scanner.Kind) bool {
	switch kind {
	case scanner.KindBuild:
		return c.Build
	case scanner.KindDependency:
		return c.Dependencies
	}

	return false
}

// NewPlan sorts the folders that a scan of root found into what a deletion of
// the types is about; without types, that is all of them.
func NewPlan(root string, folders []scanner.Folder, types []string) Plan {
	plan := Plan{Root: root}

	for _, folder := range folders {
		switch {
		case len(scanner.FilterTypes([]scanner.Folder{folder}, types)) == 0:
			plan.others = append(plan.others, folder)
		case folder.Status == scanner.StatusEligible && folder.Kind == scanner.KindBuild:
			plan.Build = append(plan.Build, folder)
		case folder.Status == scanner.StatusEligible && folder.Kind == scanner.KindDependency:
			plan.Dependencies = append(plan.Dependencies, folder)
		default:
			plan.Skipped = append(plan.Skipped, folder)
		}
	}

	return plan
}

// chosen returns the folders of the plan of the confirmed kinds. The kind is
// read from each folder, not from the list that holds it.
func (p Plan) chosen(confirmed Confirmed) []scanner.Folder {
	return slices.DeleteFunc(slices.Concat(p.Build, p.Dependencies), func(folder scanner.Folder) bool {
		return !confirmed.covers(folder.Kind)
	})
}

// action is what is done with a folder that has just passed the second check.
type action func(root, path string) (Outcome, string)

// Preview checks again what Run would delete, given the same arguments, and
// removes nothing: a folder that passes is OutcomeWouldDelete. The results and
// the error are otherwise those of Run.
func (c *Checker) Preview(
	ctx context.Context, plan Plan, confirmed Confirmed, mappings []mapping.Mapping,
) ([]Result, error) {
	return c.take(ctx, plan, confirmed, mappings, func(string, string) (Outcome, string) {
		return OutcomeWouldDelete, ""
	})
}

// take puts the chosen folders through the second check, one at a time, and
// hands each that passes to act at once. The results are in the order of the
// plan, although a folder held by another one is taken before it. A folder that
// holds a matched one is kept unless that one is dealt with, whether the saved
// scan has it or it is found on disk at the outer one's turn; for the latter the
// mappings must be those of every type.
func (c *Checker) take(
	ctx context.Context, plan Plan, confirmed Confirmed, mappings []mapping.Mapping, act action,
) ([]Result, error) {
	chosen := plan.chosen(confirmed)
	held := holding(slices.Concat(plan.Build, plan.Dependencies, plan.Skipped, plan.others))
	results := make([]Result, len(chosen))
	done := map[string]Result{}

	for _, at := range innerFirst(chosen) {
		folder := chosen[at]
		results[at] = Result{Folder: folder, Outcome: OutcomeNotReached}

		if ctx.Err() != nil {
			continue
		}

		result, err := c.takeOne(ctx, plan.Root, mappings, folder, held[folder.Path], done, act)

		switch {
		case err == nil:
			results[at], done[folder.Path] = result, result
		// The scanned folder is not the one any more, which every other folder
		// would fail on too. Only what was dealt with is reported.
		case ctx.Err() == nil:
			return slices.DeleteFunc(results, func(r Result) bool {
				return r.Outcome == "" || r.Outcome == OutcomeNotReached
			}), err
		}
	}

	return results, nil
}

// takeOne takes one folder, which holds the folders inner; done has those dealt
// with so far. An error is one of Recheck, other than ErrGone.
func (c *Checker) takeOne(
	ctx context.Context, root string, mappings []mapping.Mapping,
	folder scanner.Folder, inner []scanner.Folder, done map[string]Result, act action,
) (Result, error) {
	result := Result{Folder: folder, Outcome: OutcomeSkipped}

	if reason := keptInside(folder.Path, inner, done); reason != "" {
		result.Reason = reason

		return result, nil
	}

	// The saved scan may not have every folder that is inside this one by now, so
	// they are looked for on disk too. That is done before the second check, so
	// that nothing comes between the check and act.
	onDisk := keptOnDisk(ctx, root, mappings, folder.Path, done)
	verdict, err := c.Recheck(ctx, root, mappings, folder)

	switch {
	case errors.Is(err, ErrGone):
		result.Outcome = OutcomeGone
	case err != nil:
		return Result{}, err
	case verdict.Status != scanner.StatusEligible:
		result.Reason = verdict.Reason.Message
	case onDisk != "":
		result.Reason = onDisk
	default:
		result.Size = max(verdict.Size-countedInside(inner, done), 0)
		result.Outcome, result.Reason = act(root, folder.Path)
	}

	return result, nil
}

// keptOnDisk is keptInside for the folders that are inside the folder at path
// now, as found with the mappings, which must be those of every type. A folder
// that can't be searched is kept.
func keptOnDisk(
	ctx context.Context, root string, mappings []mapping.Mapping, path string, done map[string]Result,
) string {
	inner, err := scanner.MatchInside(ctx, root, path, mappings)
	if err != nil {
		return "can't be searched for folders inside it: " + err.Error()
	}

	return keptInside(path, inner, done)
}

// holding maps each folder to those of folders that are inside it, at any depth.
// Paths are compared part by part: "build-old" is not inside "build".
func holding(folders []scanner.Folder) map[string][]scanner.Folder {
	held := map[string][]scanner.Folder{}

	for _, folder := range folders {
		for dir := filepath.Dir(folder.Path); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			held[dir] = append(held[dir], folder)
		}
	}

	return held
}

// innerFirst returns the indexes of folders, the deepest first and otherwise in
// order, so that a folder is taken after the ones it holds.
func innerFirst(folders []scanner.Folder) []int {
	order := make([]int, len(folders))
	for i := range order {
		order[i] = i
	}

	depth := func(i int) int { return strings.Count(folders[i].Path, string(filepath.Separator)) }

	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(depth(b), depth(a)) })

	return order
}

// keptInside returns why the folder at path must stay for what it holds, or "".
// It stays while it holds a matched folder that is not being deleted.
func keptInside(path string, inner []scanner.Folder, done map[string]Result) string {
	for _, folder := range inner {
		result, taken := done[folder.Path]
		// A preview leaves it there, though a real run would not.
		if result.Outcome == OutcomeWouldDelete {
			continue
		}

		// What is not there needs no protection. Anything else in doubt does.
		if _, err := os.Lstat(folder.Path); errors.Is(err, fs.ErrNotExist) {
			continue
		}

		name := strings.TrimPrefix(filepath.Clean(folder.Path), path+string(filepath.Separator))
		contains := "contains `" + filepath.ToSlash(name) + "`"

		switch {
		// A folder found on disk has no status, as no scan judged it.
		case folder.Status == scanner.StatusSkipped:
			return contains + ", which the scan skipped"
		case taken:
			return contains + ", which is kept"
		case folder.Kind == scanner.KindDependency:
			return fmt.Sprintf("contains the dependency folder `%s`, which is not being deleted", filepath.ToSlash(name))
		}

		return contains + ", which is not being deleted"
	}

	return ""
}

// countedInside is the size of the folders of inner that a preview has already
// counted, and that the size of the folder holding them includes. A real run has
// removed them before it measures that folder.
func countedInside(inner []scanner.Folder, done map[string]Result) int64 {
	var size int64

	for _, folder := range inner {
		if result := done[folder.Path]; result.Outcome == OutcomeWouldDelete {
			size += result.Size
		}
	}

	return size
}
