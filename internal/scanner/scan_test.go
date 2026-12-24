package scanner

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

// tempDir is a temporary folder under its real path, as Scan reports it.
func tempDir(t *testing.T) string {
	t.Helper()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	return dir
}

func builtIn(t *testing.T) []mapping.Mapping {
	t.Helper()

	mappings, err := mapping.BuiltIn()
	require.NoError(t, err)

	return mappings
}

// eligible is a Checker that accepts every folder.
var eligible = checkFunc(func(context.Context, Folder) (Verdict, error) {
	return Verdict{Status: StatusEligible}, nil
})

// options looks for the folders of mappings and accepts all of them.
func options(mappings []mapping.Mapping) Options {
	return Options{Mappings: mappings, Checker: eligible}
}

// row is a match with its paths relative to the scanned folder.
type row struct {
	path   string
	module string
	types  []string
}

// rows shortens the folders found below root.
func rows(t *testing.T, root string, folders []Folder) []row {
	t.Helper()

	relative := func(target string) string {
		rel, err := filepath.Rel(root, target)
		require.NoError(t, err)

		return filepath.ToSlash(rel)
	}

	var got []row
	for _, f := range folders {
		got = append(got, row{path: relative(f.Path), module: relative(f.Module), types: f.Types})
	}

	return got
}

func TestScan_tree(t *testing.T) {
	t.Parallel()

	maven := []string{"maven"}

	tests := []struct {
		name string
		tree []string
		want []row
	}{
		{
			name: "multi-module project with another stack inside",
			tree: []string{
				"pom.xml", "target/",
				"order-service/pom.xml", "order-service/target/",
				"payment/pom.xml", "payment/payment-api/pom.xml", "payment/payment-api/target/",
				"web/vite.config.ts", "web/dist/",
			},
			want: []row{
				{path: "order-service/target", module: "order-service", types: maven},
				{path: "payment/payment-api/target", module: "payment/payment-api", types: maven},
				{path: "target", module: ".", types: maven},
				{path: "web/dist", module: "web", types: []string{"vite"}},
			},
		},
		{
			name: "module four levels deep below folders without markers",
			tree: []string{"a/b/c/d/pom.xml", "a/b/c/d/target/", "a/target/"},
			want: []row{{path: "a/b/c/d/target", module: "a/b/c/d", types: maven}},
		},
		{
			// The walk visits "a" before "a-b"; the paths sort the other way.
			name: "sorted by path rather than walk order",
			tree: []string{"a/pom.xml", "a/target/", "a-b/pom.xml", "a-b/target/"},
			want: []row{
				{path: "a-b/target", module: "a-b", types: maven},
				{path: "a/target", module: "a", types: maven},
			},
		},
		{
			name: "git folders are not searched",
			tree: []string{
				".git/pom.xml", ".git/target/",
				"sub/.git/modules/pom.xml", "sub/.git/modules/target/",
				"sub/pom.xml", "sub/target/",
			},
			want: []row{{path: "sub/target", module: "sub", types: maven}},
		},
		{
			name: "matched folders are not searched",
			tree: []string{
				"package.json",
				"node_modules/dep/package.json", "node_modules/dep/node_modules/",
				"pom.xml", "target/classes/pom.xml", "target/classes/target/",
			},
			want: []row{
				{path: "node_modules", module: ".", types: []string{"node"}},
				{path: "target", module: ".", types: maven},
			},
		},
		{
			name: "matched folder with several segments is not searched",
			tree: []string{"artisan", "public/build/package.json", "public/build/node_modules/"},
			want: []row{{path: "public/build", module: ".", types: []string{"laravel"}}},
		},
		{
			name: "folder of two modules belongs to the nearest",
			tree: []string{"artisan", "public/pubspec.yaml", "public/build/"},
			want: []row{{path: "public/build", module: "public", types: []string{"laravel", "flutter"}}},
		},
		{name: "nothing to find", tree: []string{"src/main.c", "build/"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			makeTree(t, root, tt.tree...)

			result, err := Scan(t.Context(), root, options(builtIn(t)))

			require.NoError(t, err)
			assert.Equal(t, root, result.Root)
			assert.Equal(t, tt.want, rows(t, root, result.Folders))
			assert.Empty(t, result.Problems)
		})
	}
}

