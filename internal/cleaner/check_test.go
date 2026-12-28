package cleaner

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

// folderIn is the folder at path below the module, which is below root.
func folderIn(root, module, path string, types ...string) scanner.Folder {
	dir := filepath.Join(root, module)

	return scanner.Folder{Module: dir, Path: filepath.Join(dir, filepath.FromSlash(path)), Types: types}
}

func requiring(f scanner.Folder) scanner.Folder {
	f.RequiresGit = true

	return f
}

// assertSkipped checks that the verdict keeps the folder, and says why.
func assertSkipped(t *testing.T, got scanner.Verdict, code scanner.ReasonCode, message string) {
	t.Helper()

	assert.Equal(t, scanner.StatusSkipped, got.Status)
	assert.Equal(t, code, got.Reason.Code, got.Reason.Message)
	assert.Contains(t, got.Reason.Message, message)
	assert.Zero(t, got.Size)
	assert.Zero(t, got.LastChanged)
}

// checkCase is a folder, what surrounds it, and the verdict on it. A case
// without a code is eligible.
type checkCase struct {
	name    string
	git     bool
	tree    []string
	setup   func(t *testing.T, root string)
	folder  func(root string) scanner.Folder
	code    scanner.ReasonCode
	message string
}

// gitVerdicts are decided by Git, or by the lack of it.
func gitVerdicts() []checkCase {
	return []checkCase{
		{
			name:   "ignored in a Git project",
			git:    true,
			tree:   []string{".gitignore=target/", "target/a.jar"},
			folder: func(root string) scanner.Folder { return folderIn(root, ".", "target", "maven") },
		},
		{
			name:   "type that requires Git, inside it",
			git:    true,
			tree:   []string{".gitignore=build/", "build/a.o"},
			folder: func(root string) scanner.Folder { return requiring(folderIn(root, ".", "build", "make")) },
		},
		{
			name:   "outside Git",
			tree:   []string{"target/a.jar"},
			folder: func(root string) scanner.Folder { return folderIn(root, ".", "target", "maven") },
		},
		{
			name:    "not ignored",
			git:     true,
			tree:    []string{"target/a.jar"},
			folder:  func(root string) scanner.Folder { return folderIn(root, ".", "target", "maven") },
			code:    scanner.ReasonNotIgnored,
			message: "add `target/` to `.gitignore`",
		},
		{
			name: "tracked file inside an ignored folder",
			git:  true,
			tree: []string{".gitignore=target/", "target/keep.txt"},
			setup: func(t *testing.T, root string) {
				t.Helper()
				runGit(t, root, "add", "--force", "target/keep.txt")
			},
			folder:  func(root string) scanner.Folder { return folderIn(root, ".", "target", "maven") },
			code:    scanner.ReasonTracked,
			message: "contains files tracked by Git",
		},
		{
			name: "committed vendor folder",
			git:  true,
			tree: []string{"vendor/lib/lib.go"},
			setup: func(t *testing.T, root string) {
				t.Helper()
				commit(t, root)
			},
			folder: func(root string) scanner.Folder { return folderIn(root, ".", "vendor", "go") },
			code:   scanner.ReasonTracked,
		},
		{
			name:    "broken .git file",
			tree:    []string{".git=gitdir: /nowhere", "target/a.jar"},
			folder:  func(root string) scanner.Folder { return folderIn(root, ".", "target", "maven") },
			code:    scanner.ReasonGitFailed,
			message: "Git check failed: fatal:",
		},
		{
			name:    "type that requires Git, outside it",
			tree:    []string{"build/a.o"},
			folder:  func(root string) scanner.Folder { return requiring(folderIn(root, ".", "build", "make")) },
			code:    scanner.ReasonRequiresGit,
			message: "outside Git, and `make` has no fixed output folder",
		},
		{
			name: "one of several types requires Git, outside it",
			tree: []string{"build/a.o"},
			folder: func(root string) scanner.Folder {
				return requiring(folderIn(root, ".", "build", "gradle", "cmake"))
			},
			code:    scanner.ReasonRequiresGit,
			message: "outside Git, and one of `gradle`, `cmake` has no fixed output folder",
		},
	}
}

