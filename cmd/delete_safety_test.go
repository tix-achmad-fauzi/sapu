//nolint:paralleltest // Tests here set the cache folder in the environment, so they run one at a time.
package cmd

// These tests run the real delete command on temporary trees and compare
// everything below a test's base folder, before and after: folders, files with
// their content, and links with their targets. A test that expects something to
// be kept has a folder that must go too, so that none passes because nothing
// happened.

import (
	"cmp"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
	"github.com/tix-achmad-fauzi/sapu/internal/store"
)

const (
	// safetyYes answers yes to both questions.
	safetyYes = "y\nyes\n"
	// safetyControl is a folder that a run must delete.
	safetyControl = "root/a/target"
)

// safetyBase gives the test a cache folder of its own, and a base folder with
// its links resolved. The tests scan base/root, and base/outside is beyond it.
func safetyBase(t *testing.T) (cache, base, root string) {
	t.Helper()

	cache = deleteCache(t)

	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	return cache, base, safetyPath(base, "root")
}

// safetyPath is the path of name, written with "/", below base.
func safetyPath(base, name string) string {
	return filepath.Join(base, filepath.FromSlash(name))
}

// safetyWrite creates the entries below base. A name ending in "/" is a folder,
// and "name=text" is a file holding text.
func safetyWrite(t *testing.T, base string, entries ...string) {
	t.Helper()

	for _, entry := range entries {
		name, text, _ := strings.Cut(entry, "=")
		path := safetyPath(base, name)

		if strings.HasSuffix(name, "/") {
			require.NoError(t, os.MkdirAll(path, 0o750))

			continue
		}

		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
	}
}

// safetyGit runs Git in dir. TestMain keeps it away from the developer's
// settings.
func safetyGit(t *testing.T, dir string, args ...string) {
	t.Helper()

	settings := []string{
		"-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgSign=false",
		// After a commit, Git would go on in the background and change the files
		// that a test compares.
		"-c", "maintenance.auto=false",
	}
	command := exec.CommandContext(t.Context(), "git", append(settings, args...)...) //nolint:gosec // G204: a test folder.
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
}

// safetyRepository makes a Git repository at dir with the entries, and commits
// what it does not ignore among its .gitignore and marker files.
func safetyRepository(t *testing.T, dir, ignore string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(dir, 0o750))
	safetyGit(t, dir, "init", "--quiet")
	safetyWrite(t, dir, ".gitignore="+ignore)
	safetyGit(t, dir, "add", ".gitignore")
	safetyGit(t, dir, "commit", "--quiet", "--message", "test")
}

// safetyCommit commits the file, ignored or not, to the repository at dir.
func safetyCommit(t *testing.T, dir, name string) {
	t.Helper()

	safetyGit(t, dir, "add", "--force", filepath.FromSlash(name))
	safetyGit(t, dir, "commit", "--quiet", "--message", "test")
}

// safetyTree is everything below base, by its path written with "/". No link is
// followed.
func safetyTree(t *testing.T, base string) map[string]string {
	t.Helper()

	found := map[string]string{}

	require.NoError(t, filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		name, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}

		info, err := entry.Info()
		if err != nil {
			return err
		}

		var what string

		switch {
		case info.IsDir():
			what = "folder " + info.Mode().Perm().String()
		case info.Mode().IsRegular():
			data, err := os.ReadFile(path) //nolint:gosec // G304: a test folder.
			if err != nil {
				return err
			}

			what = "file " + info.Mode().Perm().String() + " " + string(data)
		default:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}

			what = "link " + target
		}

		found[filepath.ToSlash(name)] = what

		return nil
	}))

	return found
}

// safetyAssertOnlyDeleted requires that of everything in before, which was
// taken of base, exactly the folders gone are no longer there, with what they
// held. Without any, nothing at all has changed.
func safetyAssertOnlyDeleted(t *testing.T, base string, before map[string]string, gone ...string) {
	t.Helper()

	want := maps.Clone(before)

	for _, name := range gone {
		require.True(t, strings.HasPrefix(before[name], "folder "), "%s was not there to delete", name)

		maps.DeleteFunc(want, func(path, _ string) bool {
			return path == name || strings.HasPrefix(path, name+"/")
		})
	}

	assert.Equal(t, want, safetyTree(t, base))
}

// safetyScan saves a scan of root.
func safetyScan(t *testing.T, root string) {
	t.Helper()

	got := deleteRun(t.Context(), strings.NewReader(""), false, "scan", root)
	require.Contains(t, []int{exitOK, exitPartial}, got.code, got.stderr)
}

// safetyKept requires the report to give a reason for keeping the folder at
// path, holding the text.
func safetyKept(t *testing.T, got deleteResult, path, reason string) {
	t.Helper()

	for line := range strings.SplitSeq(got.stdout, "\n") {
		if text, ok := strings.CutPrefix(line, "  "+path+": "); ok && strings.Contains(text, reason) {
			return
		}
	}

	assert.Fail(t, "not reported as kept", "%s with %q in:\n%s", path, reason, got.stdout)
}

// safetySkippedByScan requires the list of the scan to give a reason for
// skipping the folder at path, holding the text.
func safetySkippedByScan(t *testing.T, got deleteResult, path, reason string) {
	t.Helper()

	for line := range strings.SplitSeq(got.stdout, "\n") {
		if text, ok := strings.CutPrefix(line, path+" "); ok && strings.Contains(text, reason) {
			return
		}
	}

	assert.Fail(t, "not listed as skipped", "%s with %q in:\n%s", path, reason, got.stdout)
}

// safetyTiming is a moment at which something changes after the scan, which
// includes root/a, the module of safetyControl.
type safetyTiming struct {
	name string
	// run runs delete on the saved scan of root, calling change at its moment.
	run func(t *testing.T, root string, change func()) deleteResult
	// controlFirst says that the control folder is deleted before the change.
	controlFirst bool
}

