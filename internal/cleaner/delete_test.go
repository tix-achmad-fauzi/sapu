package cleaner

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// deleteSnapshot describes everything below base, by path relative to it: a
// folder, a file with its content, or a link with where it leads. Links are not
// entered.
func deleteSnapshot(t *testing.T, base string) map[string]string {
	t.Helper()

	found := map[string]string{}

	require.NoError(t, filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		require.NoError(t, err)

		name, err := filepath.Rel(base, path)
		require.NoError(t, err)

		switch {
		case entry.IsDir():
			found[filepath.ToSlash(name)] = "folder"
		case entry.Type().IsRegular():
			data, err := os.ReadFile(path) //nolint:gosec // G304: a test folder.
			require.NoError(t, err)

			found[filepath.ToSlash(name)] = "file " + string(data)
		default:
			target, err := os.Readlink(path)
			require.NoError(t, err)

			found[filepath.ToSlash(name)] = "link " + target
		}

		return nil
	}))

	return found
}

// deleteWithout is a snapshot without the entry name and everything below it.
func deleteWithout(snapshot map[string]string, name string) map[string]string {
	left := map[string]string{}

	for path, what := range snapshot {
		if path != name && !strings.HasPrefix(path, name+"/") {
			left[path] = what
		}
	}

	return left
}

// deleteSymlink makes a symbolic link. Windows may refuse to, without the right.
func deleteSymlink(t *testing.T, target, link string) {
	t.Helper()

	err := os.Symlink(target, link)
	if err != nil && runtime.GOOS == "windows" {
		t.Skipf("Windows refused to create the link: %v", err)
	}

	require.NoError(t, err)
}

// deleteJunction makes a Windows junction, which needs no right.
func deleteJunction(t *testing.T, target, link string) {
	t.Helper()

	// cmd splits a path at a comma, which the temporary folder has when the test's
	// name has one, so it is given only the part below that folder.
	relative, err := filepath.Rel(filepath.Dir(link), target)
	require.NoError(t, err)

	command := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", filepath.Base(link), relative) //nolint:gosec // G204: test folders.
	command.Dir = filepath.Dir(link)
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
}

// deleteLinks are the ways to link to a folder on this platform.
func deleteLinks() map[string]func(t *testing.T, target, link string) {
	links := map[string]func(t *testing.T, target, link string){"symbolic link": deleteSymlink}
	if runtime.GOOS == "windows" {
		links["junction"] = deleteJunction
	}

	return links
}

// deletePath is the path of name below base.
func deletePath(base, name string) string {
	return filepath.Join(base, filepath.FromSlash(name))
}

// deleteRename moves one entry below base to another name.
func deleteRename(t *testing.T, base, from, to string) {
	t.Helper()

	require.NoError(t, os.Rename(deletePath(base, from), deletePath(base, to)))
}

// deletePermissions gives the folder at path the mode for the rest of the test.
func deletePermissions(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()

	require.NoError(t, os.Chmod(path, mode))
	t.Cleanup(func() { assert.NoError(t, os.Chmod(path, 0o700)) }) //nolint:gosec // G302: restores a test folder.
}

func TestDelete(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		tree   []string
		folder string
	}{
		{name: "below the scanned folder", tree: []string{"target/a.jar=a", "target/classes/B.class=b"}, folder: "target"},
		{name: "several folders down", tree: []string{"a/b/c/target/x=x", "a/b/keep=k", "a/b/c/keep=k"}, folder: "a/b/c/target"},
		{name: "empty folder", tree: []string{"target/", "keep=k"}, folder: "target"},
		{name: "names with spaces and pattern characters", tree: []string{"my app [1]/bu ild é/x=x", "my app 1/keep=k"}, folder: "my app [1]/bu ild é"},
		{name: "name starting with two dots", tree: []string{"..cache/x=x", "keep=k"}, folder: "..cache"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			write(t, root, tt.tree...)
			before := deleteSnapshot(t, root)

			require.NoError(t, removeFolder(root, deletePath(root, tt.folder)))

			assert.Equal(t, deleteWithout(before, tt.folder), deleteSnapshot(t, root))
		})
	}
}

// Windows marks such a file read-only, which stops an ordinary deletion there.
func TestDelete_readOnlyFile(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	write(t, root, "target/a.jar")
	require.NoError(t, os.Chmod(deletePath(root, "target/a.jar"), 0o400))

	require.NoError(t, removeFolder(root, deletePath(root, "target")))

	assert.NoDirExists(t, deletePath(root, "target"))
}

