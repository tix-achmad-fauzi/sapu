package scanner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// headFile is the file that every Git repository has, a bare one included.
const headFile = "HEAD"

// Inspection is what one walk of a folder finds.
type Inspection struct {
	// Size is the total size of the files inside, in bytes. Links are not
	// followed or counted, and a hard-linked file is counted under each name.
	Size int64
	// LastChanged is the newest modification time of any entry inside, or of the
	// folder itself when it is empty.
	LastChanged time.Time
	// NestedGit is the path, relative to the folder, of the first Git repository
	// found inside, or "" without one. "." is the folder itself. A repository is
	// a folder holding a .git entry, in any letter case, or a bare one. Size and
	// LastChanged are zero when it is set, as the walk stops there.
	NestedGit string
}

// Inspect measures the folder at dir and looks for a Git repository inside it.
// Links are never followed. It fails if ctx is cancelled, or if part of the
// folder can't be read and no repository is found. The error matches
// fs.ErrNotExist only when dir itself does not exist.
func Inspect(ctx context.Context, dir string) (Inspection, error) {
	walk := inspector{root: dir}

	err := filepath.WalkDir(dir, func(current string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		return walk.visit(current, entry, walkErr)
	})
	if err != nil {
		return Inspection{}, fmt.Errorf("inspecting %s: %w", dir, err)
	}

	return walk.result()
}

// inspector collects what the walk of one folder finds.
type inspector struct {
	root string
	// own is the modification time of the folder itself.
	own    time.Time
	found  Inspection
	failed error
}

// visit handles the folder itself and each entry below it.
func (i *inspector) visit(current string, entry fs.DirEntry, walkErr error) error {
	switch {
	case walkErr != nil:
		i.fail(walkErr)

		return nil
	case current == i.root:
		// The folder's own name says nothing about what it holds.
	case strings.EqualFold(entry.Name(), gitDir),
		strings.EqualFold(entry.Name(), headFile) && i.bare(current, entry):
		return i.repository(filepath.Dir(current))
	}

	info, err := entry.Info()

	switch {
	case err != nil:
		i.fail(err)
	case current != i.root:
		i.measure(info)
	case !info.IsDir():
		// A link could have replaced the folder since it was matched.
		return fmt.Errorf("%s is not a folder", current)
	default:
		i.own = info.ModTime()
	}

	return nil
}

// bare reports whether the HEAD at current belongs to a bare repository: it is a
// file or a link, and objects and refs beside it are folders or links. Git
// follows such links, so they count without being followed here.
func (i *inspector) bare(current string, head fs.DirEntry) bool {
	if !head.Type().IsRegular() && head.Type()&fs.ModeSymlink == 0 {
		return false
	}

	for _, name := range []string{"objects", "refs"} {
		info, err := os.Lstat(filepath.Join(filepath.Dir(current), name))

		switch {
		case errors.Is(err, fs.ErrNotExist):
			return false
		case err != nil:
			i.fail(err)

			return false
		// A Windows junction is an irregular file to Go, not a link.
		case info.Mode()&(fs.ModeDir|fs.ModeSymlink|fs.ModeIrregular) == 0:
			return false
		}
	}

	return true
}

// repository records the repository in dir and ends the walk.
func (i *inspector) repository(dir string) error {
	rel, err := filepath.Rel(i.root, dir)
	if err != nil {
		return fmt.Errorf("naming the repository: %w", err)
	}

	i.found = Inspection{NestedGit: rel}

	return filepath.SkipAll
}

// measure adds one entry below the folder to the totals.
func (i *inspector) measure(info fs.FileInfo) {
	if info.Mode().IsRegular() {
		i.found.Size += info.Size()
	}

	if info.ModTime().After(i.found.LastChanged) {
		i.found.LastChanged = info.ModTime()
	}
}

// fail keeps the first read error. The walk goes on, because finding a
// repository says more about the folder than the error does.
func (i *inspector) fail(err error) {
	if i.failed == nil {
		i.failed = err
	}
}

// result is what the finished walk found.
func (i *inspector) result() (Inspection, error) {
	switch {
	case i.found.NestedGit != "":
		return i.found, nil
	case i.failed != nil:
		return Inspection{}, i.readError()
	}

	if i.found.LastChanged.IsZero() {
		i.found.LastChanged = i.own
	}

	return i.found, nil
}

// readError describes the first read error. Something that vanished from inside
// the folder must not look like the folder itself being gone, so only the latter
// keeps matching fs.ErrNotExist.
func (i *inspector) readError() error {
	if _, err := os.Lstat(i.root); err != nil {
		return fmt.Errorf("inspecting folder: %w", err)
	}

	if errors.Is(i.failed, fs.ErrNotExist) {
		return fmt.Errorf("inspecting %s: contents changed while reading: %s", i.root, i.failed.Error())
	}

	return fmt.Errorf("inspecting %s: %w", i.root, i.failed)
}