func safetyTimings() []safetyTiming {
	return []safetyTiming{
		{
			name: "after the scan",
			run: func(t *testing.T, _ string, change func()) deleteResult {
				t.Helper()
				change()

				return deleteAnswer(t, safetyYes, "delete")
			},
		},
		{
			name: "while the question waits",
			run: func(t *testing.T, _ string, change func()) deleteResult {
				t.Helper()

				return deleteRun(t.Context(), &deleteHook{text: safetyYes, hook: change}, true, "delete")
			},
		},
		{
			name: "after the first folder",
			run: func(t *testing.T, root string, change func()) deleteResult {
				t.Helper()

				ctx := &deleteWhenGone{Context: t.Context(), path: safetyPath(root, "a/target"), then: change}

				return deleteRun(ctx, strings.NewReader(safetyYes), true, "delete")
			},
			controlFirst: true,
		},
	}
}

// safetyRunChanged scans root, makes the change at the timing while deleting,
// and requires that nothing but the control folder was deleted from what the
// change left.
func safetyRunChanged(t *testing.T, timing safetyTiming, base string, change func()) deleteResult {
	t.Helper()

	root := safetyPath(base, "root")
	require.DirExists(t, safetyPath(base, safetyControl))
	safetyScan(t, root)

	var before map[string]string

	got := timing.run(t, root, func() {
		change()

		before = safetyTree(t, base)
	})

	require.NotNil(t, before, "the change was never made: %s", got.stderr)
	require.NoDirExists(t, safetyPath(base, safetyControl), got.stderr)

	if timing.controlFirst {
		safetyAssertOnlyDeleted(t, base, before)
	} else {
		safetyAssertOnlyDeleted(t, base, before, safetyControl)
	}

	return got
}

// R7: in a Git project, a folder is deleted only if it holds no tracked file and
// Git ignores everything in it.
func TestDeleteSafety_gitGuarantee(t *testing.T) {
	// root/a/target is the control. ignore is the repository's .gitignore.
	tests := []struct {
		name    string
		ignore  string
		files   []string
		commit  []string
		kept    string
		answers string
		reason  string
		// deps is a folder of dependencies that must go.
		deps []string
	}{
		{
			name: "a tracked file in an ignored folder", ignore: "target/\n",
			files: []string{"b/pom.xml", "b/target/built=jar", "b/target/keep=mine"}, commit: []string{"b/target/keep"},
			kept: "b/target", reason: "tracked",
		},
		{
			name: "a file that Git does not ignore", ignore: "a/target/\n*.class\n",
			files: []string{"b/pom.xml", "b/target/A.class=built", "b/target/notes.txt=mine"},
			kept:  "b/target", reason: "not ignore",
		},
		{
			name: "a folder that nothing ignores", ignore: "a/target/\n",
			files: []string{"b/pom.xml", "b/target/built=jar"},
			kept:  "b/target", reason: "not ignore",
		},
		{
			name: "a committed vendor folder of PHP", ignore: "target/\nnode_modules/\n",
			files: []string{
				"b/composer.json", "b/vendor/lib/code.php=theirs",
				"c/package.json", "c/node_modules/dep/index.js=x",
			},
			commit: []string{"b/vendor/lib/code.php"}, kept: "b/vendor", reason: "tracked",
			deps: []string{"root/c/node_modules"},
		},
		{
			name: "a committed vendor folder of Go", ignore: "target/\n",
			files:  []string{"b/go.mod", "b/vendor/modules.txt=mine"},
			commit: []string{"b/vendor/modules.txt"}, kept: "b/vendor", reason: "tracked",
		},
		{
			name: "one committed file in an ignored vendor folder", ignore: "target/\nvendor/\n",
			files:  []string{"b/composer.json", "b/vendor/autoload.php=built", "b/vendor/own/patch.php=mine"},
			commit: []string{"b/vendor/own/patch.php"}, kept: "b/vendor", reason: "tracked",
		},
	}

	for _, tt := range tests {
		for _, withPath := range []bool{false, true} {
			name := tt.name + ", saved scan"
			if withPath {
				name = tt.name + ", delete of a path"
			}

			t.Run(name, func(t *testing.T) {
				_, base, root := safetyBase(t)
				safetyRepository(t, root, tt.ignore)
				safetyWrite(t, root, append([]string{"a/pom.xml", "a/target/built=jar"}, tt.files...)...)

				for _, name := range tt.commit {
					safetyCommit(t, root, name)
				}

				args := []string{"delete", root}
				if !withPath {
					safetyScan(t, root)

					args = []string{"delete"}
				}

				before := safetyTree(t, base)

				got := deleteAnswer(t, safetyYes, args...)

				require.Equal(t, exitPartial, got.code, got.stderr)
				safetySkippedByScan(t, got, safetyPath(root, tt.kept), tt.reason)
				safetyAssertOnlyDeleted(t, base, before, append([]string{safetyControl}, tt.deps...)...)
			})
		}
	}
}

// safetyMapping is one row of the table of built-in mappings in docs/PRD.md,
// with a file for each marker pattern and a folder for each folder pattern.
type safetyMapping struct {
	name, marker string
	folders      []string
	// gitOnly marks a type that is "Skipped" outside Git.
	gitOnly bool
}

