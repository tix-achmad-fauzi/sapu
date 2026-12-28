//nolint:paralleltest // Tests here set the cache folder in the environment, so they run one at a time.
package cmd

// These tests run under the TestMain of scan_test.go, which keeps them away
// from the real home, cache and Git settings. They are inside the package to
// give the command another terminal check and input.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
	"github.com/tix-achmad-fauzi/sapu/internal/store"
)

// The questions about deleteShop, with the sizes of the example in
// docs/v4/TECH.md.
const (
	deleteAskBuild = "Delete 3 build output folders (4.9 GB)? [y/N] "
	deleteAskDeps  = "Also delete 2 dependency folders (735 MB)? You will need to download them again. [y/N] "
)

var deleteCacheVariables = []string{"HOME", "USERPROFILE", "XDG_CACHE_HOME", "LocalAppData", "AppData"}

// deleteCache gives the test a cache folder of its own and returns it.
func deleteCache(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	for _, name := range deleteCacheVariables {
		t.Setenv(name, home)
	}

	// Windows would otherwise keep the configuration in the cache folder, where a
	// test puts a file in the way.
	t.Setenv("AppData", t.TempDir())

	dir, err := os.UserCacheDir()
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(dir, home), dir)

	return dir
}

// deleteTree makes a temporary folder with files of the given sizes, and returns
// its path with links resolved.
func deleteTree(t *testing.T, files map[string]int) string {
	t.Helper()

	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	for name, size := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, make([]byte, size), 0o600))
	}

	return root
}

// deleteShopFiles are three Maven modules, with 600 B of build output, and two
// Node.js modules, with 12 B of dependencies.
func deleteShopFiles() map[string]int {
	return map[string]int{
		"a/pom.xml": 0, "a/target/a.jar": 100,
		"b/pom.xml": 0, "b/target/b.jar": 200,
		"c/pom.xml": 0, "c/target/c.jar": 300,
		"d/package.json": 0, "d/node_modules/m/index.js": 5,
		"e/package.json": 0, "e/node_modules/m/index.js": 7,
	}
}

// The folders of deleteShopFiles that can be deleted.
var (
	deleteBuilds = []string{"a/target", "b/target", "c/target"}
	deleteDeps   = []string{"d/node_modules", "e/node_modules"}
)

// deleteScanned makes a tree and saves a scan of it in a cache of the test's own.
func deleteScanned(t *testing.T, files map[string]int) (cache, root string) {
	t.Helper()

	cache = deleteCache(t)
	root = deleteTree(t, files)

	got := deleteRun(t.Context(), strings.NewReader(""), true, "scan", root)
	require.Contains(t, []int{exitOK, exitPartial}, got.code, got.stderr)

	return cache, root
}

// deleteShop is deleteScanned with deleteShopFiles, whose saved sizes are those
// of the example in docs/v4/TECH.md, to be asked about.
func deleteShop(t *testing.T) (cache, root string) {
	t.Helper()

	cache, root = deleteScanned(t, deleteShopFiles())

	sizes := map[string]int64{
		"a/target": 4_000_000_000, "b/target": 500_000_000, "c/target": 400_000_000,
		"d/node_modules": 700_000_000, "e/node_modules": 35_000_000,
	}

	deleteEdit(t, cache, func(scan *store.Scan) {
		for i := range scan.Folders {
			rel, err := filepath.Rel(root, scan.Folders[i].Path)
			require.NoError(t, err)

			scan.Folders[i].Size = sizes[filepath.ToSlash(rel)]
		}
	})

	return cache, root
}

// deleteEdit changes the saved scan.
func deleteEdit(t *testing.T, cache string, change func(*store.Scan)) {
	t.Helper()

	scan, err := store.Load(cache)
	require.NoError(t, err)

	change(&scan)

	require.NoError(t, store.Save(cache, scan))
}

// deleteSavedFile is the saved scan as it is on disk.
func deleteSavedFile(t *testing.T, cache string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(cache, "sapu", "last-scan.json")) //nolint:gosec // G304: a test folder.
	require.NoError(t, err)

	return string(data)
}

// deleteListed are the folders of the saved scan, by path below root.
func deleteListed(t *testing.T, cache, root string) []string {
	t.Helper()

	scan, err := store.Load(cache)
	require.NoError(t, err)

	var names []string

	for _, folder := range scan.Folders {
		rel, err := filepath.Rel(root, folder.Path)
		require.NoError(t, err)

		names = append(names, filepath.ToSlash(rel))
	}

	return names
}

// deleteSnapshot is everything below root, with the size of each file.
func deleteSnapshot(t *testing.T, root string) map[string]int64 {
	t.Helper()

	found := map[string]int64{}

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, err := entry.Info()
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}

		found[rel] = -1
		if !entry.IsDir() {
			found[rel] = info.Size()
		}

		return nil
	})
	require.NoError(t, err)

	return found
}

// deleteAssertGone checks that of the folders of deleteShopFiles exactly those
// named are gone.
func deleteAssertGone(t *testing.T, root string, gone []string) {
	t.Helper()

	for _, name := range slices.Concat(deleteBuilds, deleteDeps) {
		path := filepath.Join(root, filepath.FromSlash(name))

		if slices.Contains(gone, name) {
			assert.NoDirExists(t, path)
		} else {
			assert.DirExists(t, path)
		}
	}
}

type deleteResult struct {
	code           int
	stdout, stderr string
}

// deleteRun runs sapu with the given input, at a terminal or not.
func deleteRun(ctx context.Context, in io.Reader, terminal bool, args ...string) deleteResult {
	var stdout, stderr bytes.Buffer

	root := newRootCmd(func() bool { return terminal }, os.UserConfigDir)
	root.SetIn(in)

	code := execute(ctx, root, args, &stdout, &stderr)

	return deleteResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

// deleteAnswer runs sapu at a terminal where the answers are typed.
func deleteAnswer(t *testing.T, answers string, args ...string) deleteResult {
	t.Helper()

	return deleteRun(t.Context(), strings.NewReader(answers), true, args...)
}

// errHookStopped is the read error after a hook that ended its goroutine.
var errHookStopped = errors.New("the hook did not finish")

// deleteHook calls hook before the byte at the given offset of text is read,
// and after that reads it. A hook that a failed requirement stops gives an
// error: the command waits for this read, so the test would never end.
type deleteHook struct {
	text     string
	at, read int
	hook     func()
}

func (r *deleteHook) Read(p []byte) (int, error) {
	if r.read == r.at && r.hook != nil {
		finished := make(chan bool, 1)

		// A failed requirement ends the goroutine it is in, so not this one.
		go func() {
			done := false

			defer func() { finished <- done }()

			r.hook()

			done = true
		}()

		if !<-finished {
			return 0, errHookStopped
		}

		r.hook = nil
	}

	if r.read == len(r.text) {
		return 0, io.EOF
	}

	p[0] = r.text[r.read]
	r.read++

	return 1, nil
}

// deleteWhenGone calls then as soon as it is asked for its error and the folder
// at path is no longer there: between two folders of a run.
type deleteWhenGone struct {
	context.Context //nolint:containedctx // It is the context, watched.

	path string
	then func()
}

func (c *deleteWhenGone) Err() error {
	if c.then != nil {
		if _, err := os.Lstat(c.path); err != nil {
			c.then()
			c.then = nil
		}
	}

	return c.Context.Err()
}

// deleteFailOn fails the write that holds the text.
type deleteFailOn string

func (w deleteFailOn) Write(p []byte) (int, error) {
	if strings.Contains(string(p), string(w)) {
		return 0, errPromptBroken
	}

	return len(p), nil
}

// deleteBlock stops the folder's file, and so the folder, from being removed.
// Windows keeps an open file, and elsewhere the folder holding it is made
// read-only.
func deleteBlock(t *testing.T, folder, file string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		open, err := os.Open(filepath.Join(folder, file)) //nolint:gosec // G304: a test folder.
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, open.Close()) })

		return
	}

	if os.Geteuid() == 0 {
		t.Skip("folder permissions don't stop this user")
	}

	require.NoError(t, os.Chmod(folder, 0o500))                      //nolint:gosec // a test folder
	t.Cleanup(func() { assert.NoError(t, os.Chmod(folder, 0o700)) }) //nolint:gosec // restores it
}