func TestScan_projects(t *testing.T) {
	t.Parallel()

	const modules = "<project><modules/></project>"

	// The example of docs/PRD.md.
	shop := map[string]string{
		"shop/pom.xml":                     modules,
		"shop/target/":                     "",
		"shop/order-service/pom.xml":       "<project/>",
		"shop/order-service/target/":       "",
		"shop/payment/pom.xml":             modules,
		"shop/payment/payment-api/pom.xml": "<project/>",
		"shop/payment/payment-api/target/": "",
		"shop/web/vite.config.ts":          "",
		"shop/web/dist/":                   "",
		"parser/Cargo.toml":                "[package]",
		"parser/target/":                   "",
		"gateway/settings.gradle":          "",
		"gateway/libs/core/build.gradle":   "",
		"gateway/libs/core/build/":         "",
		"mono/package.json":                `{"workspaces": []}`,
		"mono/packages/ui/vite.config.ts":  "",
		"mono/packages/ui/dist/":           "",
		"site/artisan":                     "",
		"site/public/go.work":              "",
		"site/public/build/":               "",
		"api/Api.sln":                      "",
		"api/Api/Api.csproj":               "",
		"api/Api/bin/":                     "",
		"plain/settings.gradle/":           "",
		"plain/app/build.gradle":           "",
		"plain/app/build/":                 "",
		"native/go.work":                   "",
		"native/tools/go.mod":              "",
		"native/tools/bin/":                "",
		"native/tools/vendor/":             "",
	}

	tests := []struct {
		name string
		path string
		// want maps each folder found to its project, both below the scanned
		// path.
		want map[string]string
	}{
		{
			name: "from above every project",
			path: ".",
			want: map[string]string{
				"shop/target":                     "shop",
				"shop/order-service/target":       "shop",
				"shop/payment/payment-api/target": "shop",
				"shop/web/dist":                   "shop",
				"parser/target":                   "parser",
				"gateway/libs/core/build":         "gateway",
				"mono/packages/ui/dist":           "mono",
				// The root lies between the module and its output.
				"site/public/build":   "site",
				"api/Api/bin":         "api",
				"plain/app/build":     "plain/app",
				"native/tools/bin":    "native",
				"native/tools/vendor": "native",
			},
		},
		{
			name: "the scanned folder is the root",
			path: "shop",
			want: map[string]string{
				"target":                     ".",
				"order-service/target":       ".",
				"payment/payment-api/target": ".",
				"web/dist":                   ".",
			},
		},
		{
			name: "a root above the scanned path is not used",
			path: "shop/payment",
			want: map[string]string{"payment-api/target": "."},
		},
		{
			name: "modules without a root are their own projects",
			path: "shop/web",
			want: map[string]string{"dist": "."},
		},
	}

	base := tempDir(t)

	for name, content := range shop {
		if strings.HasSuffix(name, "/") {
			makeTree(t, base, name)
		} else {
			writeFile(t, base, name, content)
		}
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := filepath.Join(base, filepath.FromSlash(tt.path))

			result, err := Scan(t.Context(), root, options(builtIn(t)))

			require.NoError(t, err)
			assert.Empty(t, result.Problems)

			got := map[string]string{}

			for _, found := range result.Folders {
				path, err := filepath.Rel(root, found.Path)
				require.NoError(t, err)

				project, err := filepath.Rel(root, found.Project)
				require.NoError(t, err)

				got[filepath.ToSlash(path)] = filepath.ToSlash(project)
			}

			assert.Equal(t, tt.want, got)
		})
	}
}

// A build file that can't be used never fails a scan.
func TestScan_damagedBuildFiles(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	makeTree(t, root, "a/target/", "a/b/target/")
	writeFile(t, root, "a/pom.xml", "<project><modules>")
	writeFile(t, root, "a/b/pom.xml", "<project/>")
	writeFile(t, root, "package.json", "{")

	result, err := Scan(t.Context(), root, options(builtIn(t)))

	require.NoError(t, err)
	assert.Empty(t, result.Problems)
	require.Len(t, result.Folders, 2)

	for _, found := range result.Folders {
		assert.Equal(t, found.Module, found.Project)
	}
}

