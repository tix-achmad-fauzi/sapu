package cleaner

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

// recheckCase is a folder that a scan found, what happened since, and what
// Recheck then says of it. A case without a code is eligible.
type recheckCase struct {
	name string
	// git makes the scanned folder a repository before the scan.
	git  bool
	tree []string
	// folder is the one that the scan found, below the scanned one.
	folder string
	// change alters the files after the scan.
	change func(t *testing.T, root string)
	// edit alters the folder as it was saved.
	edit func(root string, saved *scanner.Folder)
	// mappings alters the built-in ones for the second look.
	mappings func(builtIn []mapping.Mapping) []mapping.Mapping
	code     scanner.ReasonCode
	message  string
	gone     bool
}

// recheckMaven is an ignored target folder of a module in a repository.
var recheckMaven = []string{".gitignore=target/", "app/pom.xml", "app/target/a.jar=built"}

func recheckUnchanged() []recheckCase {
	return []recheckCase{
		{name: "ignored in a Git project", git: true, tree: recheckMaven, folder: "app/target"},
		{name: "outside Git", tree: recheckMaven, folder: "app/target"},
		{
			name:   "type that requires Git",
			git:    true,
			tree:   []string{".gitignore=build/", "Makefile", "build/a.o=built"},
			folder: "build",
		},
		{
			name:   "dependencies",
			tree:   []string{"package.json={}", "node_modules/a/index.js=code"},
			folder: "node_modules",
		},
		{
			name:   "several segments",
			tree:   []string{"artisan", "public/build/app.js=code"},
			folder: "public/build",
		},
		{
			name:   "Gradle module without a build file",
			git:    true,
			tree:   []string{".gitignore=build/", "settings.gradle", "lib/src/", "lib/build/a.jar=built"},
			folder: "lib/build",
		},
		{
			name:   "saved fields that are not read",
			tree:   recheckMaven,
			folder: "app/target",
			edit: func(root string, saved *scanner.Folder) {
				saved.Module, saved.Project = root, "nonsense"
				saved.Types, saved.RequiresGit = []string{"make"}, true
				saved.Status, saved.Size = scanner.StatusSkipped, 1
			},
		},
	}
}

func recheckPaths() []recheckCase {
	to := func(path string) func(string, *scanner.Folder) {
		return func(root string, saved *scanner.Folder) { saved.Path = root + filepath.FromSlash(path) }
	}
	maven := func(name string, edit func(string, *scanner.Folder)) recheckCase {
		return recheckCase{
			name: name, tree: recheckMaven, folder: "app/target", edit: edit,
			code: scanner.ReasonChanged, message: "is not a folder inside the scanned one",
		}
	}

	return []recheckCase{
		maven("beside the root", to("-other/target")),
		maven("the root itself", to("")),
		maven("not an absolute path", func(_ string, saved *scanner.Folder) { saved.Path = "app/target" }),
		maven("a path that can be tidied", to("/app/../app/target")),
		maven("a path that leads out", to("/../gone")),
	}
}

func recheckLinks() []recheckCase {
	maven := func(name, message string, change func(*testing.T, string)) recheckCase {
		return recheckCase{
			name: name, tree: recheckMaven, folder: "app/target", change: change,
			code: scanner.ReasonChanged, message: message,
		}
	}
	linked := func(path string) func(*testing.T, string) {
		return func(t *testing.T, root string) {
			t.Helper()

			moved := filepath.Join(root, "moved")
			require.NoError(t, os.Rename(filepath.Join(root, filepath.FromSlash(path)), moved))
			recheckLink(t, moved, filepath.Join(root, filepath.FromSlash(path)))
		}
	}

	return []recheckCase{
		maven("the folder is a link", "`app/target` is now a link or a file", linked("app/target")),
		maven("a parent is a link to inside the root", "`app` is now a link or a file", linked("app")),
		maven("a parent is a link to outside the root", "`app` is now a link or a file",
			func(t *testing.T, root string) {
				t.Helper()

				outside := filepath.Join(tempDir(t), "app")
				require.NoError(t, os.Rename(filepath.Join(root, "app"), outside))
				recheckLink(t, outside, filepath.Join(root, "app"))
			}),
		maven("the folder is a file", "`app/target` is now a link or a file", recheckFile("app/target")),
		maven("a parent is a link to nothing", "`app` is now a link or a file", func(t *testing.T, root string) {
			t.Helper()

			recheckRemove("app")(t, root)
			recheckLink(t, filepath.Join(root, "absent"), filepath.Join(root, "app"))
		}),
		maven("a parent is a file", "`app` is now a link or a file", recheckFile("app")),
		{name: "the folder is gone", tree: recheckMaven, folder: "app/target", change: recheckRemove("app/target"), gone: true},
		{name: "a parent is gone", tree: recheckMaven, folder: "app/target", change: recheckRemove("app"), gone: true},
	}
}