func TestDelete_questions(t *testing.T) {
	const (
		keptDeps  = "Freed 600 B. Kept 2 dependency folders.\n"
		keptAll   = "Freed 0 B. Kept 3 build output folders and 2 dependency folders.\n"
		keptBuild = "Freed 12 B. Kept 3 build output folders.\n"
		asked     = deleteAskBuild + deleteAskDeps
	)

	everything := slices.Concat(deleteBuilds, deleteDeps)

	tests := []struct {
		name    string
		answers string
		stderr  string
		report  string
		gone    []string
	}{
		{name: "yes to both", answers: "y\nyes\n", stderr: asked, report: "Freed 612 B.\n", gone: everything},
		{name: "yes then no", answers: "y\nn\n", stderr: asked, report: keptDeps, gone: deleteBuilds},
		{name: "an empty second answer", answers: "y\n\n", stderr: asked, report: keptDeps, gone: deleteBuilds},
		{
			name: "end of input at the second", answers: "y\n",
			stderr: asked + "\n", report: keptDeps, gone: deleteBuilds,
		},
		{name: "no then yes", answers: "n\ny\n", stderr: asked, report: keptBuild, gone: deleteDeps},
		{name: "no to both", answers: "n\nno\n", stderr: asked, report: keptAll},
		{name: "end of input at once", stderr: deleteAskBuild + "\n" + deleteAskDeps + "\n", report: keptAll},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache, root := deleteShop(t)
			tree, saved := deleteSnapshot(t, root), deleteSavedFile(t, cache)
			list := deleteRun(t.Context(), strings.NewReader(""), true, "list")

			// synctest keeps the wait at the end of input off the real clock.
			synctest.Test(t, func(t *testing.T) {
				got := deleteAnswer(t, tt.answers, "delete")

				assert.Equal(t, exitOK, got.code, got.stderr)
				assert.Equal(t, tt.stderr, got.stderr)
				assert.Equal(t, list.stdout+tt.report, got.stdout)
			})

			deleteAssertGone(t, root, tt.gone)

			var left []string

			for _, name := range everything {
				if !slices.Contains(tt.gone, name) {
					left = append(left, name)
				}
			}

			assert.Equal(t, left, deleteListed(t, cache, root))

			if tt.gone == nil {
				assert.Equal(t, tree, deleteSnapshot(t, root))
				assert.Equal(t, saved, deleteSavedFile(t, cache))
			}
		})
	}
}

// Only the kinds that there are get a question.
func TestDelete_kinds(t *testing.T) {
	const (
		onlyDeps  = "Delete 2 dependency folders (12 B)? You will need to download them again. [y/N] "
		onlyBuild = "Delete 3 build output folders (600 B)? [y/N] "
	)

	without := func(prefixes ...string) map[string]int {
		files := deleteShopFiles()
		for name := range files {
			if slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
				delete(files, name)
			}
		}

		return files
	}

	tests := []struct {
		name  string
		files map[string]int
		args  []string
		code  int
		// stderr holds the one question asked, or nothing.
		stderr string
		gone   []string
	}{
		{name: "only dependencies", files: without("a/", "b/", "c/"), stderr: onlyDeps, gone: deleteDeps},
		{name: "only build output", files: without("d/", "e/"), stderr: onlyBuild, gone: deleteBuilds},
		{name: "one type of dependencies", args: []string{"--type", "node"}, stderr: onlyDeps, gone: deleteDeps},
		{name: "one type of build output", args: []string{"--type=maven"}, stderr: onlyBuild, gone: deleteBuilds},
		{name: "a type with no folder", args: []string{"--type", "rust"}},
		{name: "nothing found", files: map[string]int{}},
		{name: "only skipped folders", files: map[string]int{"Makefile": 0, "build/x": 1}, code: exitPartial},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := tt.files
			if files == nil {
				files = deleteShopFiles()
			}

			_, root := deleteScanned(t, files)
			tree := deleteSnapshot(t, root)

			got := deleteAnswer(t, "y\nyes\n", append([]string{"delete"}, tt.args...)...)

			require.Equal(t, tt.code, got.code, got.stderr)
			assert.Equal(t, tt.stderr, got.stderr)

			for _, name := range slices.Concat(deleteBuilds, deleteDeps) {
				if _, ok := files[name]; !ok && slices.Contains(tt.gone, name) {
					assert.NoDirExists(t, filepath.Join(root, filepath.FromSlash(name)))
				}
			}

			if tt.gone == nil {
				assert.Equal(t, tree, deleteSnapshot(t, root))
				assert.NotContains(t, got.stdout, "Freed")
			} else {
				for _, name := range tt.gone {
					assert.NoDirExists(t, filepath.Join(root, filepath.FromSlash(name)))
				}
			}
		})
	}
}