func TestScan_merge(t *testing.T) {
	t.Parallel()

	// The inner module's mapping comes first, so that walk order and mapping
	// order differ.
	inner := mapping.Mapping{Name: "inner", Markers: []string{"inner.txt"}, Outputs: []string{"build"}}
	outer := mapping.Mapping{Name: "outer", Markers: []string{"outer.txt"}, Outputs: []string{"public/build"}}

	gitRequired := func(m mapping.Mapping) mapping.Mapping {
		m.RequireGit = true

		return m
	}
	asDependency := func(m mapping.Mapping) mapping.Mapping {
		m.Outputs, m.Dependencies = nil, m.Outputs

		return m
	}

	tests := []struct {
		name        string
		mappings    []mapping.Mapping
		kind        Kind
		requiresGit bool
	}{
		{name: "neither requires Git", mappings: []mapping.Mapping{inner, outer}, kind: KindBuild},
		{name: "inner requires Git", mappings: []mapping.Mapping{gitRequired(inner), outer}, kind: KindBuild, requiresGit: true},
		{name: "outer requires Git", mappings: []mapping.Mapping{inner, gitRequired(outer)}, kind: KindBuild, requiresGit: true},
		{name: "inner holds dependencies", mappings: []mapping.Mapping{asDependency(inner), outer}, kind: KindDependency},
		{name: "outer holds dependencies", mappings: []mapping.Mapping{inner, asDependency(outer)}, kind: KindDependency},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			makeTree(t, root, "outer.txt", "public/inner.txt", "public/build/")

			result, err := Scan(t.Context(), root, options(tt.mappings))

			require.NoError(t, err)
			assert.Equal(t, []Folder{{
				Path:        filepath.Join(root, "public", "build"),
				Module:      filepath.Join(root, "public"),
				Project:     filepath.Join(root, "public"),
				Evidence:    filepath.Join(root, "public", "inner.txt"),
				Types:       []string{"inner", "outer"},
				Kind:        tt.kind,
				RequiresGit: tt.requiresGit,
				Status:      StatusEligible,
			}}, result.Folders)
		})
	}
}

func TestScan_links(t *testing.T) {
	t.Parallel()

	// The project next to the scanned folder must never appear.
	base := tempDir(t)
	makeTree(t, base,
		"outside/pom.xml", "outside/target/",
		"root/pom.xml", "root/sub/", "root/app/pom.xml",
	)

	root := filepath.Join(base, "root")
	link(t, base, "outside", filepath.Join("root", "linked"))
	link(t, base, "root", filepath.Join("root", "sub", "loop"))
	link(t, base, filepath.Join("outside", "target"), filepath.Join("root", "app", "target"))

	result, err := Scan(t.Context(), root, options(builtIn(t)))

	require.NoError(t, err)
	assert.Empty(t, result.Folders)
	assert.Empty(t, result.Problems)
}

func TestScan_root(t *testing.T) {
	t.Parallel()

	base := tempDir(t)
	makeTree(t, base, "project/pom.xml", "project/target/", "file")
	link(t, base, "project", "shortcut")

	project := filepath.Join(base, "project")

	t.Run("given as a link", func(t *testing.T) {
		t.Parallel()

		result, err := Scan(t.Context(), filepath.Join(base, "shortcut"), options(builtIn(t)))

		require.NoError(t, err)
		assert.Equal(t, project, result.Root)
		assert.Equal(t, []row{{path: "target", module: ".", types: []string{"maven"}}}, rows(t, project, result.Folders))
	})

	t.Run("given with a trailing separator", func(t *testing.T) {
		t.Parallel()

		result, err := Scan(t.Context(), project+string(filepath.Separator), options(builtIn(t)))

		require.NoError(t, err)
		assert.Equal(t, project, result.Root)
		assert.Len(t, result.Folders, 1)
	})

	failures := []struct {
		name    string
		root    string
		wantErr string
		wantIs  error
	}{
		{name: "empty", root: "", wantErr: "no folder to scan"},
		{name: "missing", root: filepath.Join(base, "gone"), wantErr: "resolving", wantIs: fs.ErrNotExist},
		{name: "a file", root: filepath.Join(base, "file"), wantErr: "is not a folder"},
	}

	for _, tt := range failures {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, err := Scan(t.Context(), tt.root, options(builtIn(t)))

			require.ErrorContains(t, err, tt.wantErr)
			assert.Zero(t, result)

			if tt.wantIs != nil {
				assert.ErrorIs(t, err, tt.wantIs)
			}
		})
	}
}

