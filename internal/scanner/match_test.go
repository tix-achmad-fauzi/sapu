package scanner

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

// match runs a matcher on the single folder dir.
func match(dir string, mappings []mapping.Mapping) ([]Folder, []Problem) {
	m := newMatcher(mappings)
	m.matchDir(dir)

	return m.result()
}

// makeTree creates the entries below root. Names use "/", and a name ending in
// "/" is a folder; any other name is an empty file.
func makeTree(t *testing.T, root string, entries ...string) {
	t.Helper()

	for _, entry := range entries {
		target := filepath.Join(root, filepath.FromSlash(entry))

		if strings.HasSuffix(entry, "/") {
			require.NoError(t, os.MkdirAll(target, 0o750))

			continue
		}

		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o750))
		require.NoError(t, os.WriteFile(target, nil, 0o600))
	}
}

// link creates a symbolic link at name, below root, that points to target.
func link(t *testing.T, root, target, name string) {
	t.Helper()

	err := os.Symlink(filepath.Join(root, target), filepath.Join(root, name))
	if err != nil && runtime.GOOS == "windows" {
		t.Skipf("symbolic links are not available: %v", err)
	}

	require.NoError(t, err)
}

// forbid removes all permissions from a folder until the test ends.
func forbid(t *testing.T, dir string) {
	t.Helper()

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("folder permissions are not enforced")
	}

	require.NoError(t, os.Chmod(dir, 0))
	t.Cleanup(func() {
		assert.NoError(t, os.Chmod(dir, 0o700)) //nolint:gosec // a folder needs the execute bit to be removed
	})
}

// folder is the expected match of the module at root, a project of its own,
// with rel written with "/".
func folder(root, rel string, kind Kind, types ...string) Folder {
	return Folder{
		Path:    filepath.Join(root, filepath.FromSlash(rel)),
		Module:  root,
		Project: root,
		Types:   types,
		Kind:    kind,
	}
}

// proven is f with the file marker of its module as the evidence.
func proven(marker string, f Folder) Folder {
	f.Evidence = filepath.Join(f.Module, marker)

	return f
}

func build(name, marker string, outputs ...string) mapping.Mapping {
	return mapping.Mapping{Name: name, Markers: []string{marker}, Outputs: outputs}
}

func TestMatch_markers(t *testing.T) {
	t.Parallel()

	maven := build("maven", "pom.xml", "target")
	next := build("nextjs", "next.config.*", "out")
	dotnet := mapping.Mapping{Name: "dotnet", Markers: []string{"*.csproj", "*.fsproj"}, Outputs: []string{"bin"}}

	tests := []struct {
		name    string
		mapping mapping.Mapping
		tree    []string
		want    []string
		marker  string
	}{
		{name: "marker and folder", mapping: maven, tree: []string{"pom.xml", "target/"}, want: []string{"target"}, marker: "pom.xml"},
		{name: "folder without marker", mapping: maven, tree: []string{"target/"}},
		{name: "marker without folder", mapping: maven, tree: []string{"pom.xml", "src/"}},
		{name: "marker is a folder", mapping: maven, tree: []string{"pom.xml/", "target/"}},
		{name: "marker in a subfolder", mapping: maven, tree: []string{"sub/pom.xml", "target/"}},
		{name: "marker case differs", mapping: maven, tree: []string{"Pom.xml", "target/"}},
		{name: "folder case differs", mapping: maven, tree: []string{"pom.xml", "Target/"}},
		{name: "folder name is a file", mapping: maven, tree: []string{"pom.xml", "target"}},
		{name: "marker pattern", mapping: next, tree: []string{"next.config.mjs", "out/"}, want: []string{"out"}, marker: "next.config.mjs"},
		{name: "marker pattern does not match", mapping: next, tree: []string{"next.config", "out/"}},
		{name: "second marker", mapping: dotnet, tree: []string{"app.fsproj", "bin/"}, want: []string{"bin"}, marker: "app.fsproj"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			makeTree(t, root, tt.tree...)

			folders, problems := match(root, []mapping.Mapping{tt.mapping})

			var want []Folder
			for _, rel := range tt.want {
				want = append(want, proven(tt.marker, folder(root, rel, KindBuild, tt.mapping.Name)))
			}

			assert.Equal(t, want, folders)
			assert.Empty(t, problems)
		})
	}
}