func TestDelete_refused(t *testing.T) {
	t.Parallel()

	// Every case is given the scanned folder "root", beside another one.
	tests := []struct {
		name string
		root func(base string) string
		path func(base string) string
		want error
	}{
		{name: "the scanned folder itself", path: func(base string) string { return deletePath(base, "root") }, want: errNotBelow},
		{name: "its parent", path: func(base string) string { return base }, want: errNotBelow},
		{name: "a folder beside it", path: func(base string) string { return deletePath(base, "other") }, want: errNotBelow},
		{name: "a folder whose name starts like it", path: func(base string) string { return deletePath(base, "root-old") }, want: errNotBelow},
		{
			name: "a path that climbs out",
			path: func(base string) string {
				return deletePath(base, "root") + string(filepath.Separator) + filepath.Join("..", "other")
			},
			want: errNotBelow,
		},
		{
			name: "a path that is not written cleanly",
			path: func(base string) string {
				// Put together by hand, as filepath.Join would tidy it.
				return strings.Join([]string{deletePath(base, "root"), "sub", "..", "target"}, string(filepath.Separator))
			},
			want: errNotBelow,
		},
		{name: "a relative path", path: func(string) string { return "target" }},
		{
			name: "a relative scanned folder",
			root: func(string) string { return "root" },
			path: func(string) string { return filepath.Join("root", "target") },
			want: errNotBelow,
		},
		{name: "a file", path: func(base string) string { return deletePath(base, "root/file") }, want: errNotRealFolder},
		{
			name: "a folder below a file",
			path: func(base string) string { return deletePath(base, "root/file/target") },
			want: errNotRealFolder,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := tempDir(t)
			write(t, base, "root/target/x=x", "root/sub/", "root/file=f", "other/x=x", "root-old/x=x")
			before := deleteSnapshot(t, base)

			root := deletePath(base, "root")
			if tt.root != nil {
				root = tt.root(base)
			}

			err := removeFolder(root, tt.path(base))

			require.Error(t, err)
			require.NotErrorIs(t, err, fs.ErrNotExist)

			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}

			assert.Equal(t, before, deleteSnapshot(t, base))
		})
	}
}

func TestDelete_alreadyGone(t *testing.T) {
	t.Parallel()

	for name, folder := range map[string]string{
		"the folder":        "app/target",
		"its parent":        "gone/target",
		"a parent above it": "gone/app/target",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			write(t, root, "app/keep=k")
			before := deleteSnapshot(t, root)

			err := removeFolder(root, deletePath(root, folder))

			require.ErrorIs(t, err, fs.ErrNotExist)
			require.ErrorContains(t, err, deletePath(root, folder))
			assert.Equal(t, before, deleteSnapshot(t, root))
		})
	}
}

// A scanned folder that is gone or changed is a failure, not a folder that is
// already gone.
func TestDelete_scannedFolder(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// root builds below base and returns the scanned folder.
		root func(t *testing.T, base string) string
	}{
		{name: "missing", root: func(_ *testing.T, base string) string { return deletePath(base, "absent") }},
		{
			name: "a file",
			root: func(t *testing.T, base string) string {
				t.Helper()
				write(t, base, "file")

				return deletePath(base, "file")
			},
		},
		{
			name: "can't be opened",
			root: func(t *testing.T, base string) string {
				t.Helper()
				skipWithoutPermissions(t)
				deletePermissions(t, deletePath(base, "real"), 0o100)

				return deletePath(base, "real")
			},
		},
		{
			name: "replaced by a symbolic link",
			root: func(t *testing.T, base string) string {
				t.Helper()
				deleteSymlink(t, deletePath(base, "real"), deletePath(base, "link"))

				return deletePath(base, "link")
			},
		},
		{
			name: "reached through a symbolic link",
			root: func(t *testing.T, base string) string {
				t.Helper()
				deleteSymlink(t, base, deletePath(base, "link"))

				return deletePath(base, "link/real")
			},
		},
		{
			name: "a link to itself",
			root: func(t *testing.T, base string) string {
				t.Helper()
				deleteSymlink(t, deletePath(base, "loop"), deletePath(base, "loop"))

				return deletePath(base, "loop")
			},
		},
	}

	if runtime.GOOS == "windows" {
		tests = append(tests, struct {
			name string
			root func(t *testing.T, base string) string
		}{
			name: "replaced by a junction",
			root: func(t *testing.T, base string) string {
				t.Helper()
				deleteJunction(t, deletePath(base, "real"), deletePath(base, "junction"))

				return deletePath(base, "junction")
			},
		})
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := tempDir(t)
			write(t, base, "real/target/x=x")

			root := tt.root(t, base)

			err := removeFolder(root, filepath.Join(root, "target"))

			require.ErrorContains(t, err, "opening the scanned folder")
			require.NotErrorIs(t, err, fs.ErrNotExist)
			assert.FileExists(t, deletePath(base, "real/target/x"))
		})
	}
}

