package cleaner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

// The test binary stands in for Git, to give the answers that real Git can't be
// made to give. It reads which part to play from the folder it is run in.
const (
	fakeMode = "fake-mode"
	fakePID  = "fake-pid"
)

func TestMain(m *testing.M) {
	// Git is always run with "-c" first, which go test never passes.
	if len(os.Args) > 2 && os.Args[1] == "-c" {
		os.Exit(fakeGit(os.Args[2:]))
	}

	os.Exit(runIsolated(m))
}

// runIsolated runs the tests away from the developer's Git settings.
func runIsolated(m *testing.M) int {
	home, err := os.MkdirTemp("", "sapu-home")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)

		return 1
	}

	defer func() { _ = os.RemoveAll(home) }()

	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); strings.HasPrefix(name, "GIT_") {
			_ = os.Unsetenv(name)
		}
	}

	for name, value := range map[string]string{
		"HOME":                home,
		"USERPROFILE":         home,
		"XDG_CONFIG_HOME":     home,
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
	} {
		if err := os.Setenv(name, value); err != nil {
			fmt.Fprintln(os.Stderr, err)

			return 1
		}
	}

	return m.Run()
}

// fakes are the parts that the test binary can play.
var fakes = map[string]func(args string) int{
	"endless": func(string) int {
		for {
			if _, err := fmt.Println("target/file"); err != nil {
				return 1
			}
		}
	},
	"line-then-hang": func(string) int {
		fmt.Println("target/file")

		return hang()
	},
	"warning-then-hang": func(string) int {
		fmt.Fprint(os.Stderr, "warning: first\nwarning: second\n")

		return hang()
	},
	"hang":           func(string) int { return hang() },
	"silent-failure": func(string) int { return 1 },
	"blank-warning": func(string) int {
		fmt.Fprintln(os.Stderr)

		return 0
	},
	"listed-then-failure": func(args string) int {
		return listedThen(args, func() int { return 1 })
	},
	"listed-then-hang": func(args string) int {
		return listedThen(args, hang)
	},
	// Lists nothing, and names no project either.
	"no-project": func(string) int { return 0 },
	"clean-then-hang": func(args string) int {
		if strings.Contains(args, "rev-parse") {
			return hang()
		}

		return 0
	},
	"orphan": func(string) int { return leaveOrphan() },
}

func fakeGit(args []string) int {
	// The process that "orphan" leaves behind.
	if args[0] == "brief" {
		time.Sleep(5 * time.Second)

		return 0
	}

	mode, err := os.ReadFile(fakeMode)
	if err != nil {
		return 1
	}

	if err := os.WriteFile(fakePID, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		return 1
	}

	return fakes[string(mode)](strings.Join(args, " "))
}

func hang() int {
	time.Sleep(time.Hour)

	return 0
}

// listedThen lists a file for the first command, and leaves the next to then.
func listedThen(args string, then func() int) int {
	if strings.Contains(args, "--others") {
		fmt.Println("target/file")

		return 0
	}

	return then()
}

// leaveOrphan starts a process that keeps the output open, and exits.
func leaveOrphan() int {
	self, err := os.Executable()
	if err != nil {
		return 1
	}

	child := exec.Command(self, "-c", "brief") //nolint:gosec,noctx // This binary; it must outlive this process.
	// A process keeps Windows from removing the folder it is in.
	child.Dir = os.TempDir()
	child.Stdout = os.Stdout

	if err := child.Start(); err != nil {
		return 1
	}

	return 0
}

// runGit runs the real Git in dir.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()

	settings := []string{
		"-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "protocol.file.allow=always",
		// After a commit, Git would go on changing the repository in the background.
		"-c", "maintenance.auto=false",
	}
	command := exec.CommandContext(t.Context(), "git", append(settings, args...)...) //nolint:gosec // G204: test input.
	command.Dir = dir

	output, err := command.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, output)
}

// tempDir is a temporary folder under its real path, as a scan reports it.
func tempDir(t *testing.T) string {
	t.Helper()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	return dir
}

// write creates the files below root. A name ending in "/" is a folder, and
// "name=text" is a file holding text.
func write(t *testing.T, root string, entries ...string) {
	t.Helper()

	for _, entry := range entries {
		name, text, _ := strings.Cut(entry, "=")
		path := filepath.Join(root, filepath.FromSlash(name))

		if strings.HasSuffix(name, "/") {
			require.NoError(t, os.MkdirAll(path, 0o750))

			continue
		}

		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(text+"\n"), 0o600))
	}
}