func TestMatch_folders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		output string
		tree   []string
		want   []string
	}{
		{name: "several segments", output: "public/build", tree: []string{"public/build/"}, want: []string{"public/build"}},
		{name: "first segment missing", output: "public/build", tree: []string{"build/"}},
		{name: "last segment missing", output: "public/build", tree: []string{"public/css/"}},
		{name: "first segment is a file", output: "public/build", tree: []string{"public"}},
		{
			name:   "pattern",
			output: "cmake-build-*",
			tree:   []string{"cmake-build-release/", "cmake-build-debug/", "cmake-build-notes", "cmake/"},
			want:   []string{"cmake-build-debug", "cmake-build-release"},
		},
		{
			name:   "pattern in the first segment",
			output: "pkg-*/out",
			tree:   []string{"pkg-a/out/", "pkg-b/", "lib/out/"},
			want:   []string{"pkg-a/out"},
		},
		{name: "git folder is never matched", output: ".*", tree: []string{".git/", ".cache/"}, want: []string{".cache"}},
		{name: "git folder is never entered", output: ".git/hooks", tree: []string{".git/hooks/"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			makeTree(t, root, append(tt.tree, "marker")...)

			folders, problems := match(root, []mapping.Mapping{build("any", "marker", tt.output)})

			var want []Folder
			for _, rel := range tt.want {
				want = append(want, proven("marker", folder(root, rel, KindBuild, "any")))
			}

			assert.Equal(t, want, folders)
			assert.Empty(t, problems)
		})
	}
}

func TestMatch_links(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		output string
		tree   []string
		target string
		link   string
	}{
		{name: "marker is a link", output: "target", tree: []string{"real", "target/"}, target: "real", link: "marker"},
		{name: "folder is a link", output: "target", tree: []string{"marker", "real/"}, target: "real", link: "target"},
		{
			name:   "first segment is a link",
			output: "public/build",
			tree:   []string{"marker", "real/build/"},
			target: "real",
			link:   "public",
		},
		{
			name:   "last segment is a link",
			output: "public/build",
			tree:   []string{"marker", "real/", "public/"},
			target: "real",
			link:   filepath.Join("public", "build"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			makeTree(t, root, tt.tree...)
			link(t, root, tt.target, tt.link)

			folders, problems := match(root, []mapping.Mapping{build("any", "marker", tt.output)})

			assert.Empty(t, folders)
			assert.Empty(t, problems)
		})
	}
}

func TestMatch_severalTypes(t *testing.T) {
	t.Parallel()

	maven := build("maven", "pom.xml", "target")
	rust := build("rust", "Cargo.toml", "target")
	gitOnly := mapping.Mapping{Name: "make", Markers: []string{"Makefile"}, Outputs: []string{"target"}, RequireGit: true}
	deps := mapping.Mapping{Name: "deps", Markers: []string{"deps.txt"}, Dependencies: []string{"target"}}
	twice := build("twice", "pom.xml", "target", "t*")

	tree := []string{"pom.xml", "Cargo.toml", "Makefile", "deps.txt", "target/"}

	tests := []struct {
		name        string
		mappings    []mapping.Mapping
		kind        Kind
		requiresGit bool
		types       []string
		marker      string
	}{
		{name: "types in mapping order", mappings: []mapping.Mapping{rust, maven}, kind: KindBuild, types: []string{"rust", "maven"}, marker: "Cargo.toml"},
		{name: "git required by the first", mappings: []mapping.Mapping{gitOnly, maven}, kind: KindBuild, requiresGit: true, types: []string{"make", "maven"}, marker: "Makefile"},
		{name: "git required by the last", mappings: []mapping.Mapping{maven, gitOnly}, kind: KindBuild, requiresGit: true, types: []string{"maven", "make"}, marker: "pom.xml"},
		{name: "dependency first", mappings: []mapping.Mapping{deps, maven}, kind: KindDependency, types: []string{"deps", "maven"}, marker: "deps.txt"},
		{name: "dependency last", mappings: []mapping.Mapping{maven, deps}, kind: KindDependency, types: []string{"maven", "deps"}, marker: "pom.xml"},
		{name: "one type matching twice", mappings: []mapping.Mapping{twice}, kind: KindBuild, types: []string{"twice"}, marker: "pom.xml"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			makeTree(t, root, tree...)

			folders, problems := match(root, tt.mappings)

			want := proven(tt.marker, folder(root, "target", tt.kind, tt.types...))
			want.RequiresGit = tt.requiresGit

			assert.Equal(t, []Folder{want}, folders)
			assert.Empty(t, problems)
		})
	}
}