// Every link leads to a folder that must survive.
func TestDelete_links(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// link is made below base and leads to target; both are relative to it.
		link, target string
		folder       string
	}{
		{name: "the folder, leading inside", link: "root/app/target", target: "root/kept", folder: "app/target"},
		{name: "the folder, leading outside", link: "root/app/target", target: "outside", folder: "app/target"},
		{name: "a parent, leading inside", link: "root/link", target: "root/kept", folder: "link/target"},
		{name: "a parent, leading outside", link: "root/link", target: "outside", folder: "link/target"},
		{name: "a deeper parent, leading inside", link: "root/app/link", target: "root/kept", folder: "app/link/target"},
		{name: "a parent of a parent", link: "root/link", target: "root/kept", folder: "link/target/deep"},
	}

	for _, tt := range tests {
		for kind, link := range deleteLinks() {
			t.Run(tt.name+", "+kind, func(t *testing.T) {
				t.Parallel()

				base := tempDir(t)
				write(t, base, "root/app/", "root/kept/target/deep/x=x", "root/kept/y=y", "outside/target/x=x")
				link(t, deletePath(base, tt.target), deletePath(base, tt.link))
				before := deleteSnapshot(t, base)

				err := removeFolder(deletePath(base, "root"), deletePath(base, "root/"+tt.folder))

				require.ErrorIs(t, err, errNotRealFolder)
				assert.Equal(t, before, deleteSnapshot(t, base))
			})
		}
	}
}

// A link inside a deleted folder goes, and what it leads to stays.
func TestDelete_linksInside(t *testing.T) {
	t.Parallel()

	for kind, link := range deleteLinks() {
		t.Run("to folders, "+kind, func(t *testing.T) {
			t.Parallel()

			base := tempDir(t)
			write(t, base, "root/target/sub/a=a", "root/kept/x=x", "outside/x=x")
			link(t, deletePath(base, "outside"), deletePath(base, "root/target/out"))
			link(t, deletePath(base, "root/kept"), deletePath(base, "root/target/sub/in"))
			link(t, deletePath(base, "root"), deletePath(base, "root/target/up"))
			before := deleteSnapshot(t, base)

			require.NoError(t, removeFolder(deletePath(base, "root"), deletePath(base, "root/target")))

			assert.Equal(t, deleteWithout(before, "root/target"), deleteSnapshot(t, base))
		})
	}

	t.Run("to a file", func(t *testing.T) {
		t.Parallel()

		base := tempDir(t)
		write(t, base, "root/target/a=a", "outside/x=x")
		deleteSymlink(t, deletePath(base, "outside/x"), deletePath(base, "root/target/x"))
		before := deleteSnapshot(t, base)

		require.NoError(t, removeFolder(deletePath(base, "root"), deletePath(base, "root/target")))

		assert.Equal(t, deleteWithout(before, "root/target"), deleteSnapshot(t, base))
	})
}