func safetyMappings() []safetyMapping {
	return []safetyMapping{
		{name: "maven", marker: "pom.xml", folders: []string{"target"}},
		{name: "gradle", marker: "build.gradle.kts", folders: []string{"build"}},
		{name: "rust", marker: "Cargo.toml", folders: []string{"target"}},
		{name: "dotnet", marker: "app.csproj", folders: []string{"bin", "obj"}},
		{name: "zig", marker: "build.zig", folders: []string{"zig-out", ".zig-cache", "zig-cache", "zig-pkg"}},
		{name: "nextjs", marker: "next.config.js", folders: []string{".next", "out"}},
		{name: "nuxt", marker: "nuxt.config.ts", folders: []string{".nuxt", ".output"}},
		{name: "vite", marker: "vite.config.ts", folders: []string{"dist"}},
		{name: "angular", marker: "angular.json", folders: []string{"dist"}},
		{name: "laravel", marker: "artisan", folders: []string{"public/build"}},
		{name: "flutter", marker: "pubspec.yaml", folders: []string{"build"}},
		{name: "python", marker: "pyproject.toml", folders: []string{"build", "dist", ".venv", "venv"}},
		{name: "node", marker: "package.json", folders: []string{"node_modules"}},
		{name: "php", marker: "composer.json", folders: []string{"vendor"}},
		{name: "go", marker: "go.mod", folders: []string{"bin", "dist", "vendor"}, gitOnly: true},
		{name: "cmake", marker: "CMakeLists.txt", folders: []string{"build", "cmake-build-debug"}, gitOnly: true},
		{name: "meson", marker: "meson.build", folders: []string{"build", "builddir"}, gitOnly: true},
		{name: "make", marker: "Makefile", folders: []string{"build", "obj"}, gitOnly: true},
		{name: "vcpkg", marker: "vcpkg.json", folders: []string{"vcpkg_installed"}},
		{name: "odin", marker: "main.odin", folders: []string{"build", "bin"}, gitOnly: true},
	}
}

// R9: outside Git, the types marked "Skipped" are never deleted, and the others
// need marker, name and confirmation.
func TestDeleteSafety_outsideGit(t *testing.T) {
	_, base, root := safetyBase(t)

	table := safetyMappings()
	builtIn, err := mapping.BuiltIn()
	require.NoError(t, err)

	names := make([]string, 0, len(table))
	builtInNames := make([]string, 0, len(builtIn))

	for _, row := range table {
		names = append(names, row.name)
	}

	for _, mp := range builtIn {
		builtInNames = append(builtInNames, mp.Name)
	}

	require.Len(t, names, 20)
	require.ElementsMatch(t, names, builtInNames, "the table must cover every built-in mapping")

	var gone []string

	for _, row := range table {
		safetyWrite(t, root, row.name+"/"+row.marker)

		for _, folder := range row.folders {
			safetyWrite(t, root, row.name+"/"+folder+"/file=x")

			if !row.gitOnly {
				gone = append(gone, "root/"+row.name+"/"+folder)
			}
		}
	}

	// The names without a marker.
	for _, folder := range []string{"target", "build", "dist", "bin", "obj", "out", "node_modules", "vendor"} {
		safetyWrite(t, root, "plain/"+folder+"/file=x")
	}

	safetyScan(t, root)

	before := safetyTree(t, base)

	refused := deleteAnswer(t, "n\nno\n", "delete")
	require.Equal(t, exitOK, refused.code, refused.stderr)
	safetyAssertOnlyDeleted(t, base, before)

	got := deleteAnswer(t, safetyYes, "delete")

	require.Equal(t, exitPartial, got.code, got.stderr)
	safetyAssertOnlyDeleted(t, base, before, gone...)
}

// R11: the mapping and Git checks run again just before each folder is deleted.
func TestDeleteSafety_changedAfterScan(t *testing.T) {
	changes := []struct {
		name   string
		change func(t *testing.T, root string)
		reason string
	}{
		{
			name: "the marker is removed",
			change: func(t *testing.T, root string) {
				t.Helper()
				require.NoError(t, os.Remove(safetyPath(root, "b/pom.xml")))
			},
			reason: "`pom.xml`",
		},
		{
			name: "a file is committed",
			change: func(t *testing.T, root string) {
				t.Helper()
				safetyWrite(t, root, "b/target/keep=mine")
				safetyCommit(t, root, "b/target/keep")
			},
			reason: "tracked",
		},
		{
			name: "the ignore entry is removed",
			change: func(t *testing.T, root string) {
				t.Helper()
				safetyWrite(t, root, "b/.gitignore=")
			},
			reason: "not ignore",
		},
	}

	for _, tt := range changes {
		for _, timing := range safetyTimings() {
			t.Run(tt.name+" "+timing.name, func(t *testing.T) {
				_, base, root := safetyBase(t)
				safetyRepository(t, root, "")
				safetyWrite(t, root,
					"a/pom.xml", "a/.gitignore=target/\n", "a/target/built=jar",
					"b/pom.xml", "b/.gitignore=target/\n", "b/target/built=jar",
				)

				got := safetyRunChanged(t, timing, base, func() { tt.change(t, root) })

				assert.Equal(t, exitPartial, got.code, got.stderr)
				safetyKept(t, got, safetyPath(root, "b/target"), tt.reason)
			})
		}
	}
}

// safetyLinkKinds are the ways to link to a folder on this platform.
func safetyLinkKinds() map[string]func(t *testing.T, target, link string) {
	kinds := map[string]func(t *testing.T, target, link string){
		"symbolic link": func(t *testing.T, target, link string) {
			t.Helper()

			err := os.Symlink(target, link)
			if err != nil && runtime.GOOS == "windows" {
				t.Skipf("Windows refused to create the link: %v", err)
			}

			require.NoError(t, err)
		},
	}

	// A junction needs no right.
	if runtime.GOOS == "windows" {
		kinds["junction"] = func(t *testing.T, target, link string) {
			t.Helper()

			// cmd splits a path at a comma, which the temporary folder has when the
			// test's name has one, so it is given only the part below that folder.
			relative, err := filepath.Rel(filepath.Dir(link), target)
			require.NoError(t, err)

			command := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", filepath.Base(link), relative) //nolint:gosec // G204
			command.Dir = filepath.Dir(link)
			output, err := command.CombinedOutput()
			require.NoError(t, err, string(output))
		}
	}

	return kinds
}