func TestMatch_evidence(t *testing.T) {
	t.Parallel()

	gradle := mapping.Mapping{Name: "gradle", Markers: []string{"build.gradle.kts", "build.gradle"}, Outputs: []string{"build"}, Source: mapping.SourceBuiltIn}
	dotnet := build("dotnet", "*.csproj", "build")
	last := build("last", "z.txt", "build")
	first := build("first", "a.txt", "build")

	tests := []struct {
		name     string
		mappings []mapping.Mapping
		tree     []string
		want     string
	}{
		{
			name:     "first by name, not in the order of the markers",
			mappings: []mapping.Mapping{gradle},
			tree:     []string{"build.gradle.kts", "build.gradle", "build/"},
			want:     "build.gradle",
		},
		{
			name:     "a folder that fits the pattern is passed over",
			mappings: []mapping.Mapping{dotnet},
			tree:     []string{"a.csproj/", "c.csproj", "b.csproj", "build/"},
			want:     "b.csproj",
		},
		{
			name:     "the first type wins over the first name",
			mappings: []mapping.Mapping{last, first},
			tree:     []string{"z.txt", "a.txt", "build/"},
			want:     "z.txt",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			makeTree(t, root, tt.tree...)

			folders, problems := match(root, tt.mappings)

			require.Len(t, folders, 1)
			assert.Equal(t, filepath.Join(root, tt.want), folders[0].Evidence)
			assert.Empty(t, problems)
		})
	}
}

func TestMatch_problems(t *testing.T) {
	t.Parallel()

	t.Run("missing module folder", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), "gone")

		folders, problems := match(dir, []mapping.Mapping{build("any", "marker", "target")})

		assert.Empty(t, folders)
		require.Len(t, problems, 1)
		assert.Equal(t, dir, problems[0].Path)
		require.ErrorIs(t, problems[0].Err, fs.ErrNotExist)
		assert.ErrorContains(t, problems[0].Err, "reading folder")
	})

	t.Run("forbidden subfolder is reported once", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		makeTree(t, root, "marker", "public/build/", "target"+"/")
		forbid(t, filepath.Join(root, "public"))

		mappings := []mapping.Mapping{
			build("first", "marker", "public/build", "target"),
			build("second", "marker", "public/dist"),
		}

		folders, problems := match(root, mappings)

		assert.Equal(t, []Folder{proven("marker", folder(root, "target", KindBuild, "first"))}, folders)
		require.Len(t, problems, 1)
		assert.Equal(t, filepath.Join(root, "public"), problems[0].Path)
		assert.ErrorIs(t, problems[0].Err, fs.ErrPermission)
	})
}

// A listing that was cut short may lack the build file, so the Gradle rule for a
// module without one must not trust it.
func TestMatch_GradleListingNotReadWhole(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "read whole", want: 1},
		{name: "cut short", err: fs.ErrPermission},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			makeTree(t, root, "settings.gradle", "src/", "build/")

			entries, err := os.ReadDir(root)
			require.NoError(t, err)

			m := newMatcher(builtIn(t))
			m.keep(root, entries, tt.err)
			m.matchDir(root)

			folders, _ := m.result()

			assert.Len(t, folders, tt.want)
		})
	}
}

