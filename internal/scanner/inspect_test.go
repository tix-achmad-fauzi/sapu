package scanner

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeSize creates a file of size bytes at name, below root, written with "/".
func writeSize(t *testing.T, root, name string, size int) {
	t.Helper()

	target := filepath.Join(root, filepath.FromSlash(name))

	require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o750))
	require.NoError(t, os.WriteFile(target, []byte(strings.Repeat("x", size)), 0o600))
}

// bareRepository runs a real "git init --bare" at dir, without the developer's
// Git settings or inherited variables.
func bareRepository(t *testing.T, dir string) {
	t.Helper()

	command := exec.CommandContext(t.Context(), "git", "init", "--bare", "--quiet", dir) //nolint:gosec // a test folder
	command.Env = slices.DeleteFunc(os.Environ(), func(variable string) bool {
		return strings.HasPrefix(variable, "GIT_")
	})
	command.Env = append(command.Env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")

	out, err := command.CombinedOutput()
	require.NoError(t, err, string(out))
}

// hookContext runs hook each time Inspect asks whether to go on, which it does
// once for the folder and once for every entry, so that a test can act in the
// middle of a walk.
type hookContext struct {
	context.Context //nolint:containedctx // a test double has to wrap a context
	calls           int
	hook            func(call int) error
}

func (c *hookContext) Err() error {
	c.calls++

	return c.hook(c.calls)
}

func TestInspect_measures(t *testing.T) {
	t.Parallel()

	base := time.Date(2026, 4, 20, 8, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		files map[string]int
		// dirs are folders to create empty.
		dirs      []string
		hardLinks map[string]string
		// hours moves an entry's time that many hours after base. "." is the
		// folder itself.
		hours    map[string]int
		wantSize int64
		wantHour int
	}{
		{
			name:     "files in nested folders are summed",
			files:    map[string]int{"a": 10, "sub/b": 5, "sub/deep/c": 1},
			hours:    map[string]int{"sub/b": 3},
			wantSize: 16,
			wantHour: 3,
		},
		{
			name:     "the folder's own time is ignored when it has entries",
			files:    map[string]int{"a": 2},
			hours:    map[string]int{".": 10},
			wantSize: 2,
		},
		{
			name:     "a subfolder's time counts",
			files:    map[string]int{"sub/a": 2},
			hours:    map[string]int{"sub": 5},
			wantSize: 2,
			wantHour: 5,
		},
		{
			name:     "an empty folder uses its own time",
			hours:    map[string]int{".": 1},
			wantHour: 1,
		},
		{
			name:     "a folder holding only folders has no size",
			dirs:     []string{"a/b"},
			hours:    map[string]int{"a/b": 2},
			wantHour: 2,
		},
		{
			name:      "a hard-linked file is counted under each name",
			files:     map[string]int{"a": 7},
			hardLinks: map[string]string{"b": "a"},
			wantSize:  14,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := tempDir(t)
			for name, size := range tt.files {
				writeSize(t, dir, name, size)
			}

			for _, name := range tt.dirs {
				require.NoError(t, os.MkdirAll(filepath.Join(dir, filepath.FromSlash(name)), 0o750))
			}

			for name, target := range tt.hardLinks {
				require.NoError(t, os.Link(filepath.Join(dir, target), filepath.Join(dir, name)))
			}

			// Set the times last, as creating an entry changes its parent's.
			require.NoError(t, filepath.WalkDir(dir, func(current string, _ fs.DirEntry, walkErr error) error {
				require.NoError(t, walkErr)

				rel, err := filepath.Rel(dir, current)
				require.NoError(t, err)

				at := base.Add(time.Duration(tt.hours[filepath.ToSlash(rel)]) * time.Hour)

				return os.Chtimes(current, at, at) //nolint:gosec // the test made this tree
			}))

			got, err := Inspect(t.Context(), dir)

			require.NoError(t, err)
			assert.Equal(t, tt.wantSize, got.Size)
			assert.WithinDuration(t, base.Add(time.Duration(tt.wantHour)*time.Hour), got.LastChanged, 0)
			assert.Empty(t, got.NestedGit)
		})
	}
}

func TestInspect_nestedGit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tree []string
		want string
	}{
		{name: "no repository", tree: []string{"a/", "b/.gitignore", "gitdir/", "c.git/"}},
		{name: "the folder itself", tree: []string{".git/"}, want: "."},
		{name: "a .git file, as in a worktree or submodule", tree: []string{".git"}, want: "."},
		{name: "deep inside", tree: []string{"_deps/fmt-src/.git/config"}, want: "_deps/fmt-src"},
		{name: "the first in walk order", tree: []string{"b/.git/", "a/c/.git/", "d/.git"}, want: "a/c"},
		{name: "in capitals", tree: []string{".GIT/"}, want: "."},
		{name: "in mixed case, deep inside", tree: []string{"a/b/.Git"}, want: "a/b"},
		{name: "a bare repository in lower case", tree: []string{"a/head", "a/objects/", "a/refs/"}, want: "a"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := tempDir(t)
			writeSize(t, dir, "0-first", 3)
			makeTree(t, dir, tt.tree...)

			got, err := Inspect(t.Context(), dir)

			require.NoError(t, err)

			if tt.want == "" {
				assert.Empty(t, got.NestedGit)
				assert.Equal(t, int64(3), got.Size)

				return
			}

			assert.Equal(t, Inspection{NestedGit: filepath.FromSlash(tt.want)}, got)
		})
	}
}

