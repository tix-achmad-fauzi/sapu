package cleaner

// This file is the only one that removes anything. It makes no decision about
// whether a folder may be deleted: Run is handed only what has just passed every
// check.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

var (
	errNotBelow      = errors.New("not a folder below the scanned one")
	errNotRealFolder = errors.New("not a real folder")
	errReplaced      = errors.New("another folder took its place while it was opened")
)

// Run deletes the folders of plan of the confirmed kinds, one at a time, each
// only if it passes every check again just before, with the mappings. Every such
// folder has a result, in the order of the plan, and one that is skipped or
// fails does not stop the others. A folder is never deleted while it holds a
// matched folder that is not being deleted.
//
// When ctx is done no further folder is started, and the rest are
// OutcomeNotReached; a removal under way is finished. Run fails only if the
// scanned folder is no longer there as it was, and then returns the results of
// the folders dealt with before.
func (c *Checker) Run(
	ctx context.Context, plan Plan, confirmed Confirmed, mappings []mapping.Mapping,
) ([]Result, error) {
	return c.take(ctx, plan, confirmed, mappings, removeEligible)
}

// removeEligible deletes a folder that has passed the checks, and says what
// became of it.
func removeEligible(root, path string) (Outcome, string) {
	err := removeFolder(root, path)

	switch {
	case err == nil:
		return OutcomeDeleted, ""
	case errors.Is(err, fs.ErrNotExist):
		return OutcomeGone, ""
	}

	return OutcomeFailed, err.Error()
}

// removeFolder deletes the folder at path with everything in it. root is the
// scanned folder, as the scan resolved it, and path must be below it. No link is
// followed: root and every folder from there to path must be real ones. A link
// inside the folder is removed, and what it leads to is kept.
//
// An error that matches fs.ErrNotExist says that the folder is already gone.
// After any other one, part of the folder may have been removed.
func removeFolder(root, path string) error {
	return removeWatched(root, path, func(string) {})
}

// removeWatched is removeFolder, calling examined with the name of each folder
// between the look at it and its use, so that tests can change it just there.
func removeWatched(root, path string, examined func(name string)) (err error) {
	parts, err := partsBelow(root, path)
	if err != nil {
		return fmt.Errorf("deleting %s: %w", path, err)
	}

	dir, err := openScanned(root)
	if err != nil {
		// Not wrapped: a missing scanned folder must not pass for a folder that
		// is already gone.
		return fmt.Errorf("deleting %s: opening the scanned folder: %s", path, err.Error())
	}

	defer func() {
		err = errors.Join(err, dir.Close())
	}()

	if err := removeBelow(dir, parts, examined); err != nil {
		return fmt.Errorf("deleting %s: %w", path, err)
	}

	return nil
}

// partsBelow returns the names that lead from root down to path.
func partsBelow(root, path string) ([]string, error) {
	// A relative root would depend on the current folder. A path that is not
	// written cleanly, such as one with "..", may name another folder than the
	// one its names lead to.
	if !filepath.IsAbs(root) || filepath.Clean(path) != path {
		return nil, errNotBelow
	}

	relative, err := filepath.Rel(root, path)
	if err != nil {
		return nil, err
	}

	// IsLocal refuses ".." and, on Windows, reserved names.
	if relative == "." || !filepath.IsLocal(relative) {
		return nil, errNotBelow
	}

	return strings.Split(relative, string(filepath.Separator)), nil
}

// openScanned opens the scanned folder. The scan resolved every link in its
// path, so a link found there now has appeared since, and is not followed.
func openScanned(root string) (*os.Root, error) {
	// A Windows junction is not a directory here, and EvalSymlinks leaves one at
	// the end of a path as it is.
	info, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}

	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}

	if !info.IsDir() || resolved != root {
		return nil, fmt.Errorf("%s is %w, or a link leads to it", root, errNotRealFolder)
	}

	return os.OpenRoot(root)
}

// removeBelow removes the folder that parts lead to from dir. os.Root keeps
// inside its folder, but follows a link that stays inside, so each part is
// looked at and opened on its own.
func removeBelow(dir *os.Root, parts []string, examined func(name string)) (err error) {
	name := parts[0]

	// Lstat describes a link itself, and a link is not a directory.
	info, err := dir.Lstat(name)
	if err != nil {
		return err
	}

	if !info.IsDir() {
		return fmt.Errorf("%q is %w", name, errNotRealFolder)
	}

	examined(name)

	// A single name leaves nothing on the way for a link to redirect. Should the
	// folder have become a link by now, only the link is removed.
	if len(parts) == 1 {
		return dir.RemoveAll(name)
	}

	child, err := dir.OpenRoot(name)
	if err != nil {
		return err
	}

	defer func() {
		err = errors.Join(err, child.Close())
	}()

	opened, err := child.Stat(".")
	if err != nil {
		return err
	}

	// A link put there since the look would have led to another folder.
	if !os.SameFile(info, opened) {
		return fmt.Errorf("%q: %w", name, errReplaced)
	}

	return removeBelow(child, parts[1:], examined)
}