// builtInCase is one row of the mapping table in docs/PRD.md, with patterns
// replaced by names that fit them.
type builtInCase struct {
	name         string
	markers      []string
	outputs      []string
	dependencies []string
	requiresGit  bool
}

func builtInCases() []builtInCase {
	return []builtInCase{
		{name: "maven", markers: []string{"pom.xml"}, outputs: []string{"target"}},
		{name: "gradle", markers: []string{"build.gradle", "build.gradle.kts"}, outputs: []string{"build"}},
		{name: "rust", markers: []string{"Cargo.toml"}, outputs: []string{"target"}},
		{name: "dotnet", markers: []string{"app.csproj", "app.fsproj"}, outputs: []string{"bin", "obj"}},
		{name: "zig", markers: []string{"build.zig"}, outputs: []string{"zig-out", ".zig-cache", "zig-cache"}, dependencies: []string{"zig-pkg"}},
		{name: "nextjs", markers: []string{"next.config.js"}, outputs: []string{".next", "out"}},
		{name: "nuxt", markers: []string{"nuxt.config.ts"}, outputs: []string{".nuxt", ".output"}},
		{name: "vite", markers: []string{"vite.config.ts"}, outputs: []string{"dist"}},
		{name: "angular", markers: []string{"angular.json"}, outputs: []string{"dist"}},
		{name: "laravel", markers: []string{"artisan"}, outputs: []string{"public/build"}},
		{name: "flutter", markers: []string{"pubspec.yaml"}, outputs: []string{"build"}},
		{name: "python", markers: []string{"pyproject.toml", "setup.py"}, outputs: []string{"build", "dist"}, dependencies: []string{".venv", "venv"}},
		{name: "node", markers: []string{"package.json"}, dependencies: []string{"node_modules"}},
		{name: "php", markers: []string{"composer.json"}, dependencies: []string{"vendor"}},
		{name: "go", markers: []string{"go.mod"}, outputs: []string{"bin", "dist"}, dependencies: []string{"vendor"}, requiresGit: true},
		{name: "cmake", markers: []string{"CMakeLists.txt"}, outputs: []string{"build", "cmake-build-debug"}, requiresGit: true},
		{name: "meson", markers: []string{"meson.build"}, outputs: []string{"build", "builddir"}, requiresGit: true},
		{name: "make", markers: []string{"Makefile"}, outputs: []string{"build", "obj"}, requiresGit: true},
		{name: "vcpkg", markers: []string{"vcpkg.json"}, dependencies: []string{"vcpkg_installed"}},
		{name: "odin", markers: []string{"ols.json", "main.odin"}, outputs: []string{"build", "bin"}, requiresGit: true},
	}
}

// tree lists the folders of the case, ready for makeTree.
func (c builtInCase) tree() []string {
	var tree []string
	for _, rel := range slices.Concat(c.outputs, c.dependencies) {
		tree = append(tree, rel+"/")
	}

	return tree
}

// want lists the matches expected for the case in the module at root, proved by
// marker.
func (c builtInCase) want(root, marker string) []Folder {
	var want []Folder

	add := func(kind Kind, names []string) {
		for _, rel := range names {
			match := proven(marker, folder(root, rel, kind, c.name))
			match.RequiresGit = c.requiresGit
			want = append(want, match)
		}
	}

	add(KindBuild, c.outputs)
	add(KindDependency, c.dependencies)

	return want
}

// Every case runs against all built-in mappings, so that no other type can
// claim its folders.
func TestMatch_builtIn(t *testing.T) {
	t.Parallel()

	mappings, err := mapping.BuiltIn()
	require.NoError(t, err)

	cases := builtInCases()

	var want, got []string
	for _, c := range cases {
		want = append(want, c.name)
	}

	for _, m := range mappings {
		got = append(got, m.Name)
	}

	require.Equal(t, want, got, "every built-in mapping needs a case")

	for _, c := range cases {
		t.Run(c.name+" without marker", func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			makeTree(t, root, c.tree()...)

			folders, problems := match(root, mappings)

			assert.Empty(t, folders)
			assert.Empty(t, problems)
		})

		for _, marker := range c.markers {
			t.Run(c.name+" with "+marker, func(t *testing.T) {
				t.Parallel()

				root := t.TempDir()
				makeTree(t, root, append(c.tree(), marker)...)

				folders, problems := match(root, mappings)

				assert.ElementsMatch(t, c.want(root, marker), folders)
				assert.Empty(t, problems)
			})
		}
	}
}