// What is left behind decides between 0 and 2.
func TestDelete_leftBehind(t *testing.T) {
	// Outside Git a Makefile project is skipped.
	skipped := func() map[string]int {
		files := deleteShopFiles()
		files["f/Makefile"], files["f/build/x"] = 0, 1

		return files
	}

	tests := []struct {
		name  string
		files map[string]int
		// change is made between the scan and the deletion.
		change  func(t *testing.T, cache, root string)
		args    []string
		answers string
		code    int
		stdout  []string
		stderr  string
		// listed are the folders that the saved scan has afterwards.
		listed []string
	}{
		{
			name: "skipped by the scan", files: skipped(), answers: "y\nyes\n", code: exitPartial,
			stdout: []string{"Freed 612 B.\n"}, listed: []string{"f/build"},
		},
		{
			name: "skipped by the scan, but no to everything", files: skipped(), answers: "n\nno\n",
			stdout: []string{"Freed 0 B."},
			listed: []string{"a/target", "b/target", "c/target", "d/node_modules", "e/node_modules", "f/build"},
		},
		{
			name: "skipped by the scan, of a type not asked for", files: skipped(), args: []string{"--type", "maven,node"},
			answers: "y\nyes\n", stdout: []string{"Freed 612 B.\n"}, listed: []string{"f/build"},
		},
		{
			name: "skipped by the second check",
			change: func(t *testing.T, _, root string) {
				t.Helper()
				require.NoError(t, os.Remove(filepath.Join(root, "a", "pom.xml")))
			},
			answers: "y\nyes\n", code: exitPartial,
			stdout: []string{"SKIPPED\n  ", "Freed 512 B.\n"}, listed: []string{"a/target"},
		},
		{
			name: "already gone",
			change: func(t *testing.T, _, root string) {
				t.Helper()
				require.NoError(t, os.RemoveAll(filepath.Join(root, "a", "target")))
			},
			answers: "y\nyes\n", stdout: []string{"ALREADY GONE\n  ", "Freed 512 B.\n"},
		},
		{
			name: "failed",
			change: func(t *testing.T, _, root string) {
				t.Helper()
				deleteBlock(t, filepath.Join(root, "b"), filepath.Join("target", "b.jar"))
			},
			answers: "y\nyes\n", code: exitPartial,
			stdout: []string{"FAILED (these folders may be partly deleted)\n  ", "Freed 412 B.\n"},
			listed: []string{"b/target"},
		},
		{
			name: "a folder that the scan could not check",
			change: func(t *testing.T, cache, _ string) {
				t.Helper()
				deleteEdit(t, cache, func(scan *store.Scan) {
					scan.Problems = []store.Problem{{Path: "/locked\x1b", Message: "denied"}}
				})
			},
			answers: "y\nyes\n", code: exitPartial,
			stdout: []string{"Freed 612 B.\n"}, stderr: "Warning: /locked\\x1b: denied\nDelete 3 ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := tt.files
			if files == nil {
				files = deleteShopFiles()
			}

			cache, root := deleteScanned(t, files)

			if tt.change != nil {
				tt.change(t, cache, root)
			}

			got := deleteAnswer(t, tt.answers, append([]string{"delete"}, tt.args...)...)

			require.Equal(t, tt.code, got.code, got.stderr)
			assert.NotContains(t, got.stderr, "Error:")
			assert.Contains(t, got.stderr, tt.stderr)

			for _, want := range tt.stdout {
				assert.Contains(t, got.stdout, want)
			}

			assert.Equal(t, tt.listed, deleteListed(t, cache, root))
		})
	}
}

// Every one of these ends with 1 and leaves the tree as it was.
func TestDelete_refuses(t *testing.T) {
	const noTerminal = "Error: delete asks before it removes anything, so it needs a terminal; " +
		"--yes deletes without asking, and --dry-run works without one\n"

	cache, root := deleteScanned(t, deleteShopFiles())
	tree, saved := deleteSnapshot(t, root), deleteSavedFile(t, cache)

	tests := []struct {
		name     string
		args     []string
		terminal bool
		stderr   string
	}{
		{name: "no terminal", args: []string{"delete"}, stderr: noTerminal},
		{name: "no terminal and nothing to delete", args: []string{"delete", "--type", "rust"}, stderr: noTerminal},
		{name: "two paths", args: []string{"delete", root, root}, terminal: true, stderr: "accepts at most 1 arg(s)"},
		{name: "unknown flag", args: []string{"delete", "--force"}, terminal: true, stderr: "unknown flag: --force"},
		{name: "unknown type", args: []string{"delete", "--type", "cobol"}, terminal: true, stderr: `unknown type "cobol"`},
		{name: "empty path", args: []string{"delete", ""}, terminal: true, stderr: "no folder to scan"},
		{
			name: "missing path", args: []string{"delete", filepath.Join(root, "absent")},
			terminal: true, stderr: "Error: resolving ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := deleteRun(t.Context(), strings.NewReader("y\nyes\n"), tt.terminal, tt.args...)

			assert.Equal(t, exitFailure, got.code)
			assert.Contains(t, got.stderr, tt.stderr)
			assert.NotContains(t, got.stderr, "[y/N]")
			assert.Equal(t, tree, deleteSnapshot(t, root))
			assert.Equal(t, saved, deleteSavedFile(t, cache))
		})
	}

	// Under go test stdin is the null device, which is no terminal.
	t.Run("the real terminal check", func(t *testing.T) {
		if stdinIsTerminal() {
			t.Skip("the test itself runs at a terminal")
		}

		var stdout, stderr bytes.Buffer

		code := Execute(t.Context(), []string{"delete"}, &stdout, &stderr)

		assert.Equal(t, exitFailure, code)
		assert.Equal(t, noTerminal, stderr.String())
		assert.Equal(t, tree, deleteSnapshot(t, root))
	})
}

func TestDelete_withoutScan(t *testing.T) {
	deleteCache(t)

	for _, args := range [][]string{{"delete"}, {"delete", "--dry-run"}} {
		got := deleteAnswer(t, "y\nyes\n", args...)

		assert.Equal(t, exitFailure, got.code)
		assert.Empty(t, got.stdout)
		assert.Equal(t, "Error: no saved scan: run `sapu scan` first\n", got.stderr)
	}
}

func TestDelete_path(t *testing.T) {
	t.Run("scans it first, whatever was saved", func(t *testing.T) {
		cache, old := deleteScanned(t, deleteShopFiles())
		oldTree := deleteSnapshot(t, old)
		root := deleteTree(t, deleteShopFiles())

		got := deleteAnswer(t, "y\nn\n", "delete", root)

		require.Equal(t, exitOK, got.code, got.stderr)
		assert.Contains(t, got.stdout, filepath.Join(root, "a", "target"))
		assert.NotContains(t, got.stdout, old)
		deleteAssertGone(t, root, deleteBuilds)
		assert.Equal(t, oldTree, deleteSnapshot(t, old))
		assert.Equal(t, deleteDeps, deleteListed(t, cache, root))
	})

	t.Run("with a type", func(t *testing.T) {
		cache := deleteCache(t)
		root := deleteTree(t, deleteShopFiles())

		got := deleteAnswer(t, "y\nyes\n", "delete", root, "--type", "node")

		require.Equal(t, exitOK, got.code, got.stderr)
		assert.NotContains(t, got.stdout, "maven")
		deleteAssertGone(t, root, deleteDeps)
		assert.Empty(t, deleteListed(t, cache, root))
	})

	t.Run("without a terminal", func(t *testing.T) {
		cache := deleteCache(t)
		root := deleteTree(t, deleteShopFiles())
		tree := deleteSnapshot(t, root)

		got := deleteRun(t.Context(), strings.NewReader("y\nyes\n"), false, "delete", root)

		assert.Equal(t, exitFailure, got.code)
		assert.Contains(t, got.stderr, "--dry-run works without one")
		assert.Equal(t, tree, deleteSnapshot(t, root))
		assert.Len(t, deleteListed(t, cache, root), 5)
	})

	t.Run("the scan can't be saved", func(t *testing.T) {
		cache := deleteCache(t)
		require.NoError(t, os.MkdirAll(cache, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(cache, "sapu"), nil, 0o600))

		root := deleteTree(t, deleteShopFiles())
		tree := deleteSnapshot(t, root)

		got := deleteAnswer(t, "y\nyes\n", "delete", root)

		assert.Equal(t, exitFailure, got.code)
		assert.True(t, strings.HasPrefix(got.stderr, "Error: saving the scan: "), got.stderr)
		assert.NotContains(t, got.stderr, "[y/N]")
		assert.Equal(t, tree, deleteSnapshot(t, root))
	})
}