// The hook changes a folder just after it was looked at, as another program
// could.
func TestDelete_changedUnderway(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// at is the folder whose look the change follows.
		at     string
		change func(t *testing.T, base string)
		want   func(t *testing.T, err error)
	}{
		{
			name: "a parent becomes another folder",
			at:   "app",
			change: func(t *testing.T, base string) {
				t.Helper()
				deleteRename(t, base, "root/app", "moved")
				deleteRename(t, base, "root/kept", "root/app")
			},
			want: func(t *testing.T, err error) {
				t.Helper()
				require.ErrorIs(t, err, errReplaced)
			},
		},
		{
			name: "a parent becomes a link to another folder inside",
			at:   "app",
			change: func(t *testing.T, base string) {
				t.Helper()
				deleteRename(t, base, "root/app", "moved")
				// Relative, as os.Root follows no absolute link.
				deleteSymlink(t, "kept", deletePath(base, "root/app"))
			},
			want: func(t *testing.T, err error) {
				t.Helper()
				require.ErrorIs(t, err, errReplaced)
			},
		},
		{
			name: "a parent becomes a link leading outside",
			at:   "app",
			change: func(t *testing.T, base string) {
				t.Helper()
				deleteRename(t, base, "root/app", "moved")
				deleteSymlink(t, filepath.Join("..", "outside"), deletePath(base, "root/app"))
			},
			want: func(t *testing.T, err error) {
				t.Helper()
				require.ErrorContains(t, err, "deleting ")
			},
		},
		{
			name: "a parent is moved away",
			at:   "app",
			change: func(t *testing.T, base string) {
				t.Helper()
				deleteRename(t, base, "root/app", "moved")
			},
			want: func(t *testing.T, err error) {
				t.Helper()
				require.ErrorIs(t, err, fs.ErrNotExist)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := tempDir(t)
			write(t, base, "root/app/target/a=a", "root/kept/target/b=b", "outside/target/c=c")

			var after map[string]string

			err := removeWatched(deletePath(base, "root"), deletePath(base, "root/app/target"), func(name string) {
				if name == tt.at && after == nil {
					tt.change(t, base)
					after = deleteSnapshot(t, base)
				}
			})

			require.Error(t, err)
			tt.want(t, err)
			require.NotNil(t, after, "the change was not made")
			assert.Equal(t, after, deleteSnapshot(t, base))
		})
	}
}

// Only the link itself goes when the folder becomes one at the last moment.
func TestDelete_folderBecomesALink(t *testing.T) {
	t.Parallel()

	for kind, link := range deleteLinks() {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()

			base := tempDir(t)
			write(t, base, "root/app/target/a=a", "outside/c=c")

			var after map[string]string

			err := removeWatched(deletePath(base, "root"), deletePath(base, "root/app/target"), func(name string) {
				if name == "target" {
					deleteRename(t, base, "root/app/target", "moved")
					link(t, deletePath(base, "outside"), deletePath(base, "root/app/target"))
					after = deleteSnapshot(t, base)
				}
			})

			require.NoError(t, err)
			require.NotNil(t, after, "the change was not made")
			assert.Equal(t, deleteWithout(after, "root/app/target"), deleteSnapshot(t, base))
		})
	}
}

// deleteBlock stops the file at dir/name from being removed until the test ends:
// Windows keeps an open file, and elsewhere its folder is made read-only.
func deleteBlock(t *testing.T, dir, name string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		file, err := os.Open(filepath.Join(dir, name)) //nolint:gosec // G304: a test folder.
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, file.Close()) })

		return
	}

	skipWithoutPermissions(t)
	deletePermissions(t, dir, 0o500)
}

func TestDelete_incomplete(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	write(t, root, "target/held/a=a", "target/other/b=b", "keep=k")
	deleteBlock(t, deletePath(root, "target/held"), "a")

	err := removeFolder(root, deletePath(root, "target"))

	require.ErrorContains(t, err, "deleting "+deletePath(root, "target"))
	require.NotErrorIs(t, err, fs.ErrNotExist)
	assert.FileExists(t, deletePath(root, "target/held/a"))
	assert.FileExists(t, deletePath(root, "keep"))
}

func TestDelete_parentWithoutPermission(t *testing.T) {
	t.Parallel()

	for name, mode := range map[string]fs.FileMode{
		"that can't be opened":   0o100,
		"that can't be searched": 0o400,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			skipWithoutPermissions(t)

			root := tempDir(t)
			write(t, root, "app/target/a=a")
			deletePermissions(t, deletePath(root, "app"), mode)

			err := removeFolder(root, deletePath(root, "app/target"))

			require.ErrorIs(t, err, fs.ErrPermission)
			require.NoError(t, os.Chmod(deletePath(root, "app"), 0o700)) //nolint:gosec // G302: a test folder.
			assert.FileExists(t, deletePath(root, "app/target/a"))
		})
	}
}

