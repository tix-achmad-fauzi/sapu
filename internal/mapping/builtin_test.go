package mapping_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

// builtInTable repeats the table in docs/PRD.md, with the type names from
// docs/v1/TECH.md, so that an accidental change to builtin.yaml fails.
var builtInTable = []mapping.Mapping{
	entry("maven", list("pom.xml"), list("target"), list(), false),
	entry("gradle", list("build.gradle", "build.gradle.kts"), list("build"), list(), false),
	entry("rust", list("Cargo.toml"), list("target"), list(), false),
	entry("dotnet", list("*.csproj", "*.fsproj"), list("bin", "obj"), list(), false),
	entry("zig", list("build.zig"), list("zig-out", ".zig-cache", "zig-cache"), list("zig-pkg"), false),
	entry("nextjs", list("next.config.*"), list(".next", "out"), list(), false),
	entry("nuxt", list("nuxt.config.*"), list(".nuxt", ".output"), list(), false),
	entry("vite", list("vite.config.*"), list("dist"), list(), false),
	entry("angular", list("angular.json"), list("dist"), list(), false),
	entry("laravel", list("artisan"), list("public/build"), list(), false),
	entry("flutter", list("pubspec.yaml"), list("build"), list(), false),
	entry("python", list("pyproject.toml", "setup.py"), list("build", "dist"), list(".venv", "venv"), false),
	entry("node", list("package.json"), list(), list("node_modules"), false),
	entry("php", list("composer.json"), list(), list("vendor"), false),
	entry("go", list("go.mod"), list("bin", "dist"), list("vendor"), true),
	entry("cmake", list("CMakeLists.txt"), list("build", "cmake-build-*"), list(), true),
	entry("meson", list("meson.build"), list("build", "builddir"), list(), true),
	entry("make", list("Makefile"), list("build", "obj"), list(), true),
	entry("vcpkg", list("vcpkg.json"), list(), list("vcpkg_installed"), false),
	entry("odin", list("ols.json", "*.odin"), list("build", "bin"), list(), true),
}

func list(items ...string) []string {
	return append([]string{}, items...)
}

func entry(name string, markers, outputs, dependencies []string, requireGit bool) mapping.Mapping {
	return mapping.Mapping{
		Name:         name,
		Markers:      markers,
		Outputs:      outputs,
		Dependencies: dependencies,
		RequireGit:   requireGit,
		Source:       mapping.SourceBuiltIn,
	}
}

func TestBuiltIn(t *testing.T) {
	t.Parallel()

	got, err := mapping.BuiltIn()
	require.NoError(t, err)
	require.Len(t, got, len(builtInTable))

	for i, want := range builtInTable {
		t.Run(want.Name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, want, got[i])
		})
	}
}

func TestBuiltIn_returnsFreshResult(t *testing.T) {
	t.Parallel()

	first, err := mapping.BuiltIn()
	require.NoError(t, err)

	first[0].Name = "changed"
	first[0].Markers[0] = "changed"
	first[0].Outputs[0] = "changed"

	second, err := mapping.BuiltIn()
	require.NoError(t, err)

	assert.Equal(t, builtInTable[0], second[0])
}

// A missing require_git would decode as false without anyone having decided it.
func TestEmbeddedYAML_statesRequireGit(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("builtin.yaml")
	require.NoError(t, err)

	var file struct {
		Mappings []map[string]any `yaml:"mappings"`
	}

	require.NoError(t, yaml.Unmarshal(data, &file))
	require.Len(t, file.Mappings, len(builtInTable))

	for _, m := range file.Mappings {
		assert.Contains(t, m, "require_git", "entry %v", m["name"])
	}
}