// safetyReplace moves what is at from, below base, to the place to, and puts a
// link to it where it was.
func safetyReplace(t *testing.T, link func(t *testing.T, target, link string), base, from, to string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(filepath.Dir(safetyPath(base, to)), 0o750))
	require.NoError(t, os.Rename(safetyPath(base, from), safetyPath(base, to)))
	link(t, safetyPath(base, to), safetyPath(base, from))
}

// R12: a link that takes the place of a folder, or of a folder above it, is
// never followed, inside the scanned path or out of it.
func TestDeleteSafety_links(t *testing.T) {
	places := []struct {
		name string
		from string
		to   string
	}{
		{name: "the folder, to one outside", from: "root/b/target", to: "outside/target"},
		{name: "the folder, to one inside", from: "root/b/target", to: "root/src/target"},
		{name: "a parent, to one inside", from: "root/b", to: "root/moved"},
		{name: "a parent, to one outside", from: "root/b", to: "outside/b"},
	}

	for kind, link := range safetyLinkKinds() {
		for _, tt := range places {
			for _, timing := range safetyTimings() {
				t.Run(kind+" as "+tt.name+" "+timing.name, func(t *testing.T) {
					_, base, root := safetyBase(t)
					safetyWrite(t, root, "a/pom.xml", "a/target/built=jar", "b/pom.xml", "b/target/built=jar")

					got := safetyRunChanged(t, timing, base, func() {
						safetyReplace(t, link, base, tt.from, tt.to)
					})

					assert.Equal(t, exitPartial, got.code, got.stderr)
					safetyKept(t, got, safetyPath(root, "b/target"), "link")
					// The moved folder is still whole, where it went.
					attacked := "root/b/target"
					assert.FileExists(t, safetyPath(base, tt.to+strings.TrimPrefix(attacked, tt.from)+"/built"))
				})
			}
		}

		t.Run(kind+" there at the scan", func(t *testing.T) {
			_, base, root := safetyBase(t)
			safetyWrite(t, base,
				"root/a/pom.xml", "root/a/target/built=jar", "root/c/pom.xml",
				"outside/victim/precious=mine", "outside/project/pom.xml", "outside/project/target/built=jar",
			)
			// A link inside a folder to delete, one named as such a folder, and a
			// linked module.
			link(t, safetyPath(base, "outside/victim"), safetyPath(base, "root/a/target/away"))
			link(t, safetyPath(base, "outside/victim"), safetyPath(base, "root/c/target"))
			link(t, safetyPath(base, "outside/project"), safetyPath(base, "root/d"))

			before := safetyTree(t, base)

			got := deleteAnswer(t, safetyYes, "delete", root)

			require.Equal(t, exitOK, got.code, got.stderr)
			safetyAssertOnlyDeleted(t, base, before, safetyControl)
		})

		for _, timing := range []safetyTiming{safetyTimings()[0], safetyTimings()[2]} {
			t.Run(kind+" as the scanned folder "+timing.name, func(t *testing.T) {
				_, base, root := safetyBase(t)
				safetyWrite(t, root, "a/pom.xml", "a/target/built=jar", "b/pom.xml", "b/target/built=jar")
				safetyScan(t, root)

				var before map[string]string

				got := timing.run(t, root, func() {
					safetyReplace(t, link, base, "root", "moved")

					before = safetyTree(t, base)
				})

				require.Equal(t, exitFailure, got.code, got.stderr)
				assert.Contains(t, got.stderr, "scanned")
				require.NotNil(t, before)
				safetyAssertOnlyDeleted(t, base, before)

				// Only between two folders has one been deleted by then.
				if timing.controlFirst {
					assert.NoDirExists(t, safetyPath(base, "moved/a/target"))
				} else {
					assert.DirExists(t, safetyPath(base, "moved/a/target"))
				}

				assert.FileExists(t, safetyPath(base, "moved/b/target/built"))
			})
		}
	}
}

// R13: a folder that can't be removed, or read, is reported, and the others are
// still processed.
func TestDeleteSafety_failure(t *testing.T) {
	files := []string{
		"a/pom.xml", "a/target/built=jar", "b/pom.xml", "b/target/held/x=locked", "c/pom.xml", "c/target/built=jar",
	}

	t.Run("a folder that can't be removed", func(t *testing.T) {
		_, base, root := safetyBase(t)
		safetyWrite(t, root, files...)
		safetyScan(t, root)
		// Windows keeps the open file, and elsewhere its folder is read-only.
		deleteBlock(t, safetyPath(root, "b/target/held"), "x")

		before := safetyTree(t, base)

		got := deleteAnswer(t, safetyYes, "delete")

		require.Equal(t, exitPartial, got.code, got.stderr)
		assert.Contains(t, got.stdout, "FAILED (these folders may be partly deleted)\n")
		safetyKept(t, got, safetyPath(root, "b/target"), "deleting ")
		safetyAssertOnlyDeleted(t, base, before, "root/a/target", "root/c/target")
	})

	t.Run("a folder that can't be read", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("permissions don't stop this user from reading")
		}

		_, base, root := safetyBase(t)
		safetyWrite(t, root, files...)
		safetyScan(t, root)

		before := safetyTree(t, base)
		held := safetyPath(root, "b/target/held")
		info, err := os.Stat(held)
		require.NoError(t, err)
		require.NoError(t, os.Chmod(held, 0))
		t.Cleanup(func() { assert.NoError(t, os.Chmod(held, info.Mode().Perm())) })

		got := deleteAnswer(t, safetyYes, "delete")

		require.NoError(t, os.Chmod(held, info.Mode().Perm()))
		require.Equal(t, exitPartial, got.code, got.stderr)
		safetyKept(t, got, safetyPath(root, "b/target"), "can't be read completely")
		safetyAssertOnlyDeleted(t, base, before, "root/a/target", "root/c/target")
	})
}