func TestDelete_dryRun(t *testing.T) {
	const wouldFree = "Would free 600 B from 3 build output folders and 12 B from 2 dependency folders. " +
		"Nothing was deleted.\n"

	t.Run("the list of a real run", func(t *testing.T) {
		cache := deleteCache(t)
		previewed, deleted := deleteTree(t, deleteShopFiles()), deleteTree(t, deleteShopFiles())
		tree := deleteSnapshot(t, previewed)

		dry := deleteRun(t.Context(), strings.NewReader("y\nyes\n"), false, "delete", "--dry-run", previewed)
		require.Equal(t, exitOK, dry.code, dry.stderr)
		assert.Empty(t, dry.stderr)
		assert.Equal(t, tree, deleteSnapshot(t, previewed))
		// The new scan is saved, with everything in it.
		assert.Len(t, deleteListed(t, cache, previewed), 5)

		wet := deleteAnswer(t, "y\nyes\n", "delete", deleted)
		require.Equal(t, exitOK, wet.code, wet.stderr)

		dryList, ok := strings.CutSuffix(dry.stdout, wouldFree)
		require.True(t, ok, dry.stdout)
		wetList, ok := strings.CutSuffix(wet.stdout, "Freed 612 B.\n")
		require.True(t, ok, wet.stdout)
		assert.Equal(t,
			strings.ReplaceAll(dryList, previewed, "ROOT"), strings.ReplaceAll(wetList, deleted, "ROOT"))
	})

	tests := []struct {
		name string
		// change is made between the scan and the preview.
		change func(t *testing.T, root string)
		files  map[string]int
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{name: "the saved scan", stdout: wouldFree},
		{
			name: "one type", args: []string{"--type", "node"},
			stdout: "Would free 12 B from 2 dependency folders. Nothing was deleted.\n",
		},
		{
			name: "skipped by the scan", files: map[string]int{"Makefile": 0, "build/x": 1}, code: exitPartial,
			stdout: "Would free 0 B. Nothing was deleted.\n",
		},
		{
			name: "skipped by the second check",
			change: func(t *testing.T, root string) {
				t.Helper()
				require.NoError(t, os.Remove(filepath.Join(root, "a", "pom.xml")))
			},
			code: exitPartial, stdout: "SKIPPED\n  ",
		},
		{
			name: "already gone",
			change: func(t *testing.T, root string) {
				t.Helper()
				require.NoError(t, os.RemoveAll(filepath.Join(root, "a", "target")))
			},
			stdout: "ALREADY GONE\n  ",
		},
		{
			name: "the scanned folder is gone",
			change: func(t *testing.T, root string) {
				t.Helper()
				require.NoError(t, os.Rename(root, root+"-moved"))
				t.Cleanup(func() { assert.NoError(t, os.Rename(root+"-moved", root)) })
			},
			code: exitFailure, stdout: "Nothing was deleted.\n", stderr: "Error: ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := tt.files
			if files == nil {
				files = deleteShopFiles()
			}

			cache, root := deleteScanned(t, files)

			if tt.change != nil {
				tt.change(t, root)
			}

			saved := deleteSavedFile(t, cache)

			var before map[string]int64
			if _, err := os.Stat(root); err == nil {
				before = deleteSnapshot(t, root)
			}

			got := deleteRun(t.Context(), strings.NewReader("y\nyes\n"), false,
				append([]string{"delete", "--dry-run"}, tt.args...)...)

			require.Equal(t, tt.code, got.code, got.stderr)
			assert.Contains(t, got.stdout, tt.stdout)
			assert.Contains(t, got.stderr, tt.stderr)
			assert.NotContains(t, got.stderr, "[y/N]")
			assert.Equal(t, saved, deleteSavedFile(t, cache))

			if before != nil {
				assert.Equal(t, before, deleteSnapshot(t, root))
			}
		})
	}

	t.Run("interrupted", func(t *testing.T) {
		_, root := deleteScanned(t, deleteShopFiles())
		tree := deleteSnapshot(t, root)

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		got := deleteRun(ctx, strings.NewReader(""), false, "delete", "--dry-run")

		assert.Equal(t, exitFailure, got.code)
		assert.Equal(t, "Error: interrupted\n", got.stderr)
		assert.Contains(t, got.stdout, "NOT REACHED (interrupted first)\n")
		assert.Equal(t, tree, deleteSnapshot(t, root))
	})
}

func TestDelete_interruptedAtAQuestion(t *testing.T) {
	tests := []struct {
		name string
		// The interrupt comes before the byte at this offset of the answers is read.
		at      int
		answers string
		stderr  string
	}{
		{name: "at the first question", answers: "y\nyes\n", stderr: deleteAskBuild + "\n"},
		{name: "at the second, after a yes", at: 2, answers: "y\nyes\n", stderr: deleteAskBuild + deleteAskDeps + "\n"},
		{name: "after the last answer", at: 5, answers: "y\nyes\n", stderr: deleteAskBuild + deleteAskDeps},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache, root := deleteShop(t)
			tree, saved := deleteSnapshot(t, root), deleteSavedFile(t, cache)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			in := &deleteHook{text: tt.answers, at: tt.at, hook: cancel}
			got := deleteRun(ctx, in, true, "delete")

			assert.Equal(t, exitFailure, got.code)
			assert.True(t, strings.HasPrefix(got.stderr, tt.stderr), got.stderr)
			assert.True(t, strings.HasSuffix(got.stderr, "Error: interrupted: nothing was deleted\n"), got.stderr)
			assert.NotContains(t, got.stdout, "Freed")
			assert.NotContains(t, got.stdout, "NOT REACHED")
			assert.Equal(t, tree, deleteSnapshot(t, root))
			assert.Equal(t, saved, deleteSavedFile(t, cache))
		})
	}
}

