package scanner_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/cleaner"
	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

// A build folder without a build file beside it is found, and may be deleted
// only if Git ignores it.
//
//nolint:paralleltest // isolate sets the environment.
func TestScan_GradleWithoutBuildFile(t *testing.T) {
	isolate(t)

	mappings, err := mapping.BuiltIn()
	require.NoError(t, err)

	module := []string{"settings.gradle", "lib/src/", "lib/build/output"}

	tests := []struct {
		name string
		tree []string
		// git makes the folder a repository, with these ignore rules.
		git     bool
		ignored string
		// tracked is a file that Git is made to track.
		tracked string
		// want is the reason for the one folder found, "" if it is eligible.
		want    scanner.ReasonCode
		missing bool
	}{
		{name: "ignored by Git", tree: module, git: true, ignored: "build/\n"},
		{name: "not ignored by Git", tree: module, git: true, want: scanner.ReasonNotIgnored},
		{
			name:    "tracked by Git",
			tree:    module,
			git:     true,
			ignored: "build/\n",
			tracked: "lib/build/output",
			want:    scanner.ReasonTracked,
		},
		{name: "outside Git", tree: module, want: scanner.ReasonRequiresGit},
		{
			name:    "no src folder",
			tree:    []string{"settings.gradle", "lib/build/output"},
			git:     true,
			ignored: "build/\n",
			missing: true,
		},
		{
			name:    "no settings file",
			tree:    []string{"lib/src/", "lib/build/output"},
			git:     true,
			ignored: "build/\n",
			missing: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := gradleTree(t, tt.tree...)
			if tt.git {
				repository(t, root, tt.ignored)
			}

			if tt.tracked != "" {
				run(t, root, "add", "--force", tt.tracked)
			}

			result, err := scanner.Scan(t.Context(), root,
				scanner.Options{Mappings: mappings, Checker: cleaner.New()})

			require.NoError(t, err)
			assert.Empty(t, result.Problems)

			if tt.missing {
				assert.Empty(t, result.Folders)

				return
			}

			require.Len(t, result.Folders, 1)
			found := result.Folders[0]

			assert.Equal(t, filepath.Join(root, "lib", "build"), found.Path)
			assert.Equal(t, filepath.Join(root, "lib"), found.Module)
			assert.Equal(t, root, found.Project)
			assert.Equal(t, filepath.Join(root, "settings.gradle"), found.Evidence)
			assert.Equal(t, []string{"gradle"}, found.Types)
			assert.True(t, found.RequiresGit)
			assert.Equal(t, tt.want, found.Reason.Code)

			status := scanner.StatusEligible
			if tt.want != "" {
				status = scanner.StatusSkipped
			}

			assert.Equal(t, status, found.Status)
		})
	}
}

// gradleFolder is a folder found, with its paths below the scanned one.
type gradleFolder struct {
	path        string
	module      string
	evidence    string
	types       string // joined with "+"
	requiresGit bool
	dependency  bool
}

// withoutBuildFile is the match of the build folder of the module, proved by the
// settings file alone.
func withoutBuildFile(module, settings string) gradleFolder {
	path := "build"
	if module != "." {
		path = module + "/build"
	}

	return gradleFolder{path: path, module: module, evidence: settings, types: "gradle", requiresGit: true}
}