// recheckScan scans root, leaving every folder without a verdict, as Match does.
func recheckScan(t *testing.T, root string, mappings []mapping.Mapping) []Folder {
	t.Helper()

	result, err := Scan(t.Context(), root, Options{
		Mappings: mappings,
		Checker: checkFunc(func(context.Context, Folder) (Verdict, error) {
			return Verdict{}, nil
		}),
	})
	require.NoError(t, err)

	return result.Folders
}

// recheckPaths lists everything below root, the links but not what they lead to.
func recheckPaths(t *testing.T, root string) []string {
	t.Helper()

	var paths []string

	// A folder that can't be read is listed, without what is in it.
	require.NoError(t, filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
		if err == nil && path != root {
			paths = append(paths, path)
		}

		return nil
	}))

	return paths
}

// Match must give the answer of a full scan, whatever it is asked about.
func TestMatch_asScan(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	mappings := variedTree(t, root, 3)
	makeTree(t, root,
		"gradle/settings.gradle", "gradle/a/b/src/", "gradle/a/b/build/x/src/", "gradle/a/b/build/x/build/",
		"gradle/c/build.gradle", "gradle/c/src/", "gradle/c/build/",
		"gradle/d/settings.gradle.kts", "gradle/d/e/pubspec.yaml", "gradle/d/e/src/", "gradle/d/e/build/",
		"nosettings/src/", "nosettings/build/",
		"mono/go.work", "mono/api/go.mod", "mono/api/bin/", "mono/api/vendor/",
	)

	want := map[string]Folder{}
	for _, found := range recheckScan(t, root, mappings) {
		want[found.Path] = found
	}

	require.Greater(t, len(want), 25, "the tree must give the comparison enough to do")

	found := 0

	for _, path := range recheckPaths(t, root) {
		got, ok, err := Match(t.Context(), root, path, mappings)
		require.NoError(t, err, path)

		expected, scanned := want[path]
		require.Equal(t, scanned, ok, path)
		require.Equal(t, expected, got, path)

		if ok {
			found++
		}
	}

	assert.Equal(t, len(want), found, "every folder of the scan must have been asked about")
}

// MatchInside must give what a full scan finds inside each folder it matches.
func TestMatchInside_asScan(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	mappings := append(variedTree(t, root, 3),
		build("assets", "assets.json", "public/build"),
		build("cached", "cache.json", "public/build/cache"),
		mapping.Mapping{Name: "packages", Markers: []string{"packages.json"}, Dependencies: []string{"public/lib/deps"}},
		build("wild", "wild.json", "public/*/out"),
	)
	makeTree(t, root,
		"mixed/site.txt", "mixed/assets.json", "mixed/cache.json", "mixed/packages.json", "mixed/wild.json",
		"mixed/public/build/cache/", "mixed/public/lib/deps/", "mixed/public/a/out/", "mixed/public/b/out/",
		"mixed/public/pom.xml", "mixed/public/target/",
		"mixed/public-old/", "mixed/sub/site.txt", "mixed/sub/public/",
		"locked/site.txt", "locked/wild.json", "locked/public/a/out/",
	)

	// Where permissions count, "wild" can't look into a folder inside a match.
	permissions := runtime.GOOS != "windows" && os.Geteuid() != 0
	if permissions {
		forbid(t, filepath.Join(root, "locked", "public", "a"))
	}

	result, err := Scan(t.Context(), root, Options{
		Mappings: mappings,
		Checker: checkFunc(func(context.Context, Folder) (Verdict, error) {
			return Verdict{}, nil
		}),
	})
	require.NoError(t, err)

	holders, refused := 0, 0

	for _, outer := range result.Folders {
		inside := outer.Path + string(filepath.Separator)

		var want []Folder

		for _, found := range result.Folders {
			if strings.HasPrefix(found.Path, inside) {
				want = append(want, found)
			}
		}

		unread := slices.ContainsFunc(result.Problems, func(p Problem) bool {
			return p.Path == outer.Path || strings.HasPrefix(p.Path, inside)
		})

		got, err := MatchInside(t.Context(), root, outer.Path, mappings)

		// What a scan could not read there, the answer can't vouch for either.
		if unread && err != nil {
			refused++

			continue
		}

		require.NoError(t, err, outer.Path)
		require.ElementsMatch(t, want, got, outer.Path)

		if len(want) > 0 {
			holders++
		}
	}

	require.Greater(t, holders, 3, "the tree must have folders inside folders")

	if permissions {
		assert.Equal(t, 1, refused, "the tree has one match with an unreadable folder inside")
	}
}