// deleteTargets are the results of the three modules of planModules.
func deleteTargets(outcomes ...Outcome) []string {
	// The sizes are those of the three files of output.
	sizes := []int{2, 3, 4}
	lines := []string{}

	for i, outcome := range outcomes {
		size := sizes[i]
		if outcome != OutcomeDeleted && outcome != OutcomeFailed {
			size = 0
		}

		lines = append(lines, fmt.Sprintf("%c/target %s %d", 'a'+i, outcome, size))
	}

	return lines
}

// One folder that can't be removed does not stop the others.
func TestRun_failure(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	write(t, root, planModules...)
	plan := NewPlan(root, planScan(t, root), nil)
	deleteBlock(t, deletePath(root, "b/target/held"), "x")

	results, err := New().Run(t.Context(), plan, planEverything, planMappings(t))

	require.NoError(t, err)
	assert.Equal(t, deleteTargets(OutcomeDeleted, OutcomeFailed, OutcomeDeleted), planLines(t, root, results))
	planAssertReasons(t, map[string]string{"b/target": "deleting " + deletePath(root, "b/target")},
		planReasons(t, root, results))
	assert.NoDirExists(t, deletePath(root, "a/target"))
	assert.FileExists(t, deletePath(root, "b/target/held/x"))
	assert.NoDirExists(t, deletePath(root, "c/target"))
}

// A folder stays while one inside it could not be removed.
func TestRun_innerFailure(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	write(t, root, "site.json", "public/a=a", "assets.json", "public/build/held/b=b")
	plan := NewPlan(root, planScan(t, root), nil)
	deleteBlock(t, deletePath(root, "public/build/held"), "b")

	results, err := New().Run(t.Context(), plan, planEverything, planMappings(t))

	require.NoError(t, err)
	assert.Equal(t, []string{"public skipped 0", "public/build failed 2"}, planLines(t, root, results))
	assert.Equal(t, "contains `build`, which is kept", results[0].Reason)
	assert.FileExists(t, deletePath(root, "public/a"))
}

// Each change is made while the first folder is being deleted, so before the
// turn of the second one.
func TestRun_changedBeforeItsTurn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(t *testing.T, root string)
		want   Outcome
		reason string
	}{
		{
			name:   "marker removed",
			change: func(t *testing.T, root string) { t.Helper(); recheckRemove("b/pom.xml")(t, root) },
			want:   OutcomeSkipped,
			reason: "`pom.xml`",
		},
		{
			name: "now holds a repository",
			change: func(t *testing.T, root string) {
				t.Helper()
				repository(t, deletePath(root, "b/target/dep"))
			},
			want:   OutcomeSkipped,
			reason: "`dep`",
		},
		{
			name: "parent replaced by a link",
			change: func(t *testing.T, root string) {
				t.Helper()
				deleteRename(t, root, "b", "moved")
				deleteSymlink(t, deletePath(root, "moved"), deletePath(root, "b"))
			},
			want:   OutcomeSkipped,
			reason: "`b` is now a link or a file",
		},
		{
			name:   "gone",
			change: func(t *testing.T, root string) { t.Helper(); recheckRemove("b/target")(t, root) },
			want:   OutcomeGone,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			write(t, root, planModules...)
			plan := NewPlan(root, planScan(t, root), nil)

			results, err := New().take(t.Context(), plan, planEverything, planMappings(t),
				func(scanned, path string) (Outcome, string) {
					if path == deletePath(root, "a/target") {
						tt.change(t, root)
					}

					return removeEligible(scanned, path)
				})

			require.NoError(t, err)
			assert.Equal(t, deleteTargets(OutcomeDeleted, tt.want, OutcomeDeleted), planLines(t, root, results))

			want := map[string]string{}
			if tt.reason != "" {
				want["b/target"] = tt.reason
			}

			planAssertReasons(t, want, planReasons(t, root, results))
		})
	}
}

// A folder that appears inside another before that one's turn, and that the
// saved scan does not have, keeps the outer one.
func TestRun_appearedBeforeItsTurn(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	write(t, root, "a/pom.xml", "a/target/x=1", "b/site.json", "b/packages.json", "b/public/a=a")
	plan := NewPlan(root, planScan(t, root), nil)

	results, err := New().take(t.Context(), plan, planEverything, planMappings(t),
		func(scanned, path string) (Outcome, string) {
			if path == deletePath(root, "a/target") {
				write(t, root, "b/public/lib/deps/new=n")
			}

			return removeEligible(scanned, path)
		})

	require.NoError(t, err)
	assert.Equal(t, []string{"a/target deleted 2", "b/public skipped 0"}, planLines(t, root, results))
	planAssertReasons(t, map[string]string{
		"b/public": "contains the dependency folder `lib/deps`, which is not being deleted",
	}, planReasons(t, root, results))
	assert.FileExists(t, deletePath(root, "b/public/lib/deps/new"))
	assert.FileExists(t, deletePath(root, "b/public/a"))
}