func TestInspect_bare(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		at   string
		want string
	}{
		{name: "the folder itself", at: ".", want: "."},
		{name: "deep inside", at: "_deps/cache/fmt.git", want: "_deps/cache/fmt.git"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := filepath.Join(tempDir(t), "target")
			writeSize(t, dir, "0-first", 3)
			bareRepository(t, filepath.Join(dir, filepath.FromSlash(tt.at)))

			got, err := Inspect(t.Context(), dir)

			require.NoError(t, err)
			assert.Equal(t, Inspection{NestedGit: filepath.FromSlash(tt.want)}, got)
		})
	}
}

// A folder that only looks a little like a bare repository is measured.
func TestInspect_notBare(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tree []string
	}{
		{name: "HEAD alone", tree: []string{"HEAD"}},
		{name: "HEAD without refs", tree: []string{"HEAD", "objects/"}},
		{name: "HEAD without objects", tree: []string{"HEAD", "refs/"}},
		{name: "objects and refs without HEAD", tree: []string{"objects/", "refs/"}},
		{name: "objects is a file", tree: []string{"HEAD", "objects", "refs/"}},
		{name: "refs is a file", tree: []string{"HEAD", "objects/", "refs"}},
		{name: "HEAD is a folder", tree: []string{"HEAD/", "objects/", "refs/"}},
		{name: "the three are not side by side", tree: []string{"HEAD", "a/objects/", "a/refs/"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := tempDir(t)
			writeSize(t, dir, "data", 5)
			makeTree(t, dir, tt.tree...)

			got, err := Inspect(t.Context(), dir)

			require.NoError(t, err)
			assert.Empty(t, got.NestedGit)
			assert.Equal(t, int64(5), got.Size)
			assert.False(t, got.LastChanged.IsZero())
		})
	}
}

func TestInspect_links(t *testing.T) {
	t.Parallel()

	t.Run("links are not followed", func(t *testing.T) {
		t.Parallel()

		base := tempDir(t)
		writeSize(t, base, "outside/big", 100)
		makeTree(t, base, "outside/.git/", "dir/")
		writeSize(t, base, "dir/own", 4)
		link(t, base, "outside", "dir/folder")
		link(t, base, filepath.Join("outside", "big"), "dir/file")
		link(t, base, "gone", "dir/broken")

		got, err := Inspect(t.Context(), filepath.Join(base, "dir"))

		require.NoError(t, err)
		assert.Empty(t, got.NestedGit)
		assert.Equal(t, int64(4), got.Size)
	})

	t.Run("a link named .git counts as a repository", func(t *testing.T) {
		t.Parallel()

		base := tempDir(t)
		makeTree(t, base, "dir/")
		link(t, base, "gone", "dir/.git")

		got, err := Inspect(t.Context(), filepath.Join(base, "dir"))

		require.NoError(t, err)
		assert.Equal(t, ".", got.NestedGit)
	})

	for _, name := range []string{"objects", "refs"} {
		t.Run("a bare repository whose "+name+" is a link", func(t *testing.T) {
			t.Parallel()

			base := tempDir(t)
			repository := filepath.Join(base, "dir")
			bareRepository(t, repository)

			// Git still takes it for a repository with the folder moved away.
			require.NoError(t, os.Rename(filepath.Join(repository, name), filepath.Join(base, name)))
			link(t, base, name, filepath.Join("dir", name))

			got, err := Inspect(t.Context(), repository)

			require.NoError(t, err)
			assert.Equal(t, Inspection{NestedGit: "."}, got)
		})
	}

	t.Run("a link named HEAD counts in a bare repository", func(t *testing.T) {
		t.Parallel()

		base := tempDir(t)
		makeTree(t, base, "dir/objects/", "dir/refs/")
		link(t, base, "gone", "dir/HEAD")

		got, err := Inspect(t.Context(), filepath.Join(base, "dir"))

		require.NoError(t, err)
		assert.Equal(t, ".", got.NestedGit)
	})
}

