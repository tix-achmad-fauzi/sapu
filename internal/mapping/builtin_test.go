package mapping_test

import (
	"os"
	"slices"
	"strings"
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

// The README shows the built-in mappings as a table, which must not drift from
// builtin.yaml.
func TestBuiltIn_README(t *testing.T) {
	t.Parallel()

	want, err := mapping.BuiltIn()
	require.NoError(t, err)

	readme, err := os.ReadFile("../../README.md")
	require.NoError(t, err)

	assert.Equal(t, want, readmeTable(t, string(readme)))
}

// readmeTable returns the rows of the README's mapping table as mappings. It
// fails on a cell that it can't read, so that nothing is passed over.
func readmeTable(t *testing.T, readme string) []mapping.Mapping {
	t.Helper()

	const header = "| Type | Marker files (any of) | Build output | Dependencies | Outside Git |"

	lines := strings.Split(readme, "\n")
	// Trimmed, as a Windows checkout ends lines with "\r\n".
	at := slices.IndexFunc(lines, func(line string) bool { return strings.TrimSpace(line) == header })
	require.GreaterOrEqual(t, at, 0, "no mapping table in the README")
	require.Greater(t, len(lines), at+1)

	var mappings []mapping.Mapping

	// The line after the header only separates it from the rows.
	for _, line := range lines[at+2:] {
		row, found := strings.CutPrefix(strings.TrimSpace(line), "|")
		if !found {
			break
		}

		cells := strings.Split(strings.TrimSuffix(row, "|"), "|")
		require.Len(t, cells, 5, line)

		name := codeSpans(t, cells[0])
		require.Len(t, name, 1, line)

		outside := strings.TrimSpace(cells[4])
		require.Contains(t, []string{"Allowed", "Skipped"}, outside, line)

		mappings = append(mappings, entry(name[0],
			codeSpans(t, cells[1]), codeSpans(t, cells[2]), codeSpans(t, cells[3]), outside == "Skipped"))
	}

	return mappings
}

// codeSpans returns the items of a cell, each written as `item` and separated by
// commas. "–" means none.
func codeSpans(t *testing.T, cell string) []string {
	t.Helper()

	cell = strings.TrimSpace(cell)
	if cell == "–" {
		return list()
	}

	var items []string

	for item := range strings.SplitSeq(cell, ", ") {
		text, ok := strings.CutPrefix(item, "`")
		require.True(t, ok, "not a code span: %q", item)

		text, ok = strings.CutSuffix(text, "`")
		require.True(t, ok, "not a code span: %q", item)

		items = append(items, text)
	}

	return items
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
