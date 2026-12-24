package cleaner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

// Checker decides whether a matched folder may be deleted. It is safe for
// concurrent use.
type Checker struct {
	git gitRunner
}

var _ scanner.Checker = (*Checker)(nil)

// New returns a Checker that runs the "git" found on PATH.
func New() *Checker {
	return &Checker{git: newGitRunner()}
}

// Check applies the safety checks to f, and measures it if it passes them. The
// first check that fails decides, and anything in doubt is skipped, with zero
// size and date. It returns an error, and no verdict, only when ctx is done or
// the folder is gone.
func (c *Checker) Check(ctx context.Context, f scanner.Folder) (scanner.Verdict, error) {
	if err := ctx.Err(); err != nil {
		return scanner.Verdict{}, fmt.Errorf("checking %s: %w", f.Path, err)
	}

	reason, err := c.checkGit(ctx, f)
	if err != nil {
		return scanner.Verdict{}, fmt.Errorf("checking %s: %w", f.Path, err)
	}

	if reason.Code != "" {
		return skip(f.Path, reason)
	}

	return inspect(ctx, f.Path)
}

// checkGit returns why Git, or the lack of it, keeps f, or the zero Reason. The
// only error is that ctx is done.
func (c *Checker) checkGit(ctx context.Context, f scanner.Folder) (scanner.Reason, error) {
	project, err := enclosingProject(f.Module)

	switch {
	case err != nil:
		return gitFailure(err), nil
	case project != "":
		return c.git.check(ctx, project, f.Module, f.Path)
	case f.RequiresGit:
		return requiresGit(f.Types), nil
	}

	return scanner.Reason{}, nil
}

// inspect is the verdict on a folder that Git does not keep: it is eligible
// unless it holds a repository or can't be read.
func inspect(ctx context.Context, path string) (scanner.Verdict, error) {
	found, err := scanner.Inspect(ctx, path)
	// Asked first, as ctx can end just after a walk that succeeded.
	if done := ctx.Err(); done != nil {
		return scanner.Verdict{}, fmt.Errorf("checking %s: %w", path, done)
	}

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return scanner.Verdict{}, fmt.Errorf("checking %s: %w", path, err)
	case err != nil:
		return skip(path, scanner.Reason{Code: scanner.ReasonUnreadable, Message: "can't be read completely"})
	case found.NestedGit != "":
		return skip(path, nestedRepository(found.NestedGit))
	}

	return scanner.Verdict{Status: scanner.StatusEligible, Size: found.Size, LastChanged: found.LastChanged}, nil
}

// skip is the verdict that keeps the folder at path. A folder that is gone has
// none, whatever the check that noticed something made of it.
func skip(path string, reason scanner.Reason) (scanner.Verdict, error) {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return scanner.Verdict{}, fmt.Errorf("checking folder: %w", err)
	}

	return scanner.Verdict{Status: scanner.StatusSkipped, Reason: reason}, nil
}

// requiresGit is the reason for a folder outside Git that one of its types only
// allows to be deleted in a Git project.
func requiresGit(types []string) scanner.Reason {
	// The folder does not say which of several types is the one.
	names := "`" + strings.Join(types, "`, `") + "`"
	if len(types) > 1 {
		names = "one of " + names
	}

	return scanner.Reason{
		Code:    scanner.ReasonRequiresGit,
		Message: fmt.Sprintf("outside Git, and %s has no fixed output folder", names),
	}
}

// nestedRepository is the reason for a folder with a repository at the path,
// which is relative to the folder.
func nestedRepository(path string) scanner.Reason {
	message := "is itself a Git repository"
	if path != "." {
		message = fmt.Sprintf("contains another Git repository at `%s`", filepath.ToSlash(path))
	}

	return scanner.Reason{Code: scanner.ReasonNestedRepo, Message: message}
}