// repository makes a Git repository at dir holding the files, none committed.
func repository(t *testing.T, dir string, entries ...string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(dir, 0o750))
	runGit(t, dir, "init", "--quiet")
	write(t, dir, entries...)
}

// commit commits everything in dir that Git does not ignore.
func commit(t *testing.T, dir string) {
	t.Helper()

	runGit(t, dir, "add", "--all")
	runGit(t, dir, "commit", "--quiet", "--message", "test")
}

// skipWithoutPermissions skips a test that needs a file to be unreadable.
func skipWithoutPermissions(t *testing.T) {
	t.Helper()

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions can't stop this user from reading")
	}
}

// lock takes all permissions from path for the rest of the test.
func lock(t *testing.T, path string) {
	t.Helper()

	require.NoError(t, os.Chmod(path, 0))
	t.Cleanup(func() { assert.NoError(t, os.Chmod(path, 0o700)) }) //nolint:gosec // G302: restores a test folder.
}

// gitCase is a folder that Git is asked about.
type gitCase struct {
	name string
	// setup builds below root and returns the module, relative to it.
	setup func(t *testing.T, root string) string
	// folder is relative to the module.
	folder string
	code   scanner.ReasonCode
	// message is part of the expected message.
	message string
}

func runGitCases(t *testing.T, cases []gitCase) {
	t.Helper()

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			module := filepath.Join(root, tt.setup(t, root))

			project, err := enclosingProject(module)
			require.NoError(t, err)
			require.NotEmpty(t, project)

			reason, err := newGitRunner().check(t.Context(), project, module, filepath.Join(module, tt.folder))

			require.NoError(t, err)
			assert.Equal(t, tt.code, reason.Code, reason.Message)
			assert.Contains(t, reason.Message, tt.message)
		})
	}
}

// inRepository is a setup that makes root a repository holding the files.
func inRepository(entries ...string) func(*testing.T, string) string {
	return func(t *testing.T, root string) string {
		t.Helper()
		repository(t, root, entries...)

		return "."
	}
}

func TestGit_contents(t *testing.T) {
	t.Parallel()

	runGitCases(t, []gitCase{
		{
			name:   "everything ignored passes",
			setup:  inRepository(".gitignore=target/", "target/classes/A.class"),
			folder: "target",
		},
		{
			name:   "empty folder passes",
			setup:  inRepository("target/"),
			folder: "target",
		},
		{
			name:    "no ignore entry",
			setup:   inRepository("target/a.jar"),
			folder:  "target",
			code:    scanner.ReasonNotIgnored,
			message: "contains files Git does not ignore; add `target/` to `.gitignore`",
		},
		{
			name:    "one file left out of the ignore rules",
			setup:   inRepository(".gitignore=target/*.jar", "target/a.jar", "target/notes.txt"),
			folder:  "target",
			code:    scanner.ReasonNotIgnored,
			message: "add `target/`",
		},
		{
			name:    "nested output is named from the module",
			setup:   inRepository("public/build/app.js"),
			folder:  "public/build",
			code:    scanner.ReasonNotIgnored,
			message: "add `public/build/`",
		},
		{
			name: "tracked file inside an ignored folder",
			setup: func(t *testing.T, root string) string {
				t.Helper()
				repository(t, root, ".gitignore=target/", "target/keep.txt", "target/a.jar")
				runGit(t, root, "add", "--force", "target/keep.txt")

				return "."
			},
			folder:  "target",
			code:    scanner.ReasonTracked,
			message: "contains files tracked by Git",
		},
		{
			name: "committed vendor folder",
			setup: func(t *testing.T, root string) string {
				t.Helper()
				repository(t, root, "vendor/lib/lib.go")
				commit(t, root)

				return "."
			},
			folder: "vendor",
			code:   scanner.ReasonTracked,
		},
		{
			name: "module below the project uses its own ignore file",
			setup: func(t *testing.T, root string) string {
				t.Helper()
				repository(t, root, "service/.gitignore=target/", "service/target/a.jar")

				return "service"
			},
			folder: "target",
		},
		{
			name: "module inside an ignored parent folder passes",
			setup: func(t *testing.T, root string) string {
				t.Helper()
				repository(t, root, ".gitignore=scratch/", "scratch/app/target/a.jar")

				return "scratch/app"
			},
			folder: "target",
		},
		{
			// "[x]" as a pattern would also list the neighbour, which is not ignored.
			name:   "a folder name is not read as a pattern",
			setup:  inRepository(".gitignore=cmake-build-\\[x\\]/", "cmake-build-[x]/a.o", "cmake-build-x"),
			folder: "cmake-build-[x]",
		},
		{
			// Only the separate nested-repository check stops this one.
			name: "ignored folder holding a repository with commits passes Git",
			setup: func(t *testing.T, root string) string {
				t.Helper()
				repository(t, root, ".gitignore=build/")
				inner := filepath.Join(root, "build", "dep")
				repository(t, inner, "main.c")
				commit(t, inner)
				write(t, inner, "uncommitted.c")

				return "."
			},
			folder: "build",
		},
	})
}