func recheckMatches() []recheckCase {
	maven := func(name, message string, change func(*testing.T, string)) recheckCase {
		return recheckCase{
			name: name, tree: recheckMaven, folder: "app/target", change: change,
			code: scanner.ReasonChanged, message: message,
		}
	}
	proof := "`pom.xml`, which proved its type, is no longer a file"
	// moveTo saves another folder, with its marker, in place of the one found.
	moveTo := func(path, marker string) func(string, *scanner.Folder) {
		return func(root string, saved *scanner.Folder) {
			saved.Path = filepath.Join(root, filepath.FromSlash(path))
			saved.Evidence = filepath.Join(root, filepath.FromSlash(marker))
		}
	}
	gradle := []string{"settings.gradle", "lib/src/", "lib/build/a.jar=built", ".gitignore=build/"}

	return []recheckCase{
		maven("the marker is gone", proof, recheckRemove("app/pom.xml")),
		maven("the marker is a folder", proof, func(t *testing.T, root string) {
			t.Helper()

			recheckRemove("app/pom.xml")(t, root)
			write(t, root, "app/pom.xml/")
		}),
		maven("the marker is a link", proof, func(t *testing.T, root string) {
			t.Helper()

			recheckRemove("app/pom.xml")(t, root)
			recheckLink(t, filepath.Join(root, ".gitignore"), filepath.Join(root, "app", "pom.xml"))
		}),
		{
			name: "another file does not make up for the marker", tree: recheckMaven, folder: "app/target",
			change: recheckRemove("app/pom.xml"), edit: moveTo("app/target", ".gitignore"),
			code: scanner.ReasonChanged, message: "no longer matches any type",
		},
		{
			name: "no mapping for it any more", tree: recheckMaven, folder: "app/target",
			mappings: func([]mapping.Mapping) []mapping.Mapping { return nil },
			code:     scanner.ReasonChanged, message: "no longer matches any type",
		},
		{
			name: "inside a matched folder", folder: "target",
			tree: []string{"pom.xml", "target/in/pom.xml", "target/in/target/a.jar=built"},
			edit: moveTo("target/in/target", "target/in/pom.xml"),
			code: scanner.ReasonChanged, message: "no longer matches any type",
		},
		{
			name: "inside .git", folder: "target",
			tree: []string{"pom.xml", "target/", ".git/sub/pom.xml", ".git/sub/target/"},
			edit: moveTo(".git/sub/target", ".git/sub/pom.xml"),
			code: scanner.ReasonChanged, message: "no longer matches any type",
		},
		{
			name: "Gradle settings file is gone", git: true, tree: gradle, folder: "lib/build",
			change: recheckRemove("settings.gradle"),
			code:   scanner.ReasonChanged, message: "`settings.gradle`, which proved its type",
		},
		{
			name: "Gradle module has no src folder any more", git: true, tree: gradle, folder: "lib/build",
			change: recheckRemove("lib/src"),
			code:   scanner.ReasonChanged, message: "no longer matches any type",
		},
	}
}

func recheckKinds() []recheckCase {
	return []recheckCase{
		{
			name: "was saved as dependencies", tree: recheckMaven, folder: "app/target",
			edit: func(_ string, saved *scanner.Folder) { saved.Kind = scanner.KindDependency },
			code: scanner.ReasonChanged, message: "no longer holds dependencies",
		},
		{
			name: "now holds dependencies", tree: recheckMaven, folder: "app/target",
			mappings: func(builtIn []mapping.Mapping) []mapping.Mapping {
				return append(builtIn, mapping.Mapping{
					Name: "extra", Markers: []string{"pom.xml"}, Dependencies: []string{"target"},
				})
			},
			code: scanner.ReasonChanged, message: "now holds dependencies",
		},
	}
}