func TestScan_GradleLayouts(t *testing.T) {
	t.Parallel()

	found := []gradleFolder{withoutBuildFile("lib", "settings.gradle")}

	tests := []struct {
		name string
		tree []string
		// links maps the name of each link to its target.
		links map[string]string
		path  string
		want  []gradleFolder
	}{
		{
			name: "settings file far above the module",
			tree: []string{"settings.gradle.kts", "a/b/lib/src/", "a/b/lib/build/"},
			want: []gradleFolder{withoutBuildFile("a/b/lib", "settings.gradle.kts")},
		},
		{
			name: "settings file in the module's own folder",
			tree: []string{"settings.gradle", "src/", "build/"},
			want: []gradleFolder{withoutBuildFile(".", "settings.gradle")},
		},
		{
			name: "the nearest settings file",
			tree: []string{"settings.gradle", "a/settings.gradle.kts", "a/lib/src/", "a/lib/build/"},
			want: []gradleFolder{withoutBuildFile("a/lib", "a/settings.gradle.kts")},
		},
		{
			name: "both settings files in one folder",
			tree: []string{"settings.gradle.kts", "settings.gradle", "lib/src/", "lib/build/"},
			want: found,
		},
		{
			name: "modules side by side and nested",
			tree: []string{
				"settings.gradle",
				"a/src/", "a/build/", "a/b/src/", "a/b/build/", "c/src/", "c/build/",
			},
			want: []gradleFolder{
				withoutBuildFile("a/b", "settings.gradle"),
				withoutBuildFile("a", "settings.gradle"),
				withoutBuildFile("c", "settings.gradle"),
			},
		},
		{
			name: "the found folder is not entered",
			tree: []string{"settings.gradle", "lib/src/", "lib/build/in/src/", "lib/build/in/build/"},
			want: found,
		},
		{
			name: "build.gradle beside it",
			tree: []string{"settings.gradle", "lib/build.gradle", "lib/src/", "lib/build/"},
			want: []gradleFolder{{path: "lib/build", module: "lib", evidence: "lib/build.gradle", types: "gradle"}},
		},
		{
			name: "build.gradle.kts beside it",
			tree: []string{"settings.gradle", "lib/build.gradle.kts", "lib/src/", "lib/build/"},
			want: []gradleFolder{{path: "lib/build", module: "lib", evidence: "lib/build.gradle.kts", types: "gradle"}},
		},
		{name: "src is a file", tree: []string{"settings.gradle", "lib/src", "lib/build/"}},
		{
			name:  "src is a link",
			tree:  []string{"settings.gradle", "lib/build/", "code/"},
			links: map[string]string{"lib/src": "code"},
		},
		{name: "src has another case", tree: []string{"settings.gradle", "lib/Src/", "lib/build/"}},
		{name: "build is a file", tree: []string{"settings.gradle", "lib/src/", "lib/build"}},
		{
			name:  "build is a link",
			tree:  []string{"settings.gradle", "lib/src/", "output/"},
			links: map[string]string{"lib/build": "output"},
		},
		{name: "build has another case", tree: []string{"settings.gradle", "lib/src/", "lib/Build/"}},
		{
			name:  "settings file is a link",
			tree:  []string{"real", "lib/src/", "lib/build/"},
			links: map[string]string{"settings.gradle": "real"},
		},
		{name: "settings file is a folder", tree: []string{"settings.gradle/", "lib/src/", "lib/build/"}},
		{
			name:  "a nearer link does not hide a settings file",
			tree:  []string{"settings.gradle", "real", "a/lib/src/", "a/lib/build/"},
			links: map[string]string{"a/settings.gradle": "real"},
			want:  []gradleFolder{withoutBuildFile("a/lib", "settings.gradle")},
		},
		{
			name: "settings file in a folder beside the module's",
			tree: []string{"other/settings.gradle", "lib/src/", "lib/build/"},
		},
		{
			name: "settings file above the scanned path",
			tree: []string{"settings.gradle", "a/lib/src/", "a/lib/build/"},
			path: "a",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := gradleTree(t, tt.tree...)
			for name, target := range tt.links {
				gradleLink(t, root, target, name)
			}

			scanned := filepath.Join(root, filepath.FromSlash(tt.path))

			assert.Equal(t, tt.want, gradleScan(t, scanned, scanner.Options{Mappings: builtInMappings(t)}))
		})
	}
}