// On Windows, Ctrl+C at a question reads as the end of input, and the interrupt
// follows. A yes given before must not be acted on.
func TestDelete_interruptAfterTheEndOfInput(t *testing.T) {
	tests := []struct {
		name      string
		interrupt bool
		code      int
		gone      []string
	}{
		{name: "an interrupt follows", interrupt: true, code: exitFailure},
		{name: "none follows", code: exitOK, gone: deleteBuilds},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, root := deleteShop(t)

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				// "y" to the first question, then the input ends.
				in := &deleteHook{text: "y\n", at: 2, hook: func() {
					if tt.interrupt {
						time.AfterFunc(interruptWait/5, cancel)
					}
				}}

				got := deleteRun(ctx, in, true, "delete")

				assert.Equal(t, tt.code, got.code, got.stderr)
				assert.True(t, strings.HasPrefix(got.stderr, deleteAskBuild+deleteAskDeps+"\n"), got.stderr)
			})

			deleteAssertGone(t, root, tt.gone)
		})
	}
}

// What happens between two folders of a run.
func TestDelete_stoppedWhileDeleting(t *testing.T) {
	tests := []struct {
		name string
		// then is what happens once the first folder is gone.
		then func(t *testing.T, root string, cancel func())
		// after finds the tree again.
		after  func(root string) string
		report []string
		stderr string
	}{
		{
			name:  "an interrupt",
			then:  func(_ *testing.T, _ string, cancel func()) { cancel() },
			after: func(root string) string { return root },
			report: []string{
				"NOT REACHED (interrupted first)\n",
				"Freed 100 B. Kept 2 dependency folders.\n",
			},
			stderr: "Error: interrupted\n",
		},
		{
			name: "the scanned folder is moved away",
			then: func(t *testing.T, root string, _ func()) {
				t.Helper()
				require.NoError(t, os.Rename(root, root+"-moved"))
				t.Cleanup(func() { assert.NoError(t, os.Rename(root+"-moved", root)) })
			},
			after:  func(root string) string { return root + "-moved" },
			report: []string{"Freed 100 B. Kept 2 build output folders and 2 dependency folders.\n"},
			stderr: "Error: ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache, root := deleteScanned(t, deleteShopFiles())

			parent, cancel := context.WithCancel(t.Context())
			defer cancel()

			ctx := &deleteWhenGone{
				Context: parent,
				path:    filepath.Join(root, "a", "target"),
				then:    func() { tt.then(t, root, cancel) },
			}

			got := deleteRun(ctx, strings.NewReader("y\nn\n"), true, "delete")

			assert.Equal(t, exitFailure, got.code)

			for _, want := range tt.report {
				assert.Contains(t, got.stdout, want)
			}

			assert.Contains(t, got.stderr, tt.stderr)
			deleteAssertGone(t, tt.after(root), deleteBuilds[:1])
			assert.Equal(t, []string{"b/target", "c/target", "d/node_modules", "e/node_modules"},
				deleteListed(t, cache, root))
		})
	}
}

// A question that can't be asked or answered deletes nothing, even after a yes.
func TestDelete_questionFails(t *testing.T) {
	tests := []struct {
		name string
		in   io.Reader
		// failOn is the write to stderr that fails, counted from 1; 0 is none.
		failOn  int
		message string
	}{
		{
			name: "the first can't be written", in: strings.NewReader("y\nyes\n"),
			failOn: 1, message: "asking a question",
		},
		{
			name: "the second can't be written", in: strings.NewReader("y\nyes\n"),
			failOn: 2, message: "asking a question",
		},
		{
			name:    "the second answer can't be read",
			in:      io.MultiReader(strings.NewReader("y\n"), iotest.ErrReader(errPromptBroken)),
			message: "reading the answer",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache, root := deleteScanned(t, deleteShopFiles())
			tree, saved := deleteSnapshot(t, root), deleteSavedFile(t, cache)

			var stdout bytes.Buffer

			stderr := &promptWriter{failOn: tt.failOn}

			command := newRootCmd(func() bool { return true }, os.UserConfigDir)
			command.SetIn(tt.in)

			code := execute(t.Context(), command, []string{"delete"}, &stdout, stderr)

			assert.Equal(t, exitFailure, code)
			assert.Contains(t, stderr.written.String(), "Error: "+tt.message)
			assert.NotContains(t, stdout.String(), "Freed")
			assert.Equal(t, tree, deleteSnapshot(t, root))
			assert.Equal(t, saved, deleteSavedFile(t, cache))
		})
	}
}

// With nothing deleted or gone there is nothing to take out of the saved scan.
func TestDelete_nothingLeftTheDisk(t *testing.T) {
	cache, root := deleteScanned(t, map[string]int{"a/pom.xml": 0, "a/target/a.jar": 1})
	require.NoError(t, os.Remove(filepath.Join(root, "a", "pom.xml")))

	saved := deleteSavedFile(t, cache)

	// A scan saved meanwhile would be warned about, if there were anything to remove.
	got := deleteRun(t.Context(), &deleteHook{text: "y\n", hook: func() {
		deleteEdit(t, cache, func(scan *store.Scan) { scan.ScannedAt = scan.ScannedAt.Add(time.Second) })
		saved = deleteSavedFile(t, cache)
	}}, true, "delete")

	assert.Equal(t, exitPartial, got.code, got.stderr)
	assert.NotContains(t, got.stderr, "Warning")
	assert.Contains(t, got.stdout, "Freed 0 B.\n")
	assert.DirExists(t, filepath.Join(root, "a", "target"))
	assert.Equal(t, saved, deleteSavedFile(t, cache))
}

// The deletion has happened, so a saved scan that can't be updated is only a
// warning.
func TestDelete_savedScanNotUpdated(t *testing.T) {
	tests := []struct {
		name string
		// meanwhile happens while the first question waits.
		meanwhile func(t *testing.T, cache string)
		warning   string
	}{
		{
			name: "another scan has been saved",
			meanwhile: func(t *testing.T, cache string) {
				t.Helper()
				deleteEdit(t, cache, func(scan *store.Scan) {
					scan.ScannedAt = scan.ScannedAt.Add(time.Second)
					scan.Folders = []scanner.Folder{}
				})
			},
			warning: "Warning: updating the saved scan: another scan has been saved meanwhile. " +
				"This does not change what was deleted.\n",
		},
		{
			name: "the saved scan is damaged",
			meanwhile: func(t *testing.T, cache string) {
				t.Helper()
				require.NoError(t, os.WriteFile(filepath.Join(cache, "sapu", "last-scan.json"), nil, 0o600))
			},
			warning: "Warning: updating the saved scan: loading the scan from ",
		},
		{
			name: "no cache folder any more",
			meanwhile: func(t *testing.T, _ string) {
				t.Helper()

				for _, name := range deleteCacheVariables {
					t.Setenv(name, "")
				}
			},
			warning: "Warning: updating the saved scan: ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache, root := deleteScanned(t, deleteShopFiles())

			in := &deleteHook{text: "y\nyes\n", hook: func() { tt.meanwhile(t, cache) }}
			got := deleteRun(t.Context(), in, true, "delete")

			assert.Equal(t, exitOK, got.code, got.stderr)
			assert.Contains(t, got.stderr, tt.warning)
			assert.Contains(t, got.stderr, "This does not change what was deleted.\n")
			assert.NotContains(t, got.stderr, "Error:")
			assert.True(t, strings.HasSuffix(got.stdout, "Freed 612 B.\n"), got.stdout)
			deleteAssertGone(t, root, slices.Concat(deleteBuilds, deleteDeps))
		})
	}
}