func TestGit_repositories(t *testing.T) {
	t.Parallel()

	// linked makes a repository with a worktree and a submodule, whose .git
	// entries are files.
	linked := func(t *testing.T, root string) {
		t.Helper()

		library := filepath.Join(root, "library")
		repository(t, library, ".gitignore=target/", "pom.xml")
		commit(t, library)

		main := filepath.Join(root, "main")
		repository(t, main, ".gitignore=target/", "pom.xml")
		runGit(t, main, "submodule", "--quiet", "add", library, "libs/library")
		commit(t, main)
		runGit(t, main, "worktree", "add", "--quiet", filepath.Join(root, "tree"))

		write(t, root, "main/libs/library/target/a.jar", "tree/target/a.jar")
	}

	runGitCases(t, []gitCase{
		{
			name: "worktree",
			setup: func(t *testing.T, root string) string {
				t.Helper()
				linked(t, root)

				return "tree"
			},
			folder: "target",
		},
		{
			name: "submodule",
			setup: func(t *testing.T, root string) string {
				t.Helper()
				linked(t, root)

				return "main/libs/library"
			},
			folder: "target",
		},
		{
			name: "folder that is a submodule",
			setup: func(t *testing.T, root string) string {
				t.Helper()
				linked(t, root)

				return "main/libs"
			},
			folder: "library",
			code:   scanner.ReasonTracked,
		},
		{
			name: "broken .git file",
			setup: func(t *testing.T, root string) string {
				t.Helper()
				write(t, root, ".git=gitdir: /nowhere", "target/a.jar")

				return "."
			},
			folder:  "target",
			code:    scanner.ReasonGitFailed,
			message: "Git check failed: fatal:",
		},
		{
			name: "empty .git folder below a repository",
			setup: func(t *testing.T, root string) string {
				t.Helper()
				repository(t, root, ".gitignore=target/", "app/.git/", "app/target/a.jar")

				return "app"
			},
			folder:  "target",
			code:    scanner.ReasonGitFailed,
			message: "keeps its files in another folder",
		},
		{
			// Plain ls-files succeeds with no output here, though nothing is ignored.
			name: "files kept in an unrelated folder",
			setup: func(t *testing.T, root string) string {
				t.Helper()
				write(t, root, "elsewhere/")
				repository(t, filepath.Join(root, "app"), "target/precious")
				runGit(t, filepath.Join(root, "app"), "config", "core.worktree", filepath.Join(root, "elsewhere"))

				return "app"
			},
			folder:  "target",
			code:    scanner.ReasonGitFailed,
			message: "keeps its files in another folder",
		},
		{
			// The tracked file is listed under its old path, so it looks ignored.
			name: "files kept in a parent folder",
			setup: func(t *testing.T, root string) string {
				t.Helper()

				app := filepath.Join(root, "app")
				repository(t, app, ".gitignore=target/", "target/keep.txt")
				runGit(t, app, "add", "--force", "target/keep.txt")
				runGit(t, app, "config", "core.worktree", root)

				return "app"
			},
			folder:  "target",
			code:    scanner.ReasonGitFailed,
			message: "keeps its files in another folder",
		},
	})
}

func TestGit_unreadableFolder(t *testing.T) {
	t.Parallel()
	skipWithoutPermissions(t)

	root := tempDir(t)
	repository(t, root, ".gitignore=*.jar", "target/sub/a.jar")
	lock(t, filepath.Join(root, "target", "sub"))

	// Git exits 0 and lists nothing here, so the warning must count.
	reason, err := newGitRunner().check(t.Context(), root, root, filepath.Join(root, "target"))

	require.NoError(t, err)
	assert.Equal(t, scanner.ReasonGitFailed, reason.Code)
	assert.Contains(t, reason.Message, "Git check failed: warning:")
}