func TestMatchInside(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	makeTree(t, root,
		"site.txt", "assets.json", "packages.json", "public/build/x/", "public/lib/deps/",
		"other/pom.xml", "other/target/", "plain/",
	)
	link(t, root, "public", "linked")

	mappings := append(builtIn(t),
		build("site", "site.txt", "public"),
		build("assets", "assets.json", "public/build"),
		mapping.Mapping{Name: "packages", Markers: []string{"packages.json"}, Dependencies: []string{"public/lib/deps"}},
	)

	tests := []struct {
		name string
		path string
		want []string
	}{
		{name: "a folder with two inside", path: "public", want: []string{"public/build", "public/lib/deps"}},
		{name: "a folder between them", path: "public/lib", want: []string{"public/lib/deps"}},
		{name: "a folder with none inside", path: "other/target"},
		{name: "one of the inner ones", path: "public/build"},
		{name: "a link", path: "linked"},
		{name: "missing", path: "gone"},
		{name: "below a missing folder", path: "gone/public"},
		{name: "the root", path: "."},
		{name: "outside the root", path: "../public"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := MatchInside(t.Context(), root, filepath.Join(root, filepath.FromSlash(tt.path)), mappings)
			require.NoError(t, err)

			var names []string

			for _, found := range got {
				name, err := filepath.Rel(root, found.Path)
				require.NoError(t, err)

				names = append(names, filepath.ToSlash(name))
			}

			assert.Equal(t, tt.want, names)
		})
	}
}

// An answer that could lack a folder is an error.
func TestMatchInside_errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// locked is a folder below the root that loses all permissions.
		locked    string
		cancelled bool
		path      string
		wantIs    error
	}{
		{name: "the folder can't be read", locked: "public", path: "public", wantIs: fs.ErrPermission},
		{name: "a folder inside can't be read", locked: "public/lib", path: "public", wantIs: fs.ErrPermission},
		{name: "a folder on the way can't be read", locked: "app", path: "app/public", wantIs: fs.ErrPermission},
		{name: "cancelled", cancelled: true, path: "public", wantIs: context.Canceled},
		// What no mapping looks into holds no match.
		{name: "a folder that no mapping looks into", locked: "public/other", path: "public"},
		{name: "a folder beside it", locked: "app", path: "public"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			makeTree(t, root,
				"site.txt", "packages.json", "public/lib/deps/", "public/other/", "app/site.txt", "app/public/",
			)

			mappings := []mapping.Mapping{
				build("site", "site.txt", "public"),
				{Name: "packages", Markers: []string{"packages.json"}, Dependencies: []string{"public/lib/deps"}},
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.cancelled {
				cancel()
			}

			if tt.locked != "" {
				forbid(t, filepath.Join(root, filepath.FromSlash(tt.locked)))
			}

			path := filepath.Join(root, filepath.FromSlash(tt.path))

			got, err := MatchInside(ctx, root, path, mappings)

			if tt.wantIs == nil {
				require.NoError(t, err)
				assert.NotEmpty(t, got)

				return
			}

			require.ErrorIs(t, err, tt.wantIs)
			require.ErrorContains(t, err, path)
			assert.Empty(t, got)
		})
	}
}