// nestedVerdicts hold another repository.
func nestedVerdicts() []checkCase {
	return []checkCase{
		{
			name: "repository deep inside an ignored folder",
			git:  true,
			tree: []string{".gitignore=build/", "build/_deps/x/.git/HEAD", "build/a.o"},
			folder: func(root string) scanner.Folder {
				return folderIn(root, ".", "build", "cmake")
			},
			code:    scanner.ReasonNestedRepo,
			message: "contains another Git repository at `_deps/x`",
		},
		{
			name: "vendor folder that is a repository",
			git:  true,
			tree: []string{".gitignore=vendor/"},
			setup: func(t *testing.T, root string) {
				t.Helper()
				repository(t, filepath.Join(root, "vendor"), "lib.php")
				commit(t, filepath.Join(root, "vendor"))
			},
			folder:  func(root string) scanner.Folder { return folderIn(root, ".", "vendor", "php") },
			code:    scanner.ReasonNestedRepo,
			message: "is itself a Git repository",
		},
		{
			name:    ".git file, outside Git",
			tree:    []string{"target/sub/.git=gitdir: /nowhere"},
			folder:  func(root string) scanner.Folder { return folderIn(root, ".", "target", "maven") },
			code:    scanner.ReasonNestedRepo,
			message: "contains another Git repository at `sub`",
		},
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()

	for _, tt := range append(gitVerdicts(), nestedVerdicts()...) {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			if tt.git {
				repository(t, root, tt.tree...)
			} else {
				write(t, root, tt.tree...)
			}

			if tt.setup != nil {
				tt.setup(t, root)
			}

			folder := tt.folder(root)

			got, err := New().Check(t.Context(), folder)

			require.NoError(t, err)

			if tt.code != "" {
				assertSkipped(t, got, tt.code, tt.message)

				return
			}

			assert.Equal(t, scanner.StatusEligible, got.Status)
			assert.Zero(t, got.Reason)
			assert.Positive(t, got.Size)
			assert.WithinDuration(t, time.Now(), got.LastChanged, time.Minute)
		})
	}
}

func TestCheck_measures(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	write(t, root, "target/a=12345", "target/sub/b=123")

	changed := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	require.NoError(t, os.Chtimes(filepath.Join(root, "target", "sub", "b"), changed, changed))

	got, err := New().Check(t.Context(), folderIn(root, ".", "target", "maven"))

	require.NoError(t, err)
	assert.Equal(t, int64(10), got.Size)
	assert.True(t, changed.Equal(got.LastChanged), got.LastChanged)
}

// The "Outside Git" column of the built-in mappings in docs/PRD.md.
func TestCheck_everyMappingOutsideGit(t *testing.T) {
	t.Parallel()

	const allowed, skipped = true, false

	column := map[string]bool{
		"maven": allowed, "gradle": allowed, "rust": allowed, "dotnet": allowed,
		"zig": allowed, "nextjs": allowed, "nuxt": allowed, "vite": allowed,
		"angular": allowed, "laravel": allowed, "flutter": allowed, "python": allowed,
		"node": allowed, "php": allowed, "go": skipped, "cmake": skipped,
		"meson": skipped, "make": skipped, "vcpkg": allowed, "odin": skipped,
	}

	mappings, err := mapping.BuiltIn()
	require.NoError(t, err)
	require.Len(t, mappings, len(column))

	for _, m := range mappings {
		t.Run(m.Name, func(t *testing.T) {
			t.Parallel()

			want, known := column[m.Name]
			require.True(t, known)

			for _, path := range append(append([]string{}, m.Outputs...), m.Dependencies...) {
				// Windows allows no "*" in a name.
				path = strings.ReplaceAll(path, "*", "any")
				root := tempDir(t)
				write(t, root, path+"/file")

				folder := folderIn(root, ".", path, m.Name)
				folder.RequiresGit = m.RequireGit

				got, err := New().Check(t.Context(), folder)

				require.NoError(t, err)

				if want == allowed {
					assert.Equal(t, scanner.StatusEligible, got.Status, path)
				} else {
					assertSkipped(t, got, scanner.ReasonRequiresGit, "`"+m.Name+"`")
				}
			}
		})
	}
}

func TestCheck_gitNotInstalled(t *testing.T) {
	root := tempDir(t)
	write(t, root, ".git/", "target/a.jar")
	t.Setenv("PATH", t.TempDir())

	got, err := New().Check(t.Context(), folderIn(root, ".", "target", "maven"))

	require.NoError(t, err)
	assertSkipped(t, got, scanner.ReasonGitMissing, "in a Git project, but Git is not installed")
}

func TestCheck_inheritedGitDir(t *testing.T) {
	other := tempDir(t)
	repository(t, other, ".gitignore=*")

	root := tempDir(t)
	repository(t, root, "target/a.jar")

	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))

	got, err := New().Check(t.Context(), folderIn(root, ".", "target", "maven"))

	require.NoError(t, err)
	assertSkipped(t, got, scanner.ReasonNotIgnored, "target/")
}