func TestDelete_outputFails(t *testing.T) {
	tests := []struct {
		name string
		args []string
		// on is the text whose write fails.
		on   string
		gone []string
		left int
	}{
		{name: "the header", on: "Scanned", left: 5},
		{name: "the list", on: "BUILD OUTPUT", left: 5},
		{name: "the preview", args: []string{"--dry-run"}, on: "Would free", left: 5},
		{name: "the report of no", on: "Freed 0 B", left: 5},
		{name: "the report", on: "Freed 612 B", gone: slices.Concat(deleteBuilds, deleteDeps)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache, root := deleteScanned(t, deleteShopFiles())

			answers := "y\nyes\n"
			if tt.name == "the report of no" {
				answers = "n\nno\n"
			}

			var stderr bytes.Buffer

			command := newRootCmd(func() bool { return true }, os.UserConfigDir)
			command.SetIn(strings.NewReader(answers))

			code := execute(t.Context(), command, append([]string{"delete"}, tt.args...), deleteFailOn(tt.on), &stderr)

			assert.Equal(t, exitFailure, code)
			assert.Contains(t, stderr.String(), errPromptBroken.Error())
			deleteAssertGone(t, root, tt.gone)
			// What was deleted leaves the saved scan all the same.
			assert.Len(t, deleteListed(t, cache, root), tt.left)
		})
	}
}

// deleteWithout is the snapshot with the folders at names, and all in them, left
// out.
func deleteWithout(snapshot map[string]int64, names []string) map[string]int64 {
	left := map[string]int64{}

	for path, size := range snapshot {
		slashed := filepath.ToSlash(path)
		inside := slices.ContainsFunc(names, func(name string) bool {
			return slashed == name || strings.HasPrefix(slashed, name+"/")
		})

		if !inside {
			left[path] = size
		}
	}

	return left
}

const deleteAskBoth = "Delete 3 build output folders (4.9 GB) and 2 dependency folders (735 MB)? " +
	"You will need to download the dependencies again. [y/N] "

// R16: one case or more for every row of "Questions by option" in
// docs/v5/TECH.md.
func TestDelete_Options(t *testing.T) {
	const (
		noTerminal = "Error: delete asks before it removes anything, so it needs a terminal; " +
			"--yes deletes without asking, and --dry-run works without one\n"
		allKept = "Freed 0 B. Kept 3 build output folders and 2 dependency folders.\n"
		keptDep = "Freed 600 B. Kept 2 dependency folders.\n"
		freed   = "Freed 612 B.\n"
	)

	everything := slices.Concat(deleteBuilds, deleteDeps)

	tests := []struct {
		name     string
		args     []string
		terminal bool
		answers  string
		code     int
		stderr   string
		// report ends stdout, after the list.
		report string
		gone   []string
	}{
		{
			name: "no option at a terminal asks twice", terminal: true, answers: "y\nn\n",
			stderr: deleteAskBuild + deleteAskDeps, report: keptDep, gone: deleteBuilds,
		},
		{name: "no option without a terminal refuses", answers: "y\nyes\n", code: exitFailure, stderr: noTerminal},
		{
			name: "yes at a terminal deletes and keeps dependencies", args: []string{"--yes"},
			terminal: true, answers: "n\nno\n", report: keptDep, gone: deleteBuilds,
		},
		{
			name: "yes without a terminal deletes and keeps dependencies", args: []string{"--yes"},
			report: keptDep, gone: deleteBuilds,
		},
		{
			name: "deps at a terminal asks once, yes", args: []string{"--deps"}, terminal: true,
			answers: "y\n", stderr: deleteAskBoth, report: freed, gone: everything,
		},
		{
			name: "deps at a terminal asks once, no", args: []string{"--deps"}, terminal: true,
			answers: "n\ny\n", stderr: deleteAskBoth, report: allKept,
		},
		{
			name: "deps without a terminal refuses", args: []string{"--deps"},
			answers: "y\n", code: exitFailure, stderr: noTerminal,
		},
		{
			name: "yes and deps at a terminal delete everything", args: []string{"--yes", "--deps"},
			terminal: true, answers: "n\n", report: freed, gone: everything,
		},
		{
			name: "yes and deps without a terminal delete everything", args: []string{"--yes", "--deps"},
			report: freed, gone: everything,
		},
		{
			name: "deps with only dependencies asks about them", args: []string{"--deps", "--type", "node"},
			terminal: true, answers: "y\n",
			stderr: "Delete 2 dependency folders (735 MB)? You will need to download them again. [y/N] ",
			report: "Freed 12 B.\n", gone: deleteDeps,
		},
		{
			name: "deps with only build output asks about it", args: []string{"--deps", "--type", "maven"},
			terminal: true, answers: "y\n", stderr: deleteAskBuild, report: "Freed 600 B.\n", gone: deleteBuilds,
		},
		{
			name: "yes with only dependencies keeps them", args: []string{"--yes", "--type", "node"},
			report: "Freed 0 B. Kept 2 dependency folders.\n",
		},
		{
			name: "dry run wins over yes", args: []string{"--yes", "--dry-run"},
			report: "Would free 600 B from 3 build output folders. Nothing was deleted.\n",
		},
		{
			name: "dry run wins over yes and deps", args: []string{"--yes", "--deps", "--dry-run"},
			report: "Would free 600 B from 3 build output folders and 12 B from 2 dependency folders. " +
				"Nothing was deleted.\n",
		},
		{
			name: "dry run with deps asks nothing", args: []string{"--deps", "--dry-run"},
			terminal: true, answers: "y\n",
			report: "Would free 600 B from 3 build output folders and 12 B from 2 dependency folders. " +
				"Nothing was deleted.\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, root := deleteShop(t)
			before := deleteSnapshot(t, root)

			got := deleteRun(t.Context(), strings.NewReader(tt.answers), tt.terminal,
				append([]string{"delete"}, tt.args...)...)

			require.Equal(t, tt.code, got.code, got.stderr)
			assert.Equal(t, tt.stderr, got.stderr)
			assert.True(t, strings.HasSuffix(got.stdout, tt.report), got.stdout)
			assert.Equal(t, deleteWithout(before, tt.gone), deleteSnapshot(t, root))
		})
	}
}

// --yes skips the questions and no check.
func TestDelete_yesChecksAgain(t *testing.T) {
	_, root := deleteScanned(t, deleteShopFiles())
	require.NoError(t, os.Remove(filepath.Join(root, "a", "pom.xml")))

	before := deleteSnapshot(t, root)

	got := deleteRun(t.Context(), strings.NewReader(""), false, "delete", "--yes", "--deps")

	require.Equal(t, exitPartial, got.code, got.stderr)
	assert.Contains(t, got.stdout, "SKIPPED\n  ")
	assert.Equal(t,
		deleteWithout(before, []string{"b/target", "c/target", "d/node_modules", "e/node_modules"}),
		deleteSnapshot(t, root))
}

