package scanner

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

// Result is what one scan found.
type Result struct {
	// Root is the scanned folder, absolute and with links resolved.
	Root string
	// Folders are the matches, sorted by path.
	Folders []Folder
	// Problems are the folders that could not be read, sorted by path.
	Problems []Problem
}

// Scan searches root and every folder below it for the folders that the
// mappings describe, except inside links, Git's own folders and matched folders.
// The mappings must be valid. A folder below root that can't be read becomes a
// Problem. Scan fails if root can't be read or ctx is cancelled.
func Scan(ctx context.Context, root string, mappings []mapping.Mapping) (Result, error) {
	dir, err := resolve(root)
	if err != nil {
		return Result{}, err
	}

	// With a trailing separator, WalkDir also enters a folder that is a Windows
	// junction, which resolve leaves as it is.
	start := strings.TrimSuffix(dir, string(filepath.Separator)) + string(filepath.Separator)
	matcher := newMatcher(mappings)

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

	folders, problems := matcher.result()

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

	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", root, err)
	}

	dir, err := filepath.EvalSymlinks(absolute)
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
