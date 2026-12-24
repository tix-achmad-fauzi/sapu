// Package cleaner decides whether a matched folder may be deleted.
package cleaner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

const (
	// gitDir marks the folder at the top of a Git project.
	gitDir = ".git"
	// gitTimeout is the longest that one Git command may take.
	gitTimeout = 30 * time.Second
	// gitWaitDelay is how long the output of a stopped command is waited for.
	gitWaitDelay = time.Second
)

// redirectingVariables make Git answer for another repository, index or set of
// files than the ones asked about, so Git never inherits them. They are the
// ones listed by "git rev-parse --local-env-vars", those that limit the search
// for the repository, and those that change how a path is read.
var redirectingVariables = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_COMMON_DIR",
	"GIT_CONFIG",
	"GIT_CONFIG_COUNT",
	"GIT_CONFIG_PARAMETERS",
	"GIT_DIR",
	"GIT_GRAFT_FILE",
	"GIT_IMPLICIT_WORK_TREE",
	"GIT_INDEX_FILE",
	"GIT_INTERNAL_SUPER_PREFIX",
	"GIT_NO_REPLACE_OBJECTS",
	"GIT_OBJECT_DIRECTORY",
	"GIT_PREFIX",
	"GIT_REPLACE_REF_BASE",
	"GIT_SHALLOW_FILE",
	"GIT_WORK_TREE",

	"GIT_CEILING_DIRECTORIES",
	"GIT_DISCOVERY_ACROSS_FILESYSTEM",

	"GIT_GLOB_PATHSPECS",
	"GIT_ICASE_PATHSPECS",
	"GIT_LITERAL_PATHSPECS",
	"GIT_NOGLOB_PATHSPECS",
}

// pinnedVariables are set for every Git command: a folder name is never read as
// a pattern, nothing is written to the repository, and messages are in English.
var pinnedVariables = []string{"GIT_LITERAL_PATHSPECS=1", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C"}

// pinnedOptions go before every Git command. Without this one, a repository's
// own configuration can name a program for Git to run while it lists files.
var pinnedOptions = []string{"-c", "core.fsmonitor="}

var errEnoughOutput = errors.New("stopped at the first output")

// gitRunner runs Git commands.
type gitRunner struct {
	program   string
	timeout   time.Duration
	waitDelay time.Duration
}

func newGitRunner() gitRunner {
	return gitRunner{program: "git", timeout: gitTimeout, waitDelay: gitWaitDelay}
}

// enclosingProject returns the nearest of dir and its parents that holds a .git
// entry, or "" if none does. An entry that can't be looked at is an error.
func enclosingProject(dir string) (string, error) {
	for {
		_, err := os.Lstat(filepath.Join(dir, gitDir))
		if err == nil {
			return dir, nil
		}

		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("looking for a Git project: %w", err)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}

		dir = parent
	}
}

// check asks Git whether it ignores everything in folder. It returns the zero
// Reason if so, and otherwise why the folder is skipped. module is the folder
// that Git runs from, and project is the module's enclosing project. The only
// error is that ctx is done.
func (g gitRunner) check(ctx context.Context, project, module, folder string) (scanner.Reason, error) {
	relative, err := filepath.Rel(module, folder)
	if err != nil {
		return gitFailure(err), nil
	}

	if relative == "." || !filepath.IsLocal(relative) {
		return gitFailure(errors.New("the folder is not inside its module")), nil
	}

	name := filepath.ToSlash(relative)

	listing, err := g.run(ctx, module, "ls-files", "--cached", "--others", "--exclude-standard", "--", name)
	if err != nil {
		return scanner.Reason{}, err
	}

	if len(listing.stdout) > 0 {
		return g.explain(ctx, module, name)
	}

	if failure := listing.failure(); failure != nil {
		return gitFailure(failure), nil
	}

	return g.confirmProject(ctx, project, module)
}