func TestGit_outsideRepository(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	write(t, root, "target/a.jar")

	project, err := enclosingProject(root)
	require.NoError(t, err)
	require.Empty(t, project)

	// Git itself fails here, as it does for a broken repository.
	reason, err := newGitRunner().check(t.Context(), root, root, filepath.Join(root, "target"))

	require.NoError(t, err)
	assert.Equal(t, scanner.ReasonGitFailed, reason.Code)
}

func TestGit_folderOutsideModule(t *testing.T) {
	t.Parallel()

	root := tempDir(t)

	for name, folder := range map[string]string{
		"the module itself": root,
		"its parent":        filepath.Dir(root),
		"not comparable":    "relative",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			reason, err := newGitRunner().check(t.Context(), root, root, folder)

			require.NoError(t, err)
			assert.Equal(t, scanner.ReasonGitFailed, reason.Code)
		})
	}
}

func TestGit_inheritedVariables(t *testing.T) {
	other := tempDir(t)
	repository(t, other, ".gitignore=*")

	root := tempDir(t)
	repository(t, root, "target/a.jar")

	// With this alone, Git would ask the other repository and list nothing.
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	t.Setenv("GIT_ICASE_PATHSPECS", "1")

	reason, err := newGitRunner().check(t.Context(), root, root, filepath.Join(root, "target"))

	require.NoError(t, err)
	assert.Equal(t, scanner.ReasonNotIgnored, reason.Code, reason.Message)
}

func TestGit_environment(t *testing.T) {
	t.Parallel()

	got := gitEnvironment([]string{"PATH=/bin", "GIT_DIR=/x", "git_work_tree=/y", "GIT_CONFIG_NOSYSTEM=1"})

	assert.Equal(t, []string{
		"PATH=/bin", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_LITERAL_PATHSPECS=1", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C",
	}, got)
}

func TestGit_redirectingVariablesAreListed(t *testing.T) {
	t.Parallel()

	output, err := exec.CommandContext(t.Context(), "git", "rev-parse", "--local-env-vars").Output()
	require.NoError(t, err)

	assert.Subset(t, redirectingVariables, strings.Fields(string(output)))
}

func TestGit_anotherOwner(t *testing.T) {
	root := tempDir(t)
	repository(t, root, ".gitignore=target/", "target/a.jar")

	// Git's own switch for testing its refusal of other users' repositories.
	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "1")

	reason, err := newGitRunner().check(t.Context(), root, root, filepath.Join(root, "target"))

	require.NoError(t, err)
	assert.Equal(t, scanner.ReasonGitFailed, reason.Code)
	assert.Contains(t, reason.Message, "dubious ownership")
}

func TestGit_notInstalled(t *testing.T) {
	root := tempDir(t)
	t.Setenv("PATH", t.TempDir())

	reason, err := newGitRunner().check(t.Context(), root, root, filepath.Join(root, "target"))

	require.NoError(t, err)
	assert.Equal(t, scanner.ReasonGitMissing, reason.Code)
	assert.Equal(t, "in a Git project, but Git is not installed", reason.Message)
}

func TestGit_repositoryCannotRunAProgram(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("the program is a shell script")
	}

	root := tempDir(t)
	repository(t, root, ".gitignore=target/", "target/a.jar")

	marker := filepath.Join(root, "ran")
	hook := filepath.Join(root, "hook.sh")
	//nolint:gosec // G306: the hook must be executable.
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o700))
	runGit(t, root, "config", "core.fsmonitor", hook)

	reason, err := newGitRunner().check(t.Context(), root, root, filepath.Join(root, "target"))

	require.NoError(t, err)
	assert.Empty(t, reason.Code, reason.Message)
	assert.NoFileExists(t, marker)
}

// fake is a runner whose Git is this test binary, playing mode in the returned
// folder.
func fake(t *testing.T, mode string) (gitRunner, string) {
	t.Helper()

	self, err := os.Executable()
	require.NoError(t, err)

	root := tempDir(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, fakeMode), []byte(mode), 0o600))

	return gitRunner{program: self, timeout: time.Minute, waitDelay: time.Second}, root
}