func TestScan_GradleWithOtherTypes(t *testing.T) {
	t.Parallel()

	gradle := mapping.Mapping{Name: "gradle", Markers: []string{"build.gradle"}, Outputs: []string{"build"}, Source: mapping.SourceBuiltIn}
	users, unsourced := gradle, gradle
	users.Source, unsourced.Source = mapping.SourceUser, ""
	first := mapping.Mapping{Name: "first", Markers: []string{"first.txt"}, Outputs: []string{"build"}}
	deps := mapping.Mapping{Name: "deps", Markers: []string{"deps.txt"}, Dependencies: []string{"build"}}
	other := mapping.Mapping{Name: "other", Markers: []string{"first.txt"}, Outputs: []string{"build"}}

	both := func(types, evidence string) []gradleFolder {
		match := withoutBuildFile("lib", evidence)
		match.types = types

		return []gradleFolder{match}
	}

	pubspec := []string{"settings.gradle", "lib/pubspec.yaml", "lib/src/", "lib/build/"}
	ordered := []string{"settings.gradle", "lib/first.txt", "lib/deps.txt", "lib/src/", "lib/build/"}

	dependency := both("gradle+deps", "settings.gradle")
	dependency[0].dependency = true

	tests := []struct {
		name string
		tree []string
		// mappings are the built-in ones if nil.
		mappings []mapping.Mapping
		types    []string
		want     []gradleFolder
	}{
		{name: "another type too", tree: pubspec, want: both("gradle+flutter", "settings.gradle")},
		{
			name:  "filtered by gradle",
			tree:  pubspec,
			types: []string{"gradle"},
			want:  both("gradle+flutter", "settings.gradle"),
		},
		{
			name:  "filtered by the other type",
			tree:  pubspec,
			types: []string{"flutter"},
			want:  both("gradle+flutter", "settings.gradle"),
		},
		{name: "filtered by a type it is not", tree: pubspec, types: []string{"maven"}},
		{
			// The evidence is that of the first type, as for any folder.
			name:     "a type listed before gradle",
			tree:     ordered,
			mappings: []mapping.Mapping{first, gradle},
			want:     both("first+gradle", "lib/first.txt"),
		},
		{
			name:     "a type holding dependencies",
			tree:     ordered,
			mappings: []mapping.Mapping{gradle, deps},
			want:     dependency,
		},
		{
			// A module above claims the folder first; the nearer one takes it over.
			name: "a folder of two modules",
			tree: []string{"settings.gradle", "artisan", "public/src/", "public/build/"},
			want: []gradleFolder{{
				path: "public/build", module: "public", evidence: "settings.gradle",
				types: "gradle+laravel", requiresGit: true,
			}},
		},
		{
			name:     "a user's gradle mapping has no rule",
			tree:     ordered,
			mappings: []mapping.Mapping{users},
		},
		{
			name:     "a gradle mapping of unknown source has no rule",
			tree:     ordered,
			mappings: []mapping.Mapping{unsourced},
		},
		{
			name:     "a user's gradle mapping still matches its markers",
			tree:     []string{"settings.gradle", "lib/build.gradle", "lib/src/", "lib/build/"},
			mappings: []mapping.Mapping{users},
			want:     []gradleFolder{{path: "lib/build", module: "lib", evidence: "lib/build.gradle", types: "gradle"}},
		},
		{
			name:     "no gradle mapping",
			tree:     ordered,
			mappings: []mapping.Mapping{other},
			want:     []gradleFolder{{path: "lib/build", module: "lib", evidence: "lib/first.txt", types: "other"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mappings := tt.mappings
			if mappings == nil {
				mappings = builtInMappings(t)
			}

			options := scanner.Options{Mappings: mappings, Types: tt.types}

			assert.Equal(t, tt.want, gradleScan(t, gradleTree(t, tt.tree...), options))
		})
	}
}

// The listers are scheduled differently on every run; the settings file that
// covers a module must not depend on it.
func TestScan_GradleEveryRun(t *testing.T) {
	t.Parallel()

	var (
		tree []string
		want []gradleFolder
	)

	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		near := name + "/x/settings.gradle"
		deep := name + "/x/y/z/lib"
		shallow := name + "/lib"

		tree = append(tree, near, deep+"/src/", deep+"/build/", shallow+"/src/", shallow+"/build/")
		want = append(want,
			withoutBuildFile(shallow, "settings.gradle"),
			withoutBuildFile(deep, near))
	}

	root := gradleTree(t, append(tree, "settings.gradle")...)
	options := scanner.Options{Mappings: builtInMappings(t)}

	for range 10 {
		require.Equal(t, want, gradleScan(t, root, options))
	}
}

func builtInMappings(t *testing.T) []mapping.Mapping {
	t.Helper()

	mappings, err := mapping.BuiltIn()
	require.NoError(t, err)

	return mappings
}

// gradleTree creates the entries in a new folder and returns its real path.
// Names use "/", and a name ending in "/" is a folder; any other is a file.
func gradleTree(t *testing.T, entries ...string) string {
	t.Helper()

	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	for _, entry := range entries {
		target := filepath.Join(root, filepath.FromSlash(entry))

		if strings.HasSuffix(entry, "/") {
			require.NoError(t, os.MkdirAll(target, 0o750))

			continue
		}

		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o750))
		require.NoError(t, os.WriteFile(target, []byte("content"), 0o600))
	}

	return root
}

// gradleLink creates a symbolic link at name that points to target, both below
// root.
func gradleLink(t *testing.T, root, target, name string) {
	t.Helper()

	err := os.Symlink(filepath.Join(root, filepath.FromSlash(target)), filepath.Join(root, filepath.FromSlash(name)))
	if err != nil && runtime.GOOS == "windows" {
		t.Skipf("symbolic links are not available: %v", err)
	}

	require.NoError(t, err)
}

// accept is a Checker that accepts every folder.
type accept struct{}

func (accept) Check(context.Context, scanner.Folder) (scanner.Verdict, error) {
	return scanner.Verdict{Status: scanner.StatusEligible}, nil
}

// gradleScan scans root, accepting every folder, and shortens what it found.
func gradleScan(t *testing.T, root string, options scanner.Options) []gradleFolder {
	t.Helper()

	options.Checker = accept{}

	result, err := scanner.Scan(t.Context(), root, options)
	require.NoError(t, err)
	assert.Empty(t, result.Problems)

	relative := func(target string) string {
		rel, err := filepath.Rel(root, target)
		require.NoError(t, err)

		return filepath.ToSlash(rel)
	}

	var found []gradleFolder
	for _, f := range result.Folders {
		found = append(found, gradleFolder{
			path:        relative(f.Path),
			module:      relative(f.Module),
			evidence:    relative(f.Evidence),
			types:       strings.Join(f.Types, "+"),
			requiresGit: f.RequiresGit,
			dependency:  f.Kind == scanner.KindDependency,
		})
	}

	return found
}