// explain says why Git listed something in the folder called name. The folder
// is skipped whatever the answer is.
func (g gitRunner) explain(ctx context.Context, module, name string) (scanner.Reason, error) {
	tracked, err := g.run(ctx, module, "ls-files", "--cached", "--", name)
	if err != nil {
		return scanner.Reason{}, err
	}

	if len(tracked.stdout) > 0 {
		return scanner.Reason{Code: scanner.ReasonTracked, Message: "contains files tracked by Git"}, nil
	}

	if failure := tracked.failure(); failure != nil {
		return gitFailure(failure), nil
	}

	return scanner.Reason{
		Code:    scanner.ReasonNotIgnored,
		Message: fmt.Sprintf("contains files Git does not ignore; add `%s/` to `.gitignore`", name),
	}, nil
}

// confirmProject makes sure that an empty listing was about the files in
// module. A repository can be configured to keep its files somewhere else, and
// Git then lists nothing for any folder here, ignored or not.
func (g gitRunner) confirmProject(ctx context.Context, project, module string) (scanner.Reason, error) {
	top, err := g.run(ctx, module, "rev-parse", "--show-toplevel")
	if err != nil {
		return scanner.Reason{}, err
	}

	// The command is stopped at its answer, so how it ended says nothing.
	if len(top.stdout) == 0 || len(top.stderr) > 0 {
		return gitFailure(cmp.Or(top.failure(), errors.New("git did not name the project"))), nil
	}

	if !sameFolder(strings.TrimRight(string(top.stdout), "\r\n"), project) {
		return gitFailure(errors.New("the repository keeps its files in another folder")), nil
	}

	return scanner.Reason{}, nil
}

// reply is what one Git command said.
type reply struct {
	stdout []byte
	stderr []byte
	err    error
}

// failure returns what went wrong, or nil. A warning is a failure too: Git
// warns, and still succeeds, when it can't read a folder.
func (r reply) failure() error {
	if len(r.stderr) == 0 {
		return r.err
	}

	line, _, _ := strings.Cut(strings.TrimSpace(string(r.stderr)), "\n")

	return errors.New(strings.TrimSpace(line))
}

// run runs Git in dir and stops it at its first output, since any output
// decides. It returns an error only when ctx is done.
func (g gitRunner) run(ctx context.Context, dir string, args ...string) (reply, error) {
	limited, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()

	stdout := &firstOutput{stop: cancel}
	stderr := &firstOutput{stop: cancel}

	//nolint:gosec // G204: the program is "git" outside tests, and no shell reads the arguments.
	command := exec.CommandContext(limited, g.program, append(slices.Clone(pinnedOptions), args...)...)
	command.Dir = dir
	command.Env = gitEnvironment(os.Environ())
	command.Stdout = stdout
	command.Stderr = stderr
	command.WaitDelay = g.waitDelay

	err := command.Run()

	if done := ctx.Err(); done != nil {
		return reply{}, fmt.Errorf("running Git: %w", done)
	}

	if errors.Is(limited.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("no answer within %s", g.timeout)
	}

	return reply{stdout: stdout.data, stderr: stderr.data, err: err}, nil
}

// firstOutput keeps the first thing written to a stream, then stops the command
// and refuses the rest.
type firstOutput struct {
	data []byte
	stop context.CancelFunc
}

func (o *firstOutput) Write(p []byte) (int, error) {
	o.data = append(o.data, p...)
	o.stop()

	return 0, errEnoughOutput
}

// gitEnvironment is the inherited environment made safe for Git.
func gitEnvironment(inherited []string) []string {
	environment := make([]string, 0, len(inherited)+len(pinnedVariables))

	for _, entry := range inherited {
		// Names ignore case on Windows.
		name, _, _ := strings.Cut(entry, "=")
		if !slices.Contains(redirectingVariables, strings.ToUpper(name)) {
			environment = append(environment, entry)
		}
	}

	return append(environment, pinnedVariables...)
}

// gitFailure is the reason for a Git command that gave no answer.
func gitFailure(err error) scanner.Reason {
	if errors.Is(err, exec.ErrNotFound) {
		return scanner.Reason{Code: scanner.ReasonGitMissing, Message: "in a Git project, but Git is not installed"}
	}

	return scanner.Reason{Code: scanner.ReasonGitFailed, Message: "Git check failed: " + err.Error()}
}

// sameFolder reports whether two paths name one folder.
func sameFolder(first, second string) bool {
	one, errOne := os.Stat(first)
	other, errOther := os.Stat(second)

	return errOne == nil && errOther == nil && os.SameFile(one, other)
}
