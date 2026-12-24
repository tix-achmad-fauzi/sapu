package scanner

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

// walked walks root with limit listers and returns what was found.
func walked(t *testing.T, root string, mappings []mapping.Mapping, limit int) ([]Folder, []Problem) {
	t.Helper()

	matcher := newMatcher(mappings)
	require.NoError(t, matcher.walk(t.Context(), root, limit))

	return matcher.result()
}

// variedTree creates copies of a project that exercises every rule of the walk,
// with mappings of its own besides the built-in ones.
func variedTree(t *testing.T, root string, copies int) []mapping.Mapping {
	t.Helper()

	for i := range copies {
		dir := filepath.Join(root, fmt.Sprintf("copy-%02d", i))

		makeTree(t, dir,
			// Three modules above one folder, of which the nearest is its module.
			"far.txt", "a/mid.txt", "a/b/near.txt", "a/b/out/",
			// Matched folders are not entered, nor are Git's own.
			"pom.xml", "target/classes/pom.xml", "target/classes/target/", ".git/pom.xml", ".git/target/",
			// A folder two levels below its module, claimed by two types.
			"laravel/artisan", "laravel/public/pubspec.yaml", "laravel/public/build/", "laravel/public/css/x/",
			// The same, when the folder in between is itself a match.
			"site/site.txt", "site/artisan", "site/public/build/", "site/public/pubspec.yaml",
			"web/package.json", "web/node_modules/dep/package.json", "web/node_modules/dep/node_modules/",
			"native/CMakeLists.txt", "native/cmake-build-debug/", "native/cmake-build-release/",
			"deep/x/y/z/Cargo.toml", "deep/x/y/z/target/",
			"plain/a/b/", "plain/c/", "linked/",
		)
		link(t, dir, "web", filepath.Join("linked", "web"))
		link(t, dir, ".", filepath.Join("linked", "loop"))
		link(t, dir, "target", filepath.Join("plain", "target"))
	}

	// Where permissions count, some folders can't be read.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		for _, name := range []string{"copy-00/plain/c", "copy-01/laravel/public", "copy-02/web"} {
			forbid(t, filepath.Join(root, filepath.FromSlash(name)))
		}
	}

	built := builtIn(t)

	return append(built,
		build("far", "far.txt", "a/b/out"),
		build("mid", "mid.txt", "b/out"),
		build("near", "near.txt", "out"),
		build("site", "site.txt", "public"),
	)
}

// Run with -race: the listers are scheduled differently on every run.
func TestWalk_matchesOneLister(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	mappings := variedTree(t, root, 6)
	folders, problems := walked(t, root, mappings, 1)

	// The result that the others are compared with is right in itself.
	nearest := folder(filepath.Join(root, "copy-03", "a", "b"), "out", KindBuild, "far", "mid", "near")
	assert.Contains(t, folders, proven("near.txt", nearest))

	site := folder(filepath.Join(root, "copy-03", "site"), "public", KindBuild, "site")
	assert.Contains(t, folders, proven("site.txt", site))

	for _, found := range folders {
		assert.NotContains(t, found.Path, "linked")
		assert.NotContains(t, found.Path, filepath.Join("target", "classes"))
		assert.NotContains(t, found.Path, ".git")
	}

	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		require.Len(t, problems, 3)
		require.ErrorIs(t, problems[0].Err, fs.ErrPermission)
	}

	for run := range 30 {
		limit := []int{2, listers, 64}[run%3]

		gotFolders, gotProblems := walked(t, root, mappings, limit)

		require.Equal(t, folders, gotFolders, "run %d with %d listers", run, limit)
		require.Equal(t, problems, gotProblems, "run %d with %d listers", run, limit)
	}
}

func TestWalk_shapes(t *testing.T) {
	t.Parallel()

	const (
		wide  = 2000
		depth = 300
	)

	tests := []struct {
		name string
		tree func() []string
		want int
	}{
		{
			name: "very wide",
			tree: func() []string {
				var tree []string
				for i := range wide {
					tree = append(tree, fmt.Sprintf("m%d/pom.xml", i), fmt.Sprintf("m%d/target/", i))
				}

				return tree
			},
			want: wide,
		},
		{
			name: "very deep",
			tree: func() []string {
				bottom := strings.Repeat("d/", depth)

				return []string{"pom.xml", "target/", bottom + "pom.xml", bottom + "target/"}
			},
			want: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			makeTree(t, root, tt.tree()...)

			// The bubble fails if a lister is still waiting when the test ends.
			synctest.Test(t, func(t *testing.T) {
				folders, problems := walked(t, root, builtIn(t), listers)

				assert.Len(t, folders, tt.want)
				assert.Empty(t, problems)
			})
		})
	}
}

func TestWalk_cancelled(t *testing.T) {
	t.Parallel()

	var wide []string
	for i := range 200 {
		wide = append(wide, fmt.Sprintf("m%d/sub/", i))
	}

	tests := []struct {
		name string
		tree []string
		left int
	}{
		{name: "with listers at work", tree: wide, left: 50},
		{name: "at a folder that matching listed", tree: []string{"artisan", "public/build/"}, left: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			makeTree(t, root, tt.tree...)

			synctest.Test(t, func(t *testing.T) {
				ctx := &hookContext{Context: t.Context(), hook: func(call int) error {
					// Lets every lister get as far as it can before the walk
					// goes on, so that as many results as possible are waiting
					// when it stops.
					synctest.Wait()

					if call > tt.left {
						return context.Canceled
					}

					return nil
				}}

				err := newMatcher(builtIn(t)).walk(ctx, root, listers)

				require.ErrorIs(t, err, context.Canceled)
				assert.Equal(t, tt.left+1, ctx.calls, "the walk goes on after being cancelled")
			})
		})
	}
}