// R10: a dry run changes nothing, and lists what the real run then lists.
func TestDeleteSafety_dryRun(t *testing.T) {
	cache, base, root := safetyBase(t)
	safetyWrite(t, root,
		"a/pom.xml", "a/target/built=jar", "a/b/c/pom.xml", "a/b/c/target/built=jar",
		"web/package.json", "web/node_modules/dep/index.js=x",
		"make/Makefile", "make/build/x=mine",
		"changed/pom.xml", "changed/target/built=jar",
		"gone/pom.xml", "gone/target/built=jar",
	)
	safetyScan(t, root)
	require.NoError(t, os.Remove(safetyPath(root, "changed/pom.xml")))
	require.NoError(t, os.RemoveAll(safetyPath(root, "gone/target")))

	before, saved := safetyTree(t, base), deleteSavedFile(t, cache)

	var dry deleteResult

	for _, terminal := range []bool{false, true} {
		dry = deleteRun(t.Context(), strings.NewReader(safetyYes), terminal, "delete", "--dry-run")

		require.Equal(t, exitPartial, dry.code, dry.stderr)
		assert.Empty(t, dry.stderr)
		assert.Equal(t, saved, deleteSavedFile(t, cache))
		safetyAssertOnlyDeleted(t, base, before)
	}

	wet := deleteAnswer(t, safetyYes, "delete")
	require.Equal(t, exitPartial, wet.code, wet.stderr)

	list, ok := strings.CutSuffix(dry.stdout,
		"Would free 6 B from 2 build output folders and 1 B from 1 dependency folder. Nothing was deleted.\n")
	require.True(t, ok, dry.stdout)
	wetList, ok := strings.CutSuffix(wet.stdout, "Freed 7 B.\n")
	require.True(t, ok, wet.stdout)
	assert.Equal(t, list, wetList)
	safetyKept(t, dry, safetyPath(root, "changed/target"), "`pom.xml`")
	safetyAssertOnlyDeleted(t, base, before, "root/a/target", "root/a/b/c/target", "root/web/node_modules")

	// With a path the scan is saved, and the tree is all the same.
	after := safetyTree(t, base)
	again := deleteRun(t.Context(), strings.NewReader(""), false, "delete", "--dry-run", root)

	require.Equal(t, exitPartial, again.code, again.stderr)
	safetyAssertOnlyDeleted(t, base, after)
}

// R16: without a terminal nothing is deleted.
func TestDeleteSafety_noTerminal(t *testing.T) {
	tests := []struct {
		name string
		// args follow "delete"; "ROOT" stands for the scanned folder.
		args []string
		gone []string
	}{
		{name: "the saved scan", gone: []string{safetyControl, "root/web/node_modules"}},
		{name: "a path", args: []string{"ROOT"}, gone: []string{safetyControl, "root/web/node_modules"}},
		{name: "one type", args: []string{"--type", "maven"}, gone: []string{safetyControl}},
		{name: "dependencies only", args: []string{"--type", "node"}, gone: []string{"root/web/node_modules"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache, base, root := safetyBase(t)
			safetyWrite(t, root,
				"a/pom.xml", "a/target/built=jar", "web/package.json", "web/node_modules/dep/index.js=x")
			safetyScan(t, root)

			args := []string{"delete"}
			for _, arg := range tt.args {
				args = append(args, strings.Replace(arg, "ROOT", root, 1))
			}

			before, saved := safetyTree(t, base), deleteSavedFile(t, cache)

			got := deleteRun(t.Context(), strings.NewReader(safetyYes), false, args...)

			require.Equal(t, exitFailure, got.code)
			assert.Contains(t, got.stderr, "needs a terminal")
			assert.NotContains(t, got.stderr, "[y/N]")
			safetyAssertOnlyDeleted(t, base, before)

			// A path is scanned first, and that scan is saved.
			if !slices.Contains(tt.args, "ROOT") {
				assert.Equal(t, saved, deleteSavedFile(t, cache))
			}

			// At a terminal the same command does delete.
			atTerminal := deleteAnswer(t, safetyYes, args...)

			require.Equal(t, exitOK, atTerminal.code, atTerminal.stderr)
			safetyAssertOnlyDeleted(t, base, before, tt.gone...)
		})
	}
}