func TestMatch_notReached(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	makeTree(t, root,
		"pom.xml", "target/classes/pom.xml", "target/classes/target/",
		".git/pom.xml", ".git/target/",
		"sub/pom.xml", "sub/target/", "file/pom.xml", "file/target",
		// "public" is a match itself, and "artisan" names a folder inside it.
		"web/vite.config.ts", "web/artisan", "web/public/build/", "web/public/pom.xml", "web/public/target/",
	)
	link(t, root, "sub", "linked")

	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "a match", path: "target", want: true},
		{name: "a match further down", path: "sub/target", want: true},
		{name: "inside a matched folder", path: "target/classes/target"},
		{name: "a matched folder that a pattern leads into", path: "web/public", want: true},
		{name: "named by a pattern inside a matched folder", path: "web/public/build", want: true},
		{name: "a module inside a matched folder", path: "web/public/target"},
		{name: "inside .git", path: ".git/target"},
		{name: "below a link", path: "linked/target"},
		{name: "a link", path: "linked"},
		{name: "a file", path: "file/target"},
		{name: "nothing matches it", path: "sub"},
		{name: "missing", path: "sub/gone"},
		{name: "below a missing folder", path: "gone/target"},
		// Some file systems would open these; a scan never writes them.
		{name: "another case above it", path: "Sub/target"},
		{name: "another case", path: "sub/Target"},
		{name: "the root", path: "."},
		{name: "outside the root", path: "../target"},
	}

	mappings := append(builtIn(t), build("site", "vite.config.ts", "public"))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(root, filepath.FromSlash(tt.path))

			got, ok, err := Match(t.Context(), root, path, mappings)

			require.NoError(t, err)
			assert.Equal(t, tt.want, ok)

			if tt.want {
				assert.Equal(t, path, got.Path)
			} else {
				assert.Zero(t, got)
			}
		})
	}
}

func TestMatch_readErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// locked is a folder below root that loses all permissions.
		locked string
		root   string
		path   string
		want   bool
		wantIs error
	}{
		{name: "no root", root: "gone", path: "gone/target", wantIs: fs.ErrNotExist},
		{name: "a folder on the way can't be read", locked: "app", path: "app/target", wantIs: fs.ErrPermission},
		{
			name:   "a folder that the mappings look into can't be read",
			locked: "public",
			path:   "public/build",
			wantIs: fs.ErrPermission,
		},
		{name: "a folder beside the way can't be read", locked: "app", path: "target", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := tempDir(t)
			makeTree(t, base, "pom.xml", "target/", "app/pom.xml", "app/target/", "artisan", "public/build/")

			if tt.locked != "" {
				forbid(t, filepath.Join(base, tt.locked))
			}

			root := filepath.Join(base, tt.root)
			path := filepath.Join(base, filepath.FromSlash(tt.path))

			_, ok, err := Match(t.Context(), root, path, builtIn(t))

			assert.Equal(t, tt.want, ok)

			if tt.wantIs == nil {
				assert.NoError(t, err)

				return
			}

			require.ErrorIs(t, err, tt.wantIs)
			assert.ErrorContains(t, err, "matching "+path)
		})
	}
}

func TestMatch_badCalls(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	makeTree(t, root, "pom.xml", "target/")

	tests := []struct {
		name      string
		cancelled bool
		path      string
		wantErr   string
	}{
		{name: "cancelled", cancelled: true, path: filepath.Join(root, "target"), wantErr: "context canceled"},
		{name: "a path that is not absolute", path: "target", wantErr: "matching target"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.cancelled {
				cancel()
			}

			got, ok, err := Match(ctx, root, tt.path, builtIn(t))

			require.ErrorContains(t, err, tt.wantErr)
			assert.False(t, ok)
			assert.Zero(t, got)
		})
	}
}
