package scanner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

// Options says what Scan looks for and how it judges what it finds.
type Options struct {
	// Mappings describe the folders to find. They must be valid.
	Mappings []mapping.Mapping
	// Types keeps only the folders of these types; empty keeps them all.
	Types []string
	// Checker gives each folder its verdict. It is called concurrently.
	Checker Checker
}

// Result is what one scan found.
type Result struct {
	// Root is the scanned folder, absolute and with links resolved.
	Root string
	// Folders are the matches, each with its verdict, sorted by path.
	Folders []Folder
	// Problems are the folders that could not be read or checked, sorted by
	// path.
	Problems []Problem
}

// Scan searches root and every folder below it for the folders that the
// mappings describe, except inside links, Git's own folders and matched folders,
// and then has the checker judge those of the wanted types. A folder below root
// that can't be read, and a match that can't be checked, becomes a Problem. Scan
// fails without a checker, or if root can't be read or ctx is cancelled.
func Scan(ctx context.Context, root string, opts Options) (Result, error) {
	if opts.Checker == nil {
		return Result{}, errors.New("no checker for the folders")
	}

	dir, err := resolve(root)
	if err != nil {
		return Result{}, err
	}

	// With a trailing separator, WalkDir also enters a folder that is a Windows
	// junction, which resolve leaves as it is.
	start := strings.TrimSuffix(dir, string(filepath.Separator)) + string(filepath.Separator)
	matcher := newMatcher(opts.Mappings)

	err = filepath.WalkDir(start, func(current string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		if current != start {
			return matcher.visit(current, entry, walkErr)
		}

		if walkErr != nil {
			return walkErr
		}

		matcher.matchDir(dir)

		return nil
	})
	if err != nil {
		return Result{}, fmt.Errorf("scanning %s: %w", dir, err)
	}

	found, problems := matcher.result()

	// Filtered first, so that a folder nobody asked for is never checked.
	folders, unchecked, err := checkAll(ctx, opts.Checker, FilterTypes(found, opts.Types), workers())
	if err != nil {
		return Result{}, fmt.Errorf("scanning %s: %w", dir, err)
	}

	problems = append(problems, unchecked...)
	slices.SortStableFunc(problems, func(a, b Problem) int {
		return strings.Compare(a.Path, b.Path)
	})

	return Result{Root: dir, Folders: folders, Problems: problems}, nil
}

// visit handles one entry below the scanned folder.
func (m *matcher) visit(current string, entry fs.DirEntry, walkErr error) error {
	switch {
	case walkErr != nil:
		m.report(current, walkErr)
	case !entry.IsDir():
		// Files and links are never entered.
	case entry.Name() == gitDir || m.matched(current):
		return fs.SkipDir
	default:
		m.matchDir(current)
	}

	return nil
}

// resolve returns the absolute path of the folder at root. Links are followed
// here and nowhere else, because the user named this path.
func resolve(root string) (string, error) {
	// An empty path would otherwise mean the current folder.
	if root == "" {
		return "", errors.New("no folder to scan")
	}

	full, err := absolute(root)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", root, err)
	}

	dir, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", root, err)
	}

	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", root, err)
	}

	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", dir)
	}

	return dir, nil
}

// absolute makes root absolute without tidying it. A ".." must still be there
// for EvalSymlinks to apply to the target of the link before it, as ls and find
// do. filepath.Abs and filepath.Join would remove it along with the link's name.
func absolute(root string) (string, error) {
	// Windows applies ".." to the written path, so its own rules are right there.
	if runtime.GOOS == "windows" {
		return filepath.Abs(root)
	}

	if filepath.IsAbs(root) {
		return root, nil
	}

	// The current folder can be named through a link, as a shell's PWD is.
	current, err := os.Getwd()
	if err == nil {
		current, err = filepath.EvalSymlinks(current)
	}

	if err != nil {
		return "", fmt.Errorf("finding the current folder: %w", err)
	}

	return current + string(filepath.Separator) + root, nil
}