// P1: a matched folder that holds a Git repository, made after the scan, is
// kept, and the reason names it.
func TestDeleteSafety_repositoryAfterScan(t *testing.T) {
	repositories := []struct {
		name   string
		folder string
		// create makes the repository, given the matched folder.
		create func(t *testing.T, folder string)
		reason string
	}{
		{
			name: "a repository deep inside", folder: "b/target",
			create: func(t *testing.T, folder string) {
				t.Helper()

				dir := safetyPath(folder, "deep/dep")
				safetyRepository(t, dir, "")
				safetyWrite(t, dir, "work=not committed")
			},
			reason: "contains another Git repository at `deep/dep`",
		},
		{
			name: "a bare repository", folder: "b/target",
			create: func(t *testing.T, folder string) {
				t.Helper()

				dir := safetyPath(folder, "deep/dep.git")
				require.NoError(t, os.MkdirAll(dir, 0o750))
				safetyGit(t, dir, "init", "--quiet", "--bare")
			},
			reason: "contains another Git repository at `deep/dep.git`",
		},
		{
			name: "a .git file", folder: "b/target",
			create: func(t *testing.T, folder string) {
				t.Helper()
				safetyWrite(t, folder, "dep/.git=gitdir: ../../elsewhere\n")
			},
			reason: "contains another Git repository at `dep`",
		},
		{
			name: "the folder itself", folder: "b/target",
			create: func(t *testing.T, folder string) {
				t.Helper()
				safetyGit(t, folder, "init", "--quiet")
			},
			reason: "is itself a Git repository",
		},
		{
			name: "a repository in dependencies", folder: "w/node_modules",
			create: func(t *testing.T, folder string) {
				t.Helper()
				safetyRepository(t, safetyPath(folder, "dep"), "")
			},
			reason: "contains another Git repository at `dep`",
		},
	}

	for _, tt := range repositories {
		for _, inGit := range []bool{true, false} {
			for _, timing := range safetyTimings() {
				name := tt.name + " outside Git " + timing.name
				if inGit {
					name = tt.name + " in a Git project " + timing.name
				}

				t.Run(name, func(t *testing.T) {
					_, base, root := safetyBase(t)

					if inGit {
						safetyRepository(t, root, "target/\nnode_modules/\n")
					}

					safetyWrite(t, root,
						"a/pom.xml", "a/target/built=jar", "b/pom.xml", "b/target/built=jar",
						"w/package.json", "w/node_modules/index.js=x",
					)

					folder := safetyPath(root, tt.folder)

					safetyScan(t, root)

					var before map[string]string

					got := timing.run(t, root, func() {
						tt.create(t, folder)

						before = safetyTree(t, base)
					})

					require.Equal(t, exitPartial, got.code, got.stderr)
					require.NotNil(t, before)
					safetyKept(t, got, folder, tt.reason)

					// The other folders are deleted, the control one first.
					require.NoDirExists(t, safetyPath(base, safetyControl))

					var gone []string

					for _, other := range []string{safetyControl, "root/b/target", "root/w/node_modules"} {
						if other == "root/"+tt.folder || timing.controlFirst && other == safetyControl {
							continue
						}

						gone = append(gone, other)
					}

					safetyAssertOnlyDeleted(t, base, before, gone...)
				})
			}
		}
	}
}

// safetyEditedTree is a scanned folder with something of every sort, and a
// project beyond it.
func safetyEditedTree(t *testing.T, base, root string) {
	t.Helper()

	safetyWrite(t, base,
		"root/a/pom.xml", "root/a/target/built=jar",
		"root/b/pom.xml", "root/b/target/built=jar",
		"root/web/package.json", "root/web/node_modules/dep/index.js=x",
		"root/src/hand.txt=mine", "root/plain/target/notes=mine",
		"root/make/Makefile", "root/make/build/x=mine",
		"root/nest/pom.xml", "root/nest/target/dep/.git=gitdir: elsewhere\n",
		"outside/app/pom.xml", "outside/app/target/built=jar",
	)

	tracked := safetyPath(root, "git")
	safetyRepository(t, tracked, "target/\n")
	safetyWrite(t, tracked, "pom.xml", "target/keep=mine")
	safetyCommit(t, tracked, "target/keep")
}

// safetyEntry is the saved folder at path.
func safetyEntry(t *testing.T, scan *store.Scan, path string) *scanner.Folder {
	t.Helper()

	at := slices.IndexFunc(scan.Folders, func(f scanner.Folder) bool { return f.Path == path })
	require.GreaterOrEqual(t, at, 0, "the saved scan has no %s", path)

	return &scan.Folders[at]
}

// safetyAdd puts a folder into the saved scan, as eligible build output of the
// module at module, and leaves the others.
func safetyAdd(scan *store.Scan, path, module, evidence string) {
	scan.Folders = append(scan.Folders, scanner.Folder{
		Path: path, Module: module, Project: module, Evidence: evidence,
		Types: []string{"maven"}, Kind: scanner.KindBuild, Status: scanner.StatusEligible,
	})
}

// safetyAllow marks a saved folder as one that may be deleted by anything.
func safetyAllow(folder *scanner.Folder) {
	folder.Status, folder.Reason, folder.RequiresGit = scanner.StatusEligible, scanner.Reason{}, false
}

// safetyEdit is a change to the saved scan of safetyEditedTree.
type safetyEdit struct {
	name string
	edit func(t *testing.T, scan *store.Scan, base, root string)
	// answers are safetyYes without any.
	answers string
	gone    []string
	// kept is the folder, below base, that the edit is aimed at, and reported
	// the path the report gives for it when that is written another way.
	kept, reason string
	reported     func(base, root string) string
}