func TestScan_relativeRoot(t *testing.T) {
	root := tempDir(t)
	makeTree(t, root, "pom.xml", "target/")
	t.Chdir(root)

	result, err := Scan(t.Context(), ".", options(builtIn(t)))

	require.NoError(t, err)
	assert.Equal(t, root, result.Root)
	assert.Len(t, result.Folders, 1)
}

// ".." after a link leads to the parent of the link's target, as it does for ls
// and find, not to the folder that holds the link.
func TestScan_dotDot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip(`Windows applies ".." to the written path`)
	}

	base := tempDir(t)
	makeTree(t, base,
		"real/project/pom.xml", "real/project/target/",
		"real/sibling/pom.xml", "real/sibling/target/",
		"here/other/pom.xml", "here/other/target/",
	)
	link(t, base, filepath.Join("real", "project"), filepath.Join("here", "shortcut"))

	here := filepath.Join(base, "here")
	inside := filepath.Join(here, "shortcut")
	physical := filepath.Join(base, "real")
	sibling := filepath.Join(physical, "sibling")

	// Paths with ".." are put together by hand: filepath.Join would remove it.
	const sep = string(filepath.Separator)

	tests := []struct {
		name string
		cwd  string
		path string
		want string
	}{
		{name: "parent from inside a linked folder", cwd: inside, path: "..", want: physical},
		{name: "sibling from inside a linked folder", cwd: inside, path: ".." + sep + "sibling", want: sibling},
		{name: "parent of a link from outside", cwd: here, path: "shortcut" + sep + "..", want: physical},
		{name: "parent of a link in an absolute path", cwd: base, path: inside + sep + "..", want: physical},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Chdir also sets PWD to the path as written, as a shell does.
			t.Chdir(tt.cwd)

			result, err := Scan(t.Context(), tt.path, options(builtIn(t)))

			require.NoError(t, err)
			assert.Equal(t, tt.want, result.Root)
		})
	}

	t.Run("parent of a missing folder", func(t *testing.T) {
		_, err := Scan(t.Context(), here+sep+"gone"+sep+"..", options(builtIn(t)))

		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}

func TestScan_removedCurrentFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not remove the current folder")
	}

	gone := filepath.Join(tempDir(t), "gone")
	require.NoError(t, os.Mkdir(gone, 0o750))
	t.Chdir(gone)
	require.NoError(t, os.Remove(gone))

	result, err := Scan(t.Context(), ".", options(builtIn(t)))

	require.ErrorContains(t, err, "resolving .")
	assert.Zero(t, result)
}

func TestScan_forbidden(t *testing.T) {
	t.Parallel()

	t.Run("folders are reported once and the rest scanned", func(t *testing.T) {
		t.Parallel()

		// The Laravel project looks into "public", which the walk enters too.
		root := tempDir(t)
		makeTree(t, root, "artisan", "public/", "locked/pom.xml", "ok/pom.xml", "ok/target/")
		forbid(t, filepath.Join(root, "public"))
		forbid(t, filepath.Join(root, "locked"))

		result, err := Scan(t.Context(), root, options(builtIn(t)))

		require.NoError(t, err)
		assert.Equal(t, []row{{path: "ok/target", module: "ok", types: []string{"maven"}}}, rows(t, root, result.Folders))
		require.Len(t, result.Problems, 2)
		assert.Equal(t, filepath.Join(root, "locked"), result.Problems[0].Path)
		assert.Equal(t, filepath.Join(root, "public"), result.Problems[1].Path)

		for _, problem := range result.Problems {
			require.ErrorIs(t, problem.Err, fs.ErrPermission)
			assert.ErrorContains(t, problem.Err, "reading folder")
		}
	})

	t.Run("scanned folder fails the scan", func(t *testing.T) {
		t.Parallel()

		root := filepath.Join(tempDir(t), "locked")
		require.NoError(t, os.Mkdir(root, 0o750))
		forbid(t, root)

		result, err := Scan(t.Context(), root, options(builtIn(t)))

		require.ErrorIs(t, err, fs.ErrPermission)
		require.ErrorContains(t, err, "scanning")
		assert.Zero(t, result)
	})
}