// deleteDocument is the JSON of "delete" as a script reads it.
type deleteDocument struct {
	SchemaVersion int    `json:"schema_version"`
	Root          string `json:"root"`
	ScannedAt     string `json:"scanned_at"`
	Folders       []struct {
		Path        string   `json:"path"`
		Project     string   `json:"project"`
		Types       []string `json:"types"`
		Kind        string   `json:"kind"`
		SizeBytes   int64    `json:"size_bytes"`
		LastChanged *string  `json:"last_changed"`
		Status      string   `json:"status"`
		Reason      *string  `json:"reason"`
	} `json:"folders"`
	Totals struct {
		BuildBytes      int64 `json:"build_bytes"`
		DependencyBytes int64 `json:"dependency_bytes"`
	} `json:"totals"`
	Problems []struct {
		Path    string `json:"path"`
		Message string `json:"message"`
	} `json:"problems"`
	FreedBytes int64 `json:"freed_bytes"`
	DryRun     bool  `json:"dry_run"`
}

// deleteDecode requires stdout to hold exactly one JSON document.
func deleteDecode(t *testing.T, stdout string) deleteDocument {
	t.Helper()

	decoder := json.NewDecoder(strings.NewReader(stdout))
	decoder.DisallowUnknownFields()

	var document deleteDocument

	require.NoError(t, decoder.Decode(&document), stdout)
	require.ErrorIs(t, decoder.Decode(new(any)), io.EOF, stdout)
	assert.Equal(t, 1, document.SchemaVersion)
	assert.NotNil(t, document.Folders, stdout)
	assert.NotNil(t, document.Problems, stdout)

	return document
}

// deleteStatuses maps each folder of the document, by its path below root, to its
// status and, after a colon, its reason.
func deleteStatuses(t *testing.T, root string, document deleteDocument) map[string]string {
	t.Helper()

	statuses := map[string]string{}

	for _, folder := range document.Folders {
		rel, err := filepath.Rel(root, folder.Path)
		require.NoError(t, err)

		status := folder.Status
		if folder.Reason != nil {
			status += ": " + *folder.Reason
		}

		statuses[filepath.ToSlash(rel)] = status
	}

	return statuses
}

// deleteStatus gives every folder of deleteShopFiles one of two statuses.
func deleteStatus(builds, dependencies string) map[string]string {
	statuses := map[string]string{}

	for _, name := range deleteBuilds {
		statuses[name] = builds
	}

	for _, name := range deleteDeps {
		statuses[name] = dependencies
	}

	return statuses
}

func TestDelete_JSON(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		terminal bool
		answers  string
		want     map[string]string
		freed    int64
		dryRun   bool
		// question ends stderr, which is empty without one.
		question string
		gone     []string
	}{
		{
			name: "yes", args: []string{"--yes"},
			want: deleteStatus("deleted", "kept"), freed: 600, gone: deleteBuilds,
		},
		{
			name: "yes and deps", args: []string{"--yes", "--deps"},
			want: deleteStatus("deleted", "deleted"), freed: 612, gone: slices.Concat(deleteBuilds, deleteDeps),
		},
		{
			name: "asked, yes then no", terminal: true, answers: "y\nn\n",
			want: deleteStatus("deleted", "kept"), freed: 600,
			question: deleteAskDepsSmall, gone: deleteBuilds,
		},
		{
			name: "asked once, no", args: []string{"--deps"}, terminal: true, answers: "n\n",
			want:     deleteStatus("kept", "kept"),
			question: "You will need to download the dependencies again. [y/N] ",
		},
		{
			name: "dry run", args: []string{"--dry-run"},
			want: deleteStatus("would-delete", "would-delete"), dryRun: true,
		},
		{
			name: "dry run with yes", args: []string{"--dry-run", "--yes"},
			want: deleteStatus("would-delete", "kept"), dryRun: true,
		},
		{name: "nothing found", args: []string{"--yes", "--type", "rust"}, want: map[string]string{}},
		{name: "nothing found, at a terminal", args: []string{"--type", "rust"}, terminal: true, want: map[string]string{}},
		{
			name: "a preview of nothing", args: []string{"--dry-run", "--type", "rust"},
			want: map[string]string{}, dryRun: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, root := deleteScanned(t, deleteShopFiles())
			before := deleteSnapshot(t, root)
			list := deleteRun(t.Context(), strings.NewReader(""), true, "list")

			got := deleteRun(t.Context(), strings.NewReader(tt.answers), tt.terminal,
				append([]string{"delete", "--json"}, tt.args...)...)

			require.Equal(t, exitOK, got.code, got.stderr)

			document := deleteDecode(t, got.stdout)
			assert.Equal(t, root, document.Root)
			assert.Equal(t, tt.want, deleteStatuses(t, root, document))
			assert.Equal(t, tt.freed, document.FreedBytes)
			assert.Equal(t, tt.dryRun, document.DryRun)
			assert.Equal(t, deleteWithout(before, tt.gone), deleteSnapshot(t, root))

			if tt.question == "" {
				assert.Empty(t, got.stderr)

				return
			}

			// What is asked about is listed on stderr, as "list" shows it.
			assert.True(t, strings.HasPrefix(got.stderr, list.stdout), got.stderr)
			assert.True(t, strings.HasSuffix(got.stderr, tt.question), got.stderr)
		})
	}
}

// The second question of deleteShopFiles with the sizes on disk.
const deleteAskDepsSmall = "Also delete 2 dependency folders (12 B)? You will need to download them again. [y/N] "

// A path is scanned first: with --json its list goes to stderr, and only when
// there is a question.
func TestDelete_JSONOfAPath(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		listed bool
	}{
		{name: "asked", listed: true},
		{name: "not asked", args: []string{"--yes"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deleteCache(t)
			root := deleteTree(t, deleteShopFiles())

			got := deleteAnswer(t, "y\nn\n", append([]string{"delete", root, "--json"}, tt.args...)...)

			require.Equal(t, exitOK, got.code, got.stderr)
			assert.Equal(t, deleteStatus("deleted", "kept"), deleteStatuses(t, root, deleteDecode(t, got.stdout)))
			assert.Equal(t, tt.listed, strings.HasPrefix(got.stderr, "BUILD OUTPUT\n"), got.stderr)
			assert.NotContains(t, got.stderr, "Scanned ")
			deleteAssertGone(t, root, deleteBuilds)
		})
	}
}