func TestInspect_notAFolder(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		target   string
		wantGone bool
		want     string
	}{
		{name: "missing", target: "gone", wantGone: true, want: "inspecting"},
		{name: "a file", target: "file", want: "is not a folder"},
		{name: "a link to a folder", target: "alias", want: "is not a folder"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := tempDir(t)
			makeTree(t, base, "file", "real/content")
			link(t, base, "real", "alias")

			got, err := Inspect(t.Context(), filepath.Join(base, tt.target))

			require.ErrorContains(t, err, tt.want)
			assert.Equal(t, tt.wantGone, errors.Is(err, fs.ErrNotExist))
			assert.Zero(t, got)
		})
	}
}

func TestInspect_cancelled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// after is the number of entries visited before the cancellation.
		after int
	}{
		{name: "before the walk", after: 0},
		{name: "during the walk", after: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := tempDir(t)
			makeTree(t, dir, "a", "b", "c", "d/.git/")

			ctx := &hookContext{Context: t.Context(), hook: func(call int) error {
				if call > tt.after {
					return context.Canceled
				}

				return nil
			}}

			got, err := Inspect(ctx, dir)

			require.ErrorIs(t, err, context.Canceled)
			assert.Zero(t, got)
			assert.Equal(t, tt.after+1, ctx.calls, "the walk goes on after being cancelled")
		})
	}
}

// Removing entries while the walk runs relies on Unix, where an entry is only
// examined after the folder has been listed.
func TestInspect_vanishing(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Windows examines entries while listing them")
	}

	tests := []struct {
		name     string
		remove   string
		wantGone bool
		want     string
	}{
		{name: "something inside", remove: "a", want: "contents changed while reading"},
		{name: "the folder itself", remove: ".", wantGone: true, want: "inspecting folder"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := filepath.Join(tempDir(t), "target")
			makeTree(t, dir, "a", "b")

			// The second call is for "a", once the folder has been listed.
			ctx := &hookContext{Context: t.Context(), hook: func(call int) error {
				if call == 2 {
					require.NoError(t, os.RemoveAll(filepath.Join(dir, tt.remove)))
				}

				return nil
			}}

			got, err := Inspect(ctx, dir)

			require.ErrorContains(t, err, tt.want)
			assert.Equal(t, tt.wantGone, errors.Is(err, fs.ErrNotExist))
			assert.Zero(t, got)
		})
	}
}

func TestInspect_forbidden(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tree []string
		// modes changes the permissions of folders, "." being the folder itself.
		modes   map[string]os.FileMode
		wantGit string
	}{
		{name: "the folder itself", tree: []string{"a"}, modes: map[string]os.FileMode{".": 0}},
		{name: "a folder inside", tree: []string{"locked/", "z"}, modes: map[string]os.FileMode{"locked": 0}},
		{
			name:  "entries that can be listed but not examined",
			tree:  []string{"listed/file"},
			modes: map[string]os.FileMode{"listed": 0o400},
		},
		{
			name:    "a repository after an unreadable folder",
			tree:    []string{"a/", "b/.git/"},
			modes:   map[string]os.FileMode{"a": 0},
			wantGit: "b",
		},
		{
			name:    "a repository that can only be listed",
			tree:    []string{"listed/a", "listed/.git/"},
			modes:   map[string]os.FileMode{"listed": 0o400},
			wantGit: "listed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if runtime.GOOS == "windows" || os.Geteuid() == 0 {
				t.Skip("folder permissions are not enforced")
			}

			dir := filepath.Join(tempDir(t), "target")
			makeTree(t, dir, tt.tree...)

			for _, name := range slices.Sorted(maps.Keys(tt.modes)) {
				restrict(t, filepath.Join(dir, name), tt.modes[name])
			}

			got, err := Inspect(t.Context(), dir)

			if tt.wantGit != "" {
				require.NoError(t, err)
				assert.Equal(t, Inspection{NestedGit: tt.wantGit}, got)

				return
			}

			require.ErrorIs(t, err, fs.ErrPermission)
			require.ErrorContains(t, err, "inspecting "+dir)
			assert.Zero(t, got)
		})
	}
}

// The folder is closed only when the walk reaches HEAD, so that looking for its
// siblings is the first thing to fail.
func TestInspect_bareUnreadable(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("folder permissions are not enforced")
	}

	dir := filepath.Join(tempDir(t), "target")
	makeTree(t, dir, "HEAD", "objects/", "refs/")

	// The second call is for HEAD, which sorts first.
	ctx := &hookContext{Context: t.Context(), hook: func(call int) error {
		if call == 2 {
			restrict(t, dir, 0)
		}

		return nil
	}}

	got, err := Inspect(ctx, dir)

	require.ErrorIs(t, err, fs.ErrPermission)
	require.ErrorContains(t, err, filepath.Join(dir, "objects"))
	assert.Zero(t, got)
}

// restrict changes the permissions of a folder until the test ends.
func restrict(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()

	require.NoError(t, os.Chmod(dir, mode))
	t.Cleanup(func() {
		assert.NoError(t, os.Chmod(dir, 0o700)) //nolint:gosec // a folder needs the execute bit to be removed
	})
}