func safetyEdits() []safetyEdit {
	const notInside = "is not a folder inside the scanned one"

	// Without an edit, these go.
	normal := []string{safetyControl, "root/b/target", "root/web/node_modules"}
	without := func(name string) []string {
		return slices.DeleteFunc(slices.Clone(normal), func(other string) bool { return other == name })
	}
	// dotted joins names without tidying ".." away.
	dotted := func(names ...string) string { return strings.Join(names, string(filepath.Separator)) }

	return []safetyEdit{
		{
			name: "a path outside the scanned folder",
			edit: func(_ *testing.T, scan *store.Scan, base, _ string) {
				app := safetyPath(base, "outside/app")
				safetyAdd(scan, safetyPath(app, "target"), app, safetyPath(app, "pom.xml"))
			},
			gone: normal, kept: "outside/app/target", reason: notInside,
		},
		{
			name: "'..' out of the scanned folder",
			edit: func(_ *testing.T, scan *store.Scan, base, root string) {
				app := safetyPath(base, "outside/app")
				safetyAdd(scan, dotted(root, "a", "..", "..", "outside", "app", "target"),
					app, safetyPath(app, "pom.xml"))
			},
			gone: normal, kept: "outside/app/target", reason: notInside,
			reported: func(_, root string) string {
				return dotted(root, "a", "..", "..", "outside", "app", "target")
			},
		},
		{
			name: "'..' inside the scanned folder",
			edit: func(t *testing.T, scan *store.Scan, _, root string) {
				t.Helper()
				safetyEntry(t, scan, safetyPath(root, "b/target")).Path = dotted(root, "a", "..", "b", "target")
			},
			gone: without("root/b/target"), kept: "root/b/target", reason: notInside,
			reported: func(_, root string) string { return dotted(root, "a", "..", "b", "target") },
		},
		{
			name: "the scanned folder itself",
			// Without the skipped folders, which would keep it for another reason.
			edit: func(_ *testing.T, scan *store.Scan, _, root string) {
				scan.Folders = slices.DeleteFunc(scan.Folders, func(f scanner.Folder) bool {
					return f.Status == scanner.StatusSkipped
				})
				safetyAdd(scan, root, safetyPath(root, "a"), safetyPath(root, "a/pom.xml"))
			},
			gone: normal, kept: "root", reason: notInside,
		},
		{
			name: "the scanned folder itself, holding skipped folders",
			edit: func(_ *testing.T, scan *store.Scan, _, root string) {
				safetyAdd(scan, root, safetyPath(root, "a"), safetyPath(root, "a/pom.xml"))
			},
			gone: normal, kept: "root", reason: "which the scan skipped",
		},
		{
			name: "a folder added that matches nothing",
			edit: func(_ *testing.T, scan *store.Scan, _, root string) {
				safetyAdd(scan, safetyPath(root, "src"), safetyPath(root, "a"), safetyPath(root, "a/pom.xml"))
			},
			gone: normal, kept: "root/src", reason: "no longer matches any type",
		},
		{
			name: "a folder added without a marker",
			edit: func(_ *testing.T, scan *store.Scan, _, root string) {
				safetyAdd(scan, safetyPath(root, "plain/target"), safetyPath(root, "plain"), safetyPath(root, "a/pom.xml"))
			},
			gone: normal, kept: "root/plain/target", reason: "no longer matches any type",
		},
		{
			name: "dependencies turned into build output",
			edit: func(t *testing.T, scan *store.Scan, _, root string) {
				t.Helper()
				safetyEntry(t, scan, safetyPath(root, "web/node_modules")).Kind = scanner.KindBuild
			},
			// The only question is about build output.
			answers: "y\nn\n", gone: without("root/web/node_modules"),
			kept: "root/web/node_modules", reason: "now holds dependencies",
		},
		{
			name: "build output turned into dependencies",
			edit: func(t *testing.T, scan *store.Scan, _, root string) {
				t.Helper()
				safetyEntry(t, scan, safetyPath(root, "b/target")).Kind = scanner.KindDependency
			},
			gone: without("root/b/target"), kept: "root/b/target", reason: "no longer holds dependencies",
		},
		{
			name: "a type that requires Git, marked eligible",
			edit: func(t *testing.T, scan *store.Scan, _, root string) {
				t.Helper()
				safetyAllow(safetyEntry(t, scan, safetyPath(root, "make/build")))
			},
			gone: normal, kept: "root/make/build", reason: "outside Git",
		},
		{
			name: "a tracked file, marked eligible",
			edit: func(t *testing.T, scan *store.Scan, _, root string) {
				t.Helper()
				safetyAllow(safetyEntry(t, scan, safetyPath(root, "git/target")))
			},
			gone: normal, kept: "root/git/target", reason: "tracked",
		},
		{
			name: "a nested repository, marked eligible",
			edit: func(t *testing.T, scan *store.Scan, _, root string) {
				t.Helper()
				safetyAllow(safetyEntry(t, scan, safetyPath(root, "nest/target")))
			},
			gone: normal, kept: "root/nest/target", reason: "another Git repository",
		},
	}
}

// The saved scan says what to look at, and never grants permission.
func TestDeleteSafety_editedScan(t *testing.T) {
	for _, tt := range safetyEdits() {
		t.Run(tt.name, func(t *testing.T) {
			cache, base, root := safetyBase(t)
			safetyEditedTree(t, base, root)
			safetyScan(t, root)

			deleteEdit(t, cache, func(scan *store.Scan) { tt.edit(t, scan, base, root) })

			before := safetyTree(t, base)

			got := deleteAnswer(t, cmp.Or(tt.answers, safetyYes), "delete")

			require.Equal(t, exitPartial, got.code, got.stderr)

			reported := safetyPath(base, tt.kept)
			if tt.reported != nil {
				reported = tt.reported(base, root)
			}

			safetyKept(t, got, reported, tt.reason)
			safetyAssertOnlyDeleted(t, base, before, tt.gone...)
		})
	}
}

// Dependencies have a confirmation of their own: without a yes to it they are
// kept, whatever else is deleted.
func TestDeleteSafety_dependenciesSeparate(t *testing.T) {
	builds := []string{safetyControl}
	dependencies := []string{"root/web/node_modules", "root/site/vendor"}

	tests := []struct {
		name    string
		answers string
		gone    []string
	}{
		{name: "yes to build output only", answers: "y\nn\n", gone: builds},
		{name: "an empty second answer", answers: "y\n\n", gone: builds},
		{name: "another word for the second", answers: "y\nyep\n", gone: builds},
		{name: "yes to dependencies only", answers: "n\ny\n", gone: dependencies},
		{name: "yes to both", answers: safetyYes, gone: slices.Concat(builds, dependencies)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, base, root := safetyBase(t)
			safetyWrite(t, root,
				"a/pom.xml", "a/target/built=jar", "web/package.json", "web/node_modules/dep/index.js=x",
				"site/composer.json", "site/vendor/lib/code.php=x",
			)
			safetyScan(t, root)

			before := safetyTree(t, base)

			got := deleteAnswer(t, tt.answers, "delete")

			require.Equal(t, exitOK, got.code, got.stderr)
			safetyAssertOnlyDeleted(t, base, before, tt.gone...)
		})
	}
}