// Skipped, failed and gone folders, and a folder the scan could not check.
func TestDelete_JSONLeftBehind(t *testing.T) {
	files := deleteShopFiles()
	// Outside Git a Makefile project is skipped.
	files["f/Makefile"], files["f/build/x"] = 0, 1

	cache, root := deleteScanned(t, files)
	require.NoError(t, os.Remove(filepath.Join(root, "a", "pom.xml")))
	require.NoError(t, os.RemoveAll(filepath.Join(root, "c", "target")))
	deleteBlock(t, filepath.Join(root, "b"), filepath.Join("target", "b.jar"))
	deleteEdit(t, cache, func(scan *store.Scan) {
		scan.Problems = []store.Problem{{Path: "/locked", Message: "denied"}}
	})

	got := deleteRun(t.Context(), strings.NewReader(""), false, "delete", "--yes", "--deps", "--json")

	require.Equal(t, exitPartial, got.code, got.stderr)
	assert.Equal(t, "Warning: /locked: denied\n", got.stderr)

	document := deleteDecode(t, got.stdout)
	statuses := deleteStatuses(t, root, document)

	assert.Equal(t, "gone", statuses["c/target"])
	assert.True(t, strings.HasPrefix(statuses["a/target"], "skipped: "), statuses["a/target"])
	assert.True(t, strings.HasPrefix(statuses["b/target"], "failed: "), statuses["b/target"])
	assert.True(t, strings.HasPrefix(statuses["f/build"], "skipped: "), statuses["f/build"])
	assert.Equal(t, "deleted", statuses["d/node_modules"])
	assert.Equal(t, int64(12), document.FreedBytes)
	assert.Equal(t, "/locked", document.Problems[0].Path)
}

// After a fatal error stdout is empty.
func TestDelete_JSONFatal(t *testing.T) {
	_, root := deleteScanned(t, deleteShopFiles())
	before := deleteSnapshot(t, root)

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	tests := []struct {
		name      string
		args      []string
		terminal  bool
		cancelled bool
	}{
		{name: "no terminal"},
		{name: "no terminal with deps", args: []string{"--deps"}},
		{name: "unknown type", args: []string{"--yes", "--type", "cobol"}},
		{name: "missing path", args: []string{"--yes", filepath.Join(root, "absent")}},
		{name: "interrupted at a question", cancelled: true, terminal: true},
		{name: "an interrupted preview", cancelled: true, args: []string{"--dry-run"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			if tt.cancelled {
				ctx = cancelled
			}

			got := deleteRun(ctx, strings.NewReader("y\nyes\n"), tt.terminal,
				append([]string{"delete", "--json"}, tt.args...)...)

			assert.Equal(t, exitFailure, got.code)
			assert.Empty(t, got.stdout)
			assert.Contains(t, got.stderr, "Error: ")
			assert.Equal(t, before, deleteSnapshot(t, root))
		})
	}

	t.Run("the scanned folder is gone before a preview", func(t *testing.T) {
		require.NoError(t, os.Rename(root, root+"-moved"))
		t.Cleanup(func() { assert.NoError(t, os.Rename(root+"-moved", root)) })

		got := deleteRun(t.Context(), strings.NewReader(""), false, "delete", "--json", "--dry-run")

		assert.Equal(t, exitFailure, got.code)
		assert.Empty(t, got.stdout)
		assert.Contains(t, got.stderr, "Error: ")
	})

	t.Run("the scanned folder is gone before a deletion", func(t *testing.T) {
		require.NoError(t, os.Rename(root, root+"-moved"))
		t.Cleanup(func() { assert.NoError(t, os.Rename(root+"-moved", root)) })

		got := deleteRun(t.Context(), strings.NewReader(""), false, "delete", "--json", "--yes")

		assert.Equal(t, exitFailure, got.code)
		assert.Empty(t, got.stdout)
		assert.Contains(t, got.stderr, "Error: ")
	})

	t.Run("without a saved scan", func(t *testing.T) {
		deleteCache(t)

		got := deleteRun(t.Context(), strings.NewReader(""), false, "delete", "--json", "--yes")

		assert.Equal(t, exitFailure, got.code)
		assert.Empty(t, got.stdout)
	})
}

// Once deleting has started, the document says what became of each folder, even
// if the run then fails.
func TestDelete_JSONStoppedWhileDeleting(t *testing.T) {
	stopped := deleteStatus("not-reached", "kept")
	stopped["a/target"] = "deleted"
	moved := deleteStatus("kept", "kept")
	moved["a/target"] = "deleted"

	tests := []struct {
		name string
		// then is what happens once the first folder is gone.
		then   func(t *testing.T, root string, cancel func())
		want   map[string]string
		stderr string
	}{
		{
			name:   "an interrupt",
			then:   func(_ *testing.T, _ string, cancel func()) { cancel() },
			want:   stopped,
			stderr: "Error: interrupted\n",
		},
		{
			name: "the scanned folder is moved away",
			then: func(t *testing.T, root string, _ func()) {
				t.Helper()
				require.NoError(t, os.Rename(root, root+"-moved"))
				t.Cleanup(func() { assert.NoError(t, os.Rename(root+"-moved", root)) })
			},
			want:   moved,
			stderr: "Error: checking ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, root := deleteScanned(t, deleteShopFiles())

			parent, cancel := context.WithCancel(t.Context())
			defer cancel()

			ctx := &deleteWhenGone{
				Context: parent,
				path:    filepath.Join(root, "a", "target"),
				then:    func() { tt.then(t, root, cancel) },
			}

			got := deleteRun(ctx, strings.NewReader(""), false, "delete", "--json", "--yes")

			require.Equal(t, exitFailure, got.code)
			assert.True(t, strings.HasPrefix(got.stderr, tt.stderr), got.stderr)

			document := deleteDecode(t, got.stdout)
			assert.Equal(t, tt.want, deleteStatuses(t, root, document))
			assert.Equal(t, int64(100), document.FreedBytes)
		})
	}
}

// A list that can't be shown leaves nothing to ask about, and a document that
// can't be written ends with 1.
func TestDelete_JSONOutputFails(t *testing.T) {
	tests := []struct {
		name string
		args []string
		// stderrFails fails the first write to stderr, else stdout fails.
		stderrFails bool
		gone        []string
	}{
		{name: "the list on stderr", stderrFails: true},
		{name: "a preview", args: []string{"--dry-run"}},
		{name: "nothing to delete", args: []string{"--yes", "--type", "rust"}},
		{name: "the answer no", args: []string{"--deps"}},
		{name: "a deletion", args: []string{"--yes"}, gone: deleteBuilds},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, root := deleteScanned(t, deleteShopFiles())
			before := deleteSnapshot(t, root)

			var stdout io.Writer = deleteFailOn("schema_version")

			stderr := &promptWriter{}
			if tt.stderrFails {
				stdout, stderr.failOn = &bytes.Buffer{}, 1
			}

			command := newRootCmd(func() bool { return true }, os.UserConfigDir)
			command.SetIn(strings.NewReader("n\n"))

			code := execute(t.Context(), command, append([]string{"delete", "--json"}, tt.args...), stdout, stderr)

			assert.Equal(t, exitFailure, code)
			assert.Contains(t, stderr.written.String(), errPromptBroken.Error())
			assert.Equal(t, deleteWithout(before, tt.gone), deleteSnapshot(t, root))
		})
	}
}