// The first folder's removal is under way when the interrupt comes, and is
// finished.
func TestRun_interrupted(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	write(t, root, planModules...)
	plan := NewPlan(root, planScan(t, root), nil)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	results, err := New().take(ctx, plan, planEverything, planMappings(t),
		func(scanned, path string) (Outcome, string) {
			cancel()

			return removeEligible(scanned, path)
		})

	require.NoError(t, err)
	assert.Equal(t, deleteTargets(OutcomeDeleted, OutcomeNotReached, OutcomeNotReached), planLines(t, root, results))
	assert.NoDirExists(t, deletePath(root, "a/target"))
	assert.FileExists(t, deletePath(root, "b/target/held/x"))
	assert.FileExists(t, deletePath(root, "c/target/x"))
}

// An interrupt that comes before or during the check of a folder keeps it.
func TestRun_interruptedEarly(t *testing.T) {
	t.Parallel()

	for name, left := range map[string]int{"before anything": 0, "during the first check": 2} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			write(t, root, planModules...)
			plan := NewPlan(root, planScan(t, root), nil)
			before := deleteSnapshot(t, root)

			results, err := New().Run(&cancelledAfter{Context: t.Context(), left: left},
				plan, planEverything, planMappings(t))

			require.NoError(t, err)
			assert.Equal(t,
				deleteTargets(OutcomeNotReached, OutcomeNotReached, OutcomeNotReached), planLines(t, root, results))
			assert.Equal(t, before, deleteSnapshot(t, root))
		})
	}
}

// A scanned folder that is gone or replaced is one error, not a failure of every
// folder.
func TestRun_scannedFolder(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// after is the folder whose deletion the scanned one is moved after;
		// "" moves it before anything.
		after string
		want  []Outcome
	}{
		{name: "before anything", want: []Outcome{}},
		{name: "after the first folder", after: "a/target", want: []Outcome{OutcomeDeleted}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := tempDir(t)
			root := deletePath(base, "root")
			write(t, root, planModules...)
			plan := NewPlan(root, planScan(t, root), nil)

			if tt.after == "" {
				deleteRename(t, base, "root", "moved")
			}

			results, err := New().take(t.Context(), plan, planEverything, planMappings(t),
				func(scanned, path string) (Outcome, string) {
					outcome, reason := removeEligible(scanned, path)

					deleteRename(t, base, "root", "moved")

					return outcome, reason
				})

			require.ErrorContains(t, err, "finding the scanned folder")
			assert.Equal(t, deleteTargets(tt.want...), planLines(t, root, results))
			assert.FileExists(t, deletePath(base, "moved/b/target/held/x"))
			assert.FileExists(t, deletePath(base, "moved/c/target/x"))
		})
	}
}

func TestDelete_eligible(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		folder string
		want   Outcome
		reason string
	}{
		{name: "removed", folder: "target", want: OutcomeDeleted},
		{name: "already gone", folder: "absent", want: OutcomeGone},
		{name: "not a folder", folder: "file", want: OutcomeFailed, reason: "not a real folder"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			write(t, root, "target/a=a", "file=f")

			outcome, reason := removeEligible(root, deletePath(root, tt.folder))

			assert.Equal(t, tt.want, outcome)

			if tt.reason == "" {
				assert.Empty(t, reason)
			} else {
				assert.Contains(t, reason, tt.reason)
			}
		})
	}
}

// A folder that is kept for what it holds needs no check of its own, and is
// still not reached after an interrupt.
func TestRun_interruptedBeforeAKeptFolder(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	write(t, root, "site.json", "public/a=a", "packages.json", "public/lib/deps/d=d")
	plan := NewPlan(root, planScan(t, root), nil)

	results, err := New().Run(&cancelledAfter{Context: t.Context()}, plan, Confirmed{Build: true}, planMappings(t))

	require.NoError(t, err)
	assert.Equal(t, []string{"public not-reached 0"}, planLines(t, root, results))
}