func TestCheck_unreadable(t *testing.T) {
	t.Parallel()
	skipWithoutPermissions(t)

	tests := []struct {
		name string
		// locked is the folder that can't be read.
		locked string
		git    bool
		code   scanner.ReasonCode
	}{
		{name: "inside the folder", locked: "app/target/sub", code: scanner.ReasonUnreadable},
		// Git warns first, so its check decides.
		{name: "inside the folder, in a Git project", locked: "app/target/sub", git: true, code: scanner.ReasonGitFailed},
		{name: "the module", locked: "app", code: scanner.ReasonGitFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			if tt.git {
				repository(t, root, ".gitignore=*.jar")
			}

			write(t, root, "app/target/sub/a.jar")
			lock(t, filepath.Join(root, filepath.FromSlash(tt.locked)))

			got, err := New().Check(t.Context(), folderIn(root, "app", "target", "maven"))

			require.NoError(t, err)
			assertSkipped(t, got, tt.code, "")
		})
	}
}

func TestCheck_folderGone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		git    bool
		folder func(root string) scanner.Folder
	}{
		{
			name:   "outside Git",
			folder: func(root string) scanner.Folder { return folderIn(root, ".", "target", "maven") },
		},
		{
			name:   "in a Git project",
			git:    true,
			folder: func(root string) scanner.Folder { return folderIn(root, ".", "target", "maven") },
		},
		{
			name:   "before it could be skipped",
			folder: func(root string) scanner.Folder { return requiring(folderIn(root, ".", "build", "make")) },
		},
		{
			name:   "with its module",
			git:    true,
			folder: func(root string) scanner.Folder { return folderIn(root, "gone", "target", "maven") },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			if tt.git {
				repository(t, root)
			}

			got, err := New().Check(t.Context(), tt.folder(root))

			require.ErrorIs(t, err, fs.ErrNotExist)
			assert.Zero(t, got)
		})
	}
}

// cancelledAfter is a context that is cancelled once Err has been asked a
// number of times.
type cancelledAfter struct {
	context.Context //nolint:containedctx // This type is a context.
	left            int
}

func (c *cancelledAfter) Err() error {
	if c.left == 0 {
		return context.Canceled
	}

	c.left--

	return nil
}

func TestCheck_cancelled(t *testing.T) {
	t.Parallel()

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	t.Run("before the check", func(t *testing.T) {
		t.Parallel()

		root := tempDir(t)
		// Without the first look at the context, this would get a verdict.
		write(t, root, "build/a.o")

		got, err := New().Check(cancelled, requiring(folderIn(root, ".", "build", "make")))

		require.ErrorIs(t, err, context.Canceled)
		assert.Zero(t, got)
	})

	t.Run("while Git runs", func(t *testing.T) {
		t.Parallel()

		runner, root := fake(t, "hang")
		write(t, root, ".git/", "target/a.jar")

		ctx, stop := context.WithTimeout(t.Context(), 2*time.Second)
		defer stop()

		got, err := (&Checker{git: runner}).Check(ctx, folderIn(root, ".", "target", "maven"))

		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Zero(t, got)
	})

	// Cancels at each look at the context in turn, from the first one until the
	// check gets to the end.
	t.Run("at any point outside Git", func(t *testing.T) {
		t.Parallel()

		root := tempDir(t)
		write(t, root, "target/a.jar")

		for looks := range 100 {
			ctx := &cancelledAfter{Context: t.Context(), left: looks}

			got, err := New().Check(ctx, folderIn(root, ".", "target", "maven"))
			if err == nil {
				require.Equal(t, scanner.StatusEligible, got.Status)
				require.Greater(t, looks, 1)

				return
			}

			require.ErrorIs(t, err, context.Canceled, "after %d looks", looks)
			require.Zero(t, got)
		}

		t.Fatal("the check never finished")
	})
}

// The scanner calls one Checker from several goroutines.
func TestCheck_concurrent(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	repository(t, root, ".gitignore=ignored/", "ignored/a", "kept/b")

	checker := New()
	want := map[string]scanner.Status{"ignored": scanner.StatusEligible, "kept": scanner.StatusSkipped}

	var wait sync.WaitGroup

	for range 4 {
		for name, status := range want {
			wait.Go(func() {
				got, err := checker.Check(t.Context(), folderIn(root, ".", name, "maven"))

				if assert.NoError(t, err) {
					assert.Equal(t, status, got.Status, name)
				}
			})
		}
	}

	wait.Wait()
}