func recheckVerdicts() []recheckCase {
	gradle := []string{"settings.gradle", "lib/src/", "lib/build/a.jar=built", ".gitignore=build/"}
	unasked := func(_ string, saved *scanner.Folder) { saved.RequiresGit = false }

	return []recheckCase{
		{
			name: "no longer ignored", git: true, tree: recheckMaven, folder: "app/target",
			change: func(t *testing.T, root string) { t.Helper(); write(t, root, ".gitignore=other/") },
			code:   scanner.ReasonNotIgnored, message: "`target/`",
		},
		{
			name: "now tracked", git: true, tree: recheckMaven, folder: "app/target",
			change: func(t *testing.T, root string) { t.Helper(); runGit(t, root, "add", "--force", "app/target/a.jar") },
			code:   scanner.ReasonTracked, message: "tracked",
		},
		{
			name: "now holds a repository", git: true, tree: recheckMaven, folder: "app/target",
			change: func(t *testing.T, root string) {
				t.Helper()
				repository(t, filepath.Join(root, "app", "target", "dep"))
			},
			code: scanner.ReasonNestedRepo, message: "`dep`",
		},
		{
			name: "a type that requires Git now matches too", tree: recheckMaven, folder: "app/target",
			change: func(t *testing.T, root string) { t.Helper(); write(t, root, "app/CMakeLists.txt") },
			mappings: func(builtIn []mapping.Mapping) []mapping.Mapping {
				return append(builtIn, mapping.Mapping{
					Name: "extra", Markers: []string{"CMakeLists.txt"}, Outputs: []string{"target"}, RequireGit: true,
				})
			},
			code: scanner.ReasonRequiresGit, message: "outside Git",
		},
		{
			name: "outside Git, however it was saved", tree: []string{"Makefile", "build/a.o=built"}, folder: "build",
			edit: unasked, code: scanner.ReasonRequiresGit, message: "`make`",
		},
		{
			name: "repository is gone from a type that requires it", git: true,
			tree: []string{".gitignore=build/", "Makefile", "build/a.o=built"}, folder: "build",
			change: recheckRemove(".git"), edit: unasked,
			code: scanner.ReasonRequiresGit, message: "`make`",
		},
		{
			name: "repository is gone from a module without a build file", git: true, tree: gradle, folder: "lib/build",
			change: recheckRemove(".git"), edit: unasked,
			code: scanner.ReasonRequiresGit, message: "`gradle`",
		},
	}
}

func TestRecheck(t *testing.T) {
	t.Parallel()

	runRecheckCases(t, slices.Concat(
		recheckUnchanged(), recheckPaths(), recheckLinks(), recheckMatches(), recheckKinds(), recheckVerdicts(),
	))
}

func runRecheckCases(t *testing.T, cases []recheckCase) {
	t.Helper()

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			if tt.git {
				repository(t, root, tt.tree...)
			} else {
				write(t, root, tt.tree...)
			}

			saved := recheckSaved(t, root, tt.folder)
			mappings := recheckMappings(t)

			if tt.change != nil {
				tt.change(t, root)
			}

			if tt.edit != nil {
				tt.edit(root, &saved)
			}

			if tt.mappings != nil {
				mappings = tt.mappings(mappings)
			}

			got, err := New().Recheck(t.Context(), root, mappings, saved)

			switch {
			case tt.gone:
				require.ErrorIs(t, err, ErrGone)
				assert.Zero(t, got)
			case tt.code != "":
				require.NoError(t, err)
				assertSkipped(t, got, tt.code, tt.message)
			default:
				require.NoError(t, err)
				assert.Equal(t, scanner.StatusEligible, got.Status, got.Reason.Message)
				assert.Zero(t, got.Reason)
				assert.Positive(t, got.Size)
				assert.NotZero(t, got.LastChanged)
			}
		})
	}
}

// The size is that of the folder now, not the saved one.
func TestRecheck_measures(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	write(t, root, "pom.xml", "target/a.jar=built")

	saved := recheckSaved(t, root, "target")
	write(t, root, "target/b.jar=more")

	got, err := New().Recheck(t.Context(), root, recheckMappings(t), saved)

	require.NoError(t, err)
	assert.Equal(t, saved.Size+int64(len("more\n")), got.Size)
}

func TestRecheck_unreadable(t *testing.T) {
	t.Parallel()
	skipWithoutPermissions(t)

	tests := []struct {
		name string
		path string
		mode os.FileMode
		want string
	}{
		{name: "a parent can't be entered", path: "app", mode: 0, want: "can't be checked again"},
		{name: "a parent can't be listed", path: "app", mode: 0o300, want: "can't be checked again"},
		{name: "the folder can't be read", path: "app/target", mode: 0, want: "can't be read completely"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			write(t, root, recheckMaven...)
			saved := recheckSaved(t, root, "app/target")

			path := filepath.Join(root, filepath.FromSlash(tt.path))
			require.NoError(t, os.Chmod(path, tt.mode))
			t.Cleanup(func() { assert.NoError(t, os.Chmod(path, 0o700)) }) //nolint:gosec // G302: restores a test folder.

			got, err := New().Recheck(t.Context(), root, recheckMappings(t), saved)

			require.NoError(t, err)
			assertSkipped(t, got, scanner.ReasonUnreadable, tt.want)
		})
	}
}

// recheckHook is a context that runs a function the given time Err is asked.
type recheckHook struct {
	context.Context //nolint:containedctx // This type is a context.

	calls, at int
	run       func()
}

func (c *recheckHook) Err() error {
	c.calls++
	if c.calls == c.at {
		c.run()
	}

	return c.Context.Err()
}

