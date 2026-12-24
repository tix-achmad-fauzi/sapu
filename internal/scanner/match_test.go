package scanner

import (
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

// Names that several tests share.
const (
	binDir      = "bin"
	buildDir    = "build"
	distDir     = "dist"
	makeType    = "make"
	markerFile  = "marker"
	mavenType   = "maven"
	pomFile     = "pom.xml"
	publicBuild = "public/build"
	realName    = "real"
	targetName  = "target"
)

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

// folder is the expected match of the module at root, with rel written with "/".
func folder(root, rel string, kind Kind, types ...string) Folder {
	return Folder{
		Path:   filepath.Join(root, filepath.FromSlash(rel)),
		Module: root,
		Types:  types,
		Kind:   kind,
	}
}

func build(name, marker string, outputs ...string) mapping.Mapping {
	return mapping.Mapping{Name: name, Markers: []string{marker}, Outputs: outputs}
}

func TestMatch_markers(t *testing.T) {
	t.Parallel()

	maven := build(mavenType, pomFile, targetName)
	next := build("nextjs", "next.config.*", "out")
	dotnet := mapping.Mapping{Name: "dotnet", Markers: []string{"*.csproj", "*.fsproj"}, Outputs: []string{binDir}}

	tests := []struct {
		name    string
		mapping mapping.Mapping
		tree    []string
		want    []string
	}{
		{name: "marker and folder", mapping: maven, tree: []string{pomFile, targetName + "/"}, want: []string{targetName}},
		{name: "folder without marker", mapping: maven, tree: []string{targetName + "/"}},
		{name: "marker without folder", mapping: maven, tree: []string{pomFile, "src/"}},
		{name: "marker is a folder", mapping: maven, tree: []string{"pom.xml/", targetName + "/"}},
		{name: "marker in a subfolder", mapping: maven, tree: []string{"sub/pom.xml", targetName + "/"}},
		{name: "marker case differs", mapping: maven, tree: []string{"Pom.xml", targetName + "/"}},
		{name: "folder case differs", mapping: maven, tree: []string{pomFile, "Target/"}},
		{name: "folder name is a file", mapping: maven, tree: []string{pomFile, targetName}},
		{name: "marker pattern", mapping: next, tree: []string{"next.config.mjs", "out/"}, want: []string{"out"}},
		{name: "marker pattern does not match", mapping: next, tree: []string{"next.config", "out/"}},
		{name: "second marker", mapping: dotnet, tree: []string{"app.fsproj", binDir + "/"}, want: []string{binDir}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			makeTree(t, root, tt.tree...)

			folders, problems := match(root, []mapping.Mapping{tt.mapping})

			var want []Folder
			for _, rel := range tt.want {
				want = append(want, folder(root, rel, KindBuild, tt.mapping.Name))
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
		{name: "several segments", output: publicBuild, tree: []string{"public/build/"}, want: []string{publicBuild}},
		{name: "first segment missing", output: publicBuild, tree: []string{buildDir + "/"}},
		{name: "last segment missing", output: publicBuild, tree: []string{"public/css/"}},
		{name: "first segment is a file", output: publicBuild, tree: []string{"public"}},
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
			makeTree(t, root, append(tt.tree, markerFile)...)

			folders, problems := match(root, []mapping.Mapping{build("any", markerFile, tt.output)})

			var want []Folder
			for _, rel := range tt.want {
				want = append(want, folder(root, rel, KindBuild, "any"))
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
		{name: "marker is a link", output: targetName, tree: []string{realName, targetName + "/"}, target: realName, link: markerFile},
		{name: "folder is a link", output: targetName, tree: []string{markerFile, "real/"}, target: realName, link: targetName},
		{
			name:   "first segment is a link",
			output: publicBuild,
			tree:   []string{markerFile, "real/build/"},
			target: realName,
			link:   "public",
		},
		{
			name:   "last segment is a link",
			output: publicBuild,
			tree:   []string{markerFile, "real/", "public/"},
			target: realName,
			link:   filepath.Join("public", buildDir),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			makeTree(t, root, tt.tree...)
			link(t, root, tt.target, tt.link)

			folders, problems := match(root, []mapping.Mapping{build("any", markerFile, tt.output)})

			assert.Empty(t, folders)
			assert.Empty(t, problems)
		})
	}
}

func TestMatch_severalTypes(t *testing.T) {
	t.Parallel()

	maven := build(mavenType, pomFile, targetName)
	rust := build("rust", "Cargo.toml", targetName)
	gitOnly := mapping.Mapping{Name: makeType, Markers: []string{"Makefile"}, Outputs: []string{targetName}, RequireGit: true}
	deps := mapping.Mapping{Name: "deps", Markers: []string{"deps.txt"}, Dependencies: []string{targetName}}
	twice := build("twice", pomFile, targetName, "t*")

	tree := []string{pomFile, "Cargo.toml", "Makefile", "deps.txt", targetName + "/"}

	tests := []struct {
		name        string
		mappings    []mapping.Mapping
		kind        Kind
		requiresGit bool
		types       []string
	}{
		{name: "types in mapping order", mappings: []mapping.Mapping{rust, maven}, kind: KindBuild, types: []string{"rust", mavenType}},
		{name: "git required by the first", mappings: []mapping.Mapping{gitOnly, maven}, kind: KindBuild, requiresGit: true, types: []string{makeType, mavenType}},
		{name: "git required by the last", mappings: []mapping.Mapping{maven, gitOnly}, kind: KindBuild, requiresGit: true, types: []string{mavenType, makeType}},
		{name: "dependency first", mappings: []mapping.Mapping{deps, maven}, kind: KindDependency, types: []string{"deps", mavenType}},
		{name: "dependency last", mappings: []mapping.Mapping{maven, deps}, kind: KindDependency, types: []string{mavenType, "deps"}},
		{name: "one type matching twice", mappings: []mapping.Mapping{twice}, kind: KindBuild, types: []string{"twice"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			makeTree(t, root, tree...)

			folders, problems := match(root, tt.mappings)

			want := folder(root, targetName, tt.kind, tt.types...)
			want.RequiresGit = tt.requiresGit

			assert.Equal(t, []Folder{want}, folders)
			assert.Empty(t, problems)
		})
	}
}

func TestMatch_problems(t *testing.T) {
	t.Parallel()

	t.Run("missing module folder", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), "gone")

		folders, problems := match(dir, []mapping.Mapping{build("any", markerFile, targetName)})

		assert.Empty(t, folders)
		require.Len(t, problems, 1)
		assert.Equal(t, dir, problems[0].Path)
		require.ErrorIs(t, problems[0].Err, fs.ErrNotExist)
		assert.ErrorContains(t, problems[0].Err, "reading folder")
	})

	t.Run("forbidden subfolder is reported once", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		makeTree(t, root, markerFile, "public/build/", targetName+"/")
		forbid(t, filepath.Join(root, "public"))

		mappings := []mapping.Mapping{
			build("first", markerFile, publicBuild, targetName),
			build("second", markerFile, "public/dist"),
		}

		folders, problems := match(root, mappings)

		assert.Equal(t, []Folder{folder(root, targetName, KindBuild, "first")}, folders)
		require.Len(t, problems, 1)
		assert.Equal(t, filepath.Join(root, "public"), problems[0].Path)
		assert.ErrorIs(t, problems[0].Err, fs.ErrPermission)
	})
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
		{name: "maven", markers: []string{pomFile}, outputs: []string{"target"}},
		{name: "gradle", markers: []string{"build.gradle", "build.gradle.kts"}, outputs: []string{buildDir}},
		{name: "rust", markers: []string{"Cargo.toml"}, outputs: []string{"target"}},
		{name: "dotnet", markers: []string{"app.csproj", "app.fsproj"}, outputs: []string{binDir, "obj"}},
		{name: "zig", markers: []string{"build.zig"}, outputs: []string{"zig-out", ".zig-cache", "zig-cache"}, dependencies: []string{"zig-pkg"}},
		{name: "nextjs", markers: []string{"next.config.js"}, outputs: []string{".next", "out"}},
		{name: "nuxt", markers: []string{"nuxt.config.ts"}, outputs: []string{".nuxt", ".output"}},
		{name: "vite", markers: []string{"vite.config.ts"}, outputs: []string{distDir}},
		{name: "angular", markers: []string{"angular.json"}, outputs: []string{distDir}},
		{name: "laravel", markers: []string{"artisan"}, outputs: []string{publicBuild}},
		{name: "flutter", markers: []string{"pubspec.yaml"}, outputs: []string{buildDir}},
		{name: "python", markers: []string{"pyproject.toml", "setup.py"}, outputs: []string{buildDir, distDir}, dependencies: []string{".venv", "venv"}},
		{name: "node", markers: []string{"package.json"}, dependencies: []string{"node_modules"}},
		{name: "php", markers: []string{"composer.json"}, dependencies: []string{"vendor"}},
		{name: "go", markers: []string{"go.mod"}, outputs: []string{binDir, distDir}, dependencies: []string{"vendor"}, requiresGit: true},
		{name: "cmake", markers: []string{"CMakeLists.txt"}, outputs: []string{buildDir, "cmake-build-debug"}, requiresGit: true},
		{name: "meson", markers: []string{"meson.build"}, outputs: []string{buildDir, "builddir"}, requiresGit: true},
		{name: makeType, markers: []string{"Makefile"}, outputs: []string{buildDir, "obj"}, requiresGit: true},
		{name: "vcpkg", markers: []string{"vcpkg.json"}, dependencies: []string{"vcpkg_installed"}},
		{name: "odin", markers: []string{"ols.json", "main.odin"}, outputs: []string{buildDir, binDir}, requiresGit: true},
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

// want lists the matches expected for the case in the module at root.
func (c builtInCase) want(root string) []Folder {
	var want []Folder

	add := func(kind Kind, names []string) {
		for _, rel := range names {
			match := folder(root, rel, kind, c.name)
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

				assert.ElementsMatch(t, c.want(root), folders)
				assert.Empty(t, problems)
			})
		}
	}
}