// The layouts that docs/PRD.md lists for the tests of deletion, besides the
// cases above.
func TestDeleteSafety_layouts(t *testing.T) {
	tests := []struct {
		name string
		// repositories are made first, each with its .gitignore.
		repositories map[string]string
		files        []string
		commit       map[string]string
		code         int
		gone         []string
	}{
		{
			name: "modules two levels down, and another stack inside",
			files: []string{
				"shop/pom.xml=<project><modules><module>payment</module></modules></project>",
				"shop/target/built=jar", "shop/payment/pom.xml",
				"shop/payment/payment-api/pom.xml", "shop/payment/payment-api/target/built=jar",
				"shop/web/vite.config.ts", "shop/web/package.json", "shop/web/dist/app.js=x",
				"shop/web/node_modules/dep/index.js=x", "shop/web/src/main.ts=mine",
				// No marker makes these output.
				"shop/docs/build/index.html=mine", "shop/scripts/target/run.sh=mine",
			},
			gone: []string{
				"root/shop/target", "root/shop/payment/payment-api/target",
				"root/shop/web/dist", "root/shop/web/node_modules",
			},
		},
		{
			name:         "a Gradle module without a build file",
			repositories: map[string]string{".": "build/\n!tool/build/\n"},
			files: []string{
				"settings.gradle", "build.gradle", "build/built=x",
				"lib/src/A.java=mine", "lib/build/built=x",
				"tool/src/B.java=mine", "tool/build/script=mine",
			},
			code: exitPartial,
			gone: []string{"root/build", "root/lib/build"},
		},
		{
			name: "a Gradle module without a build file, outside Git",
			files: []string{
				"settings.gradle", "build.gradle", "build/built=x", "lib/src/A.java=mine", "lib/build/built=x",
			},
			code: exitPartial,
			gone: []string{"root/build"},
		},
		{
			name: "modules that are repositories of their own",
			// The outer project ignores every target folder; only its own rules
			// count for each module.
			repositories: map[string]string{
				".": "target/\n", "own": "target/\n", "unignored": "", "tracked": "target/\n",
			},
			files: []string{
				"own/pom.xml", "own/target/built=jar",
				"unignored/pom.xml", "unignored/target/built=jar",
				"tracked/pom.xml", "tracked/target/keep=mine",
			},
			commit: map[string]string{"tracked": "target/keep"},
			code:   exitPartial,
			gone:   []string{"root/own/target"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, base, root := safetyBase(t)
			require.NoError(t, os.MkdirAll(root, 0o750))

			// The outer repository first: "." sorts before the others.
			for _, dir := range slices.Sorted(maps.Keys(tt.repositories)) {
				safetyRepository(t, safetyPath(root, dir), tt.repositories[dir])
			}

			safetyWrite(t, root, tt.files...)

			for dir, name := range tt.commit {
				safetyCommit(t, safetyPath(root, dir), name)
			}

			before := safetyTree(t, base)

			got := deleteAnswer(t, safetyYes, "delete", root)

			require.Equal(t, tt.code, got.code, got.stderr)
			safetyAssertOnlyDeleted(t, base, before, tt.gone...)
		})
	}
}

// safetyRemoving are the names of the functions and methods of the standard
// library, and of golang.org/x/sys, that delete.
var safetyRemoving = []string{
	"Remove", "RemoveAll", "Unlink", "Unlinkat", "Rmdir", "DeleteFile", "RemoveDirectory",
}

// safetyRemovals lists each place in a Go file where something that deletes is
// named, as "file: function: expression".
func safetyRemovals(t *testing.T, path, name string) []string {
	t.Helper()

	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	require.NoError(t, err)

	for _, imported := range file.Imports {
		value, err := strconv.Unquote(imported.Path.Value)
		require.NoError(t, err)

		// A dot import would let a removal go without its package's name.
		require.False(t, imported.Name != nil && imported.Name.Name == "." && value != "",
			"%s imports %s with a dot", name, value)
	}

	var found []string

	for _, decl := range file.Decls {
		where := "-"
		if function, ok := decl.(*ast.FuncDecl); ok {
			where = function.Name.Name
		}

		called := map[ast.Expr]bool{}

		ast.Inspect(decl, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.CallExpr:
				if selector, ok := node.Fun.(*ast.SelectorExpr); ok && slices.Contains(safetyRemoving, selector.Sel.Name) {
					called[selector] = true
					call := types.ExprString(node.Fun) + "(" + safetyArguments(node) + ")"
					found = append(found, name+": "+where+": "+call)
				}
			case *ast.SelectorExpr:
				// Named without being called, as a function value is.
				if slices.Contains(safetyRemoving, node.Sel.Name) && !called[node] {
					found = append(found, name+": "+where+": "+types.ExprString(node))
				}
			}

			return true
		})
	}

	return found
}

func safetyArguments(call *ast.CallExpr) string {
	arguments := make([]string, 0, len(call.Args))
	for _, argument := range call.Args {
		arguments = append(arguments, types.ExprString(argument))
	}

	return strings.Join(arguments, ", ")
}

// Only internal/cleaner/delete.go removes anything that sapu did not make: the
// store removes the temporary file that it could not put in place. The samples'
// runner is a developer tool that is never part of sapu, and it removes only
// temporary folders that it made.
func TestDeleteSafety_onlyOneFileRemoves(t *testing.T) {
	var found []string

	module := ".."

	require.NoError(t, filepath.WalkDir(module, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		name, err := filepath.Rel(module, path)
		if err != nil {
			return err
		}

		if entry.IsDir() {
			if name != "." && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}

			return nil
		}

		if strings.HasSuffix(entry.Name(), ".go") && !strings.HasSuffix(entry.Name(), "_test.go") {
			found = append(found, safetyRemovals(t, path, filepath.ToSlash(name))...)
		}

		return nil
	}))

	assert.Equal(t, []string{
		"internal/cleaner/delete.go: removeBelow: dir.RemoveAll(name)",
		"internal/store/store.go: replace: os.Remove(file.Name())",
		"testdata/samples/runner/main.go: remove: os.RemoveAll(dir)",
	}, found)
}
