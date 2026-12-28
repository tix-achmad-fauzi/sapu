package cleaner

// This file repeats every check on a folder of a saved scan, just before it is
// deleted. The saved scan says what to look at and never grants permission: a
// user, another program or time may have changed it.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

// ErrGone is the error of Recheck for a folder that no longer exists. There is
// nothing left to delete, so it is not a failure.
var ErrGone = errors.New("the folder is already gone")

// Recheck judges the folder saved in a scan of root again, as things are now,
// with the mappings. Only an eligible verdict allows deleting saved.Path, and it
// carries the size and date measured now. A skipped verdict says why the folder
// is kept.
//
// Of saved, only Path, Evidence and Kind are read, and each can only keep the
// folder: what it is, and whether it requires Git, is found out again.
//
// It returns no verdict, and ErrGone, for a folder that no longer exists, and
// another error when ctx is done or root is no longer the folder that was
// scanned.
func (c *Checker) Recheck(
	ctx context.Context, root string, mappings []mapping.Mapping, saved scanner.Folder,
) (scanner.Verdict, error) {
	if err := checkScanned(root); err != nil {
		return scanner.Verdict{}, fmt.Errorf("checking %s again: %w", saved.Path, err)
	}

	verdict, err := c.recheck(ctx, root, mappings, saved)
	// Only the folder, or one that held it, is missed this way.
	if errors.Is(err, fs.ErrNotExist) {
		err = ErrGone
	}

	if err != nil {
		return scanner.Verdict{}, fmt.Errorf("checking %s again: %w", saved.Path, err)
	}

	return verdict, nil
}

// checkScanned requires root to name the folder that was scanned: a scan saves
// the path with every link resolved, so it must still resolve to itself.
func checkScanned(root string) error {
	// Any other would be read from the current folder.
	if !filepath.IsAbs(root) {
		return fmt.Errorf("the scanned folder %q is not an absolute path", root)
	}

	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("finding the scanned folder: %w", err)
	}

	if resolved != root {
		return fmt.Errorf("%s is no longer the folder that was scanned: it leads to %s", root, resolved)
	}

	// EvalSymlinks leaves a Windows junction at the end of a path as it is, and
	// Lstat doesn't call one a folder. It was just resolved, so an error here is as
	// good as no folder.
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return fmt.Errorf("the scanned folder %s is not a folder", root)
	}

	return nil
}

// recheck runs the checks in turn; the first that fails decides. An error
// matching fs.ErrNotExist means that the folder is gone.
func (c *Checker) recheck(
	ctx context.Context, root string, mappings []mapping.Mapping, saved scanner.Folder,
) (scanner.Verdict, error) {
	if err := ctx.Err(); err != nil {
		return scanner.Verdict{}, err
	}

	rel, ok := below(root, saved.Path)
	if !ok {
		// Not looked at any further, so it is never reported as gone.
		return keep(changed("is not a folder inside the scanned one")), nil
	}

	reason, err := checkParts(root, rel)
	if err != nil {
		return scanner.Verdict{}, err
	}

	if reason.Code != "" {
		// Not asked whether the folder is gone: behind a file that took a parent's
		// place, Windows says that it is and other systems don't.
		return keep(reason), nil
	}

	current, reason, err := matchAgain(ctx, root, mappings, saved)
	if err != nil {
		return scanner.Verdict{}, err
	}

	if reason.Code != "" {
		return skip(saved.Path, reason)
	}

	return c.Check(ctx, current)
}

// below returns path relative to root, and whether it names a folder inside
// root in the only way that a scan writes one: with nothing to tidy.
func below(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)

	return rel, err == nil && rel != "." && filepath.IsLocal(rel) && path == filepath.Join(root, rel)
}

// matchAgain returns the saved folder as the mappings find it now, or why it is
// no longer the folder that was saved. The only error is that ctx is done.
func matchAgain(
	ctx context.Context, root string, mappings []mapping.Mapping, saved scanner.Folder,
) (scanner.Folder, scanner.Reason, error) {
	if !isFile(saved.Evidence) {
		return scanner.Folder{}, changed("`%s`, which proved its type, is no longer a file",
			filepath.Base(saved.Evidence)), nil
	}

	current, found, err := scanner.Match(ctx, root, saved.Path, mappings)

	var reason scanner.Reason

	switch {
	case ctx.Err() != nil:
		return scanner.Folder{}, scanner.Reason{}, ctx.Err()
	case err != nil:
		reason = unreadable(err)
	case !found:
		reason = changed("no longer matches any type")
	case current.Kind != saved.Kind:
		reason = changedKind(current.Kind)
	}

	return current, reason, nil
}

// isFile reports whether there is a regular file at path; a link is not one.
func isFile(path string) bool {
	info, err := os.Lstat(path)

	return err == nil && info.Mode().IsRegular()
}

// checkParts requires every folder from root down to rel, which is below it, to
// be a real folder and not a link.
func checkParts(root, rel string) (scanner.Reason, error) {
	part := ""

	for name := range strings.SplitSeq(rel, string(filepath.Separator)) {
		part = filepath.Join(part, name)

		info, err := os.Lstat(filepath.Join(root, part))

		switch {
		case errors.Is(err, fs.ErrNotExist):
			return scanner.Reason{}, err
		case err != nil:
			return unreadable(err), nil
		// A Windows junction is not a folder here either.
		case !info.IsDir():
			return changed("`%s` is now a link or a file", filepath.ToSlash(part)), nil
		}
	}

	return scanner.Reason{}, nil
}

// keep is the verdict that keeps a folder.
func keep(reason scanner.Reason) scanner.Verdict {
	return scanner.Verdict{Status: scanner.StatusSkipped, Reason: reason}
}

// changed is the reason for a folder that is not what the saved scan says.
func changed(format string, args ...any) scanner.Reason {
	return scanner.Reason{Code: scanner.ReasonChanged, Message: fmt.Sprintf(format, args...)}
}

// changedKind is the reason for a folder that now holds the other kind of thing.
func changedKind(now scanner.Kind) scanner.Reason {
	if now == scanner.KindDependency {
		return changed("now holds dependencies")
	}

	return changed("no longer holds dependencies")
}

// unreadable is the reason for a folder that can't be looked at.
func unreadable(err error) scanner.Reason {
	return scanner.Reason{Code: scanner.ReasonUnreadable, Message: "can't be checked again: " + err.Error()}
}