func TestRecheck_goneWhileChecking(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		at   int
	}{
		{name: "while it is matched", at: 2},
		{name: "before it is measured", at: 5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			write(t, root, recheckMaven...)
			saved := recheckSaved(t, root, "app/target")

			ctx := &recheckHook{Context: t.Context(), at: tt.at, run: func() {
				assert.NoError(t, os.RemoveAll(filepath.Join(root, "app")))
			}}

			got, err := New().Recheck(ctx, root, recheckMappings(t), saved)

			require.ErrorIs(t, err, ErrGone)
			assert.Zero(t, got)
			assert.GreaterOrEqual(t, ctx.calls, tt.at, "the folder was never removed")
		})
	}
}

func TestRecheck_cancelled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		left int
	}{
		{name: "before anything", left: 0},
		{name: "while it is matched", left: 1},
		{name: "during the verdict", left: 4},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			write(t, root, recheckMaven...)
			saved := recheckSaved(t, root, "app/target")

			ctx := &cancelledAfter{Context: t.Context(), left: tt.left}

			got, err := New().Recheck(ctx, root, recheckMappings(t), saved)

			require.ErrorIs(t, err, context.Canceled)
			require.NotErrorIs(t, err, ErrGone)
			assert.Zero(t, got)
		})
	}
}

// A root that is no longer the scanned folder is a failure, never a folder that
// is gone.
func TestRecheck_root(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// scanned changes the root, or what it names, after the scan.
		scanned func(t *testing.T, root string) string
		wantErr string
		wantIs  error
	}{
		{
			name: "missing",
			scanned: func(t *testing.T, root string) string {
				t.Helper()

				require.NoError(t, os.Rename(root, root+"-moved"))

				return root
			},
			wantErr: "finding the scanned folder",
			wantIs:  fs.ErrNotExist,
		},
		{
			name:    "not an absolute path",
			scanned: func(*testing.T, string) string { return "scanned" },
			wantErr: "is not an absolute path",
		},
		{
			name: "now a link",
			scanned: func(t *testing.T, root string) string {
				t.Helper()

				require.NoError(t, os.Rename(root, root+"-moved"))
				recheckLink(t, root+"-moved", root)

				return root
			},
			wantErr: "is no longer the folder that was scanned",
		},
		{
			name: "now a file",
			scanned: func(t *testing.T, root string) string {
				t.Helper()

				require.NoError(t, os.Rename(root, root+"-moved"))
				require.NoError(t, os.WriteFile(root, nil, 0o600))

				return root
			},
			wantErr: "is not a folder",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := filepath.Join(tempDir(t), "scanned")
			write(t, root, recheckMaven...)
			saved := recheckSaved(t, root, "app/target")

			got, err := New().Recheck(t.Context(), tt.scanned(t, root), recheckMappings(t), saved)

			require.ErrorContains(t, err, tt.wantErr)
			require.ErrorContains(t, err, "checking "+saved.Path+" again")
			require.NotErrorIs(t, err, ErrGone)
			assert.Zero(t, got)

			if tt.wantIs != nil {
				assert.ErrorIs(t, err, tt.wantIs)
			}
		})
	}
}

func recheckMappings(t *testing.T) []mapping.Mapping {
	t.Helper()

	mappings, err := mapping.BuiltIn()
	require.NoError(t, err)

	return mappings
}

// recheckSaved scans root and returns the folder found at path, as a saved scan
// would hold it.
func recheckSaved(t *testing.T, root, path string) scanner.Folder {
	t.Helper()

	result, err := scanner.Scan(t.Context(), root,
		scanner.Options{Mappings: recheckMappings(t), Checker: New()})
	require.NoError(t, err)

	want := filepath.Join(root, filepath.FromSlash(path))
	at := slices.IndexFunc(result.Folders, func(f scanner.Folder) bool { return f.Path == want })
	require.GreaterOrEqual(t, at, 0, "the scan did not find %s", path)

	return result.Folders[at]
}

// recheckLink creates a symbolic link at name that points to target.
func recheckLink(t *testing.T, target, name string) {
	t.Helper()

	err := os.Symlink(target, name)
	if err != nil && runtime.GOOS == "windows" {
		t.Skipf("symbolic links are not available: %v", err)
	}

	require.NoError(t, err)
}

// recheckRemove removes what is at path, below the scanned folder.
func recheckRemove(path string) func(*testing.T, string) {
	return func(t *testing.T, root string) {
		t.Helper()

		require.NoError(t, os.RemoveAll(filepath.Join(root, filepath.FromSlash(path))))
	}
}

// recheckFile puts a file in the place of what is at path.
func recheckFile(path string) func(*testing.T, string) {
	return func(t *testing.T, root string) {
		t.Helper()

		recheckRemove(path)(t, root)
		require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), nil, 0o600))
	}
}