func TestScan_checks(t *testing.T) {
	t.Parallel()

	tree := []string{"pom.xml", "target/", "web/vite.config.ts", "web/package.json", "web/dist/", "web/node_modules/"}

	tests := []struct {
		name  string
		types []string
		want  []string
	}{
		{name: "every folder", want: []string{"target", "web/dist", "web/node_modules"}},
		{name: "only the wanted types are checked", types: []string{"maven", "node"}, want: []string{"target", "web/node_modules"}},
		{name: "no folder of the type", types: []string{"rust"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			makeTree(t, root, tree...)

			var (
				mu      sync.Mutex
				checked []string
			)

			opts := options(builtIn(t))
			opts.Types = tt.types
			opts.Checker = checkFunc(func(_ context.Context, f Folder) (Verdict, error) {
				mu.Lock()
				defer mu.Unlock()

				rel, err := filepath.Rel(root, f.Path)
				checked = append(checked, filepath.ToSlash(rel))

				return Verdict{Status: StatusEligible, Size: int64(len(f.Path))}, err
			})

			result, err := Scan(t.Context(), root, opts)

			require.NoError(t, err)
			assert.Empty(t, result.Problems)
			assert.ElementsMatch(t, tt.want, checked)

			var found []string
			for _, row := range rows(t, root, result.Folders) {
				found = append(found, row.path)
			}

			assert.Equal(t, tt.want, found)

			for _, folder := range result.Folders {
				assert.Equal(t, StatusEligible, folder.Status)
				assert.Equal(t, int64(len(folder.Path)), folder.Size)
			}
		})
	}
}

func TestScan_problems(t *testing.T) {
	t.Parallel()

	// The walk fails in "b", the checks of the folders on either side of it.
	root := tempDir(t)
	makeTree(t, root, "a/pom.xml", "a/target/", "b/", "c/pom.xml", "c/target/", "d/pom.xml", "d/target/")
	forbid(t, filepath.Join(root, "b"))

	opts := options(builtIn(t))
	opts.Checker = checkFunc(func(_ context.Context, f Folder) (Verdict, error) {
		if filepath.Base(f.Module) == "c" {
			return Verdict{Status: StatusEligible}, nil
		}

		return Verdict{}, fs.ErrNotExist
	})

	result, err := Scan(t.Context(), root, opts)

	require.NoError(t, err)
	assert.Equal(t, []row{{path: "c/target", module: "c", types: []string{"maven"}}}, rows(t, root, result.Folders))

	var failed []string
	for _, problem := range result.Problems {
		failed = append(failed, problem.Path)
	}

	assert.Equal(t, []string{
		filepath.Join(root, "a", "target"),
		filepath.Join(root, "b"),
		filepath.Join(root, "d", "target"),
	}, failed)
}

func TestScan_noChecker(t *testing.T) {
	t.Parallel()

	result, err := Scan(t.Context(), tempDir(t), Options{Mappings: builtIn(t)})

	require.ErrorContains(t, err, "no checker")
	assert.Zero(t, result)
}

func TestScan_cancelledWhileChecking(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	makeTree(t, root, "pom.xml", "target/")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	opts := options(builtIn(t))
	opts.Checker = checkFunc(func(ctx context.Context, _ Folder) (Verdict, error) {
		cancel()

		return Verdict{}, ctx.Err()
	})

	result, err := Scan(ctx, root, opts)

	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "scanning "+root)
	assert.Zero(t, result)
}

// countdown is a context that is cancelled after it has been checked a number
// of times.
type countdown struct {
	context.Context //nolint:containedctx // it is a context itself

	left, checks int
}

func (c *countdown) Err() error {
	c.checks++

	if c.checks > c.left {
		return context.Canceled
	}

	return nil
}

func TestScan_cancelled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		left int
	}{
		{name: "before the walk", left: 0},
		{name: "during the walk", left: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			makeTree(t, root, "a/", "b/", "c/", "d/", "e/")

			ctx := &countdown{Context: t.Context(), left: tt.left}

			result, err := Scan(ctx, root, options(builtIn(t)))

			require.ErrorIs(t, err, context.Canceled)
			assert.Zero(t, result)
			assert.Equal(t, tt.left+1, ctx.checks, "the walk must stop at the first failed check")
		})
	}
}