func TestGit_answers(t *testing.T) {
	t.Parallel()

	const quick = 2 * time.Second

	tests := []struct {
		mode    string
		timeout time.Duration
		code    scanner.ReasonCode
		message string
	}{
		{mode: "endless", code: scanner.ReasonTracked},
		{mode: "line-then-hang", code: scanner.ReasonTracked},
		{mode: "warning-then-hang", code: scanner.ReasonGitFailed, message: "Git check failed: warning: first"},
		{mode: "hang", timeout: quick, code: scanner.ReasonGitFailed, message: "no answer within 2s"},
		{mode: "silent-failure", code: scanner.ReasonGitFailed, message: "exit status 1"},
		{mode: "blank-warning", code: scanner.ReasonGitFailed},
		{mode: "listed-then-failure", code: scanner.ReasonGitFailed, message: "exit status 1"},
		{mode: "listed-then-hang", timeout: quick, code: scanner.ReasonGitFailed, message: "no answer within"},
		{mode: "no-project", code: scanner.ReasonGitFailed, message: "git did not name the project"},
		{mode: "clean-then-hang", timeout: quick, code: scanner.ReasonGitFailed, message: "no answer within"},
		{mode: "orphan", code: scanner.ReasonGitFailed, message: "WaitDelay expired"},
	}

	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			t.Parallel()

			runner, root := fake(t, tt.mode)
			if tt.timeout != 0 {
				runner.timeout = tt.timeout
			}

			started := time.Now()

			reason, err := runner.check(t.Context(), root, root, filepath.Join(root, "target"))

			require.NoError(t, err)
			assert.Equal(t, tt.code, reason.Code, reason.Message)
			assert.Contains(t, reason.Message, tt.message)
			assert.Less(t, time.Since(started), 20*time.Second)
		})
	}
}

//nolint:paralleltest // Counts goroutines, so no other test may be running.
func TestGit_stoppingLeavesNothingBehind(t *testing.T) {
	runner, root := fake(t, "line-then-hang")

	before := runtime.NumGoroutine()

	answer, err := runner.run(t.Context(), root, "ls-files")

	require.NoError(t, err)
	assert.Equal(t, "target/file\n", string(answer.stdout))

	for deadline := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > before && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}

	assert.LessOrEqual(t, runtime.NumGoroutine(), before)

	if runtime.GOOS == "windows" {
		return
	}

	text, err := os.ReadFile(filepath.Join(root, fakePID)) //nolint:gosec // G304: a test folder.
	require.NoError(t, err)

	number, err := strconv.Atoi(string(text))
	require.NoError(t, err)

	process, err := os.FindProcess(number)
	require.NoError(t, err)
	// Signal 0 only asks whether the process is there.
	assert.Error(t, process.Signal(syscall.Signal(0)))
}

func TestGit_cancelled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		mode string
	}{
		{name: "while listing", mode: "hang"},
		{name: "while explaining", mode: "listed-then-hang"},
		{name: "while confirming the project", mode: "clean-then-hang"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runner, root := fake(t, tt.mode)

			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()

			reason, err := runner.check(ctx, root, root, filepath.Join(root, "target"))

			require.ErrorIs(t, err, context.DeadlineExceeded)
			assert.Zero(t, reason)
		})
	}
}

func TestGit_enclosingProject(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	write(t, root, "folder/.git/", "folder/a/b/", "file/.git=gitdir: x", "file/a/", "plain/")

	tests := []struct {
		dir  string
		want string
	}{
		{dir: "folder", want: "folder"},
		{dir: "folder/a/b", want: "folder"},
		{dir: "file/a", want: "file"},
		{dir: "plain"},
	}

	for _, tt := range tests {
		t.Run(tt.dir, func(t *testing.T) {
			t.Parallel()

			got, err := enclosingProject(filepath.Join(root, tt.dir))

			require.NoError(t, err)

			if tt.want == "" {
				assert.Empty(t, got)
			} else {
				assert.Equal(t, filepath.Join(root, tt.want), got)
			}
		})
	}
}

func TestGit_enclosingProjectUnreadable(t *testing.T) {
	t.Parallel()
	skipWithoutPermissions(t)

	root := tempDir(t)
	write(t, root, "app/")
	lock(t, filepath.Join(root, "app"))

	got, err := enclosingProject(filepath.Join(root, "app"))

	require.ErrorContains(t, err, "looking for a Git project")
	assert.Empty(t, got)
}
