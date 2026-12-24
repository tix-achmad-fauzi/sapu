package scanner

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeFile creates the file name, written with "/", below root.
func writeFile(t *testing.T, root, name, content string) {
	t.Helper()

	target := filepath.Join(root, filepath.FromSlash(name))

	require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o750))
	require.NoError(t, os.WriteFile(target, []byte(content), 0o600))
}

// listed is isRoot on the folder's own listing.
func listed(t *testing.T, dir string) bool {
	t.Helper()

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)

	return isRoot(dir, entries)
}

const (
	aggregator     = `<project><modules><module>core</module></modules></project>`
	cargoWorkspace = "[workspace]\nmembers = [\"core\"]\n"
	nodeWorkspaces = `{"name": "shop", "workspaces": ["packages/*"]}`
)

// sized pads content, which ends inside a comment or a string, to size bytes.
func sized(size int, head, tail string) string {
	return head + strings.Repeat("x", size-len(head)-len(tail)) + tail
}

func TestIsRoot(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		file    string
		content string
		want    bool
	}{
		{name: "maven modules", file: "pom.xml", content: aggregator, want: true},
		{name: "maven subprojects", file: "pom.xml", content: `<project><subprojects><subproject>a</subproject></subprojects></project>`, want: true},
		{name: "maven empty modules", file: "pom.xml", content: `<project><modules/></project>`, want: true},
		{
			name:    "maven modules in a later profile",
			file:    "pom.xml",
			content: `<project><profiles><profile><id>a</id></profile><profile><modules/></profile></profiles></project>`,
			want:    true,
		},
		{
			name:    "maven subprojects in a profile",
			file:    "pom.xml",
			content: `<project><profiles><profile><subprojects/></profile></profiles></project>`,
			want:    true,
		},
		{
			name: "maven with a namespace and a byte order mark",
			file: "pom.xml",
			content: "\ufeff<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n" +
				`<project xmlns="http://maven.apache.org/POM/4.0.0"><modules/></project>`,
			want: true,
		},
		{name: "maven single module", file: "pom.xml", content: `<project><artifactId>core</artifactId></project>`},
		{
			name:    "maven modules elsewhere",
			file:    "pom.xml",
			content: `<project><build><plugins><plugin><configuration><modules/></configuration></plugin></plugins></build></project>`,
		},
		{name: "maven modules commented out", file: "pom.xml", content: `<project><!-- <modules/> --></project>`},
		{name: "maven other document", file: "pom.xml", content: `<settings><modules/></settings>`},
		{name: "maven cut short", file: "pom.xml", content: `<project><modules><module>core</module></modules>`},
		{name: "maven not XML", file: "pom.xml", content: "modules"},
		{name: "maven empty file", file: "pom.xml"},

		{name: "gradle settings", file: "settings.gradle", want: true},
		{name: "gradle Kotlin settings", file: "settings.gradle.kts", want: true},
		{name: "gradle settings are not parsed", file: "settings.gradle", content: "\x00{", want: true},
		{name: "gradle build file only", file: "build.gradle"},

		{name: "rust workspace", file: "Cargo.toml", content: cargoWorkspace, want: true},
		{name: "rust workspace after a package", file: "Cargo.toml", content: "[package]\nname = \"a\"\n\n[workspace]", want: true},
		{name: "rust workspace subtable", file: "Cargo.toml", content: "[workspace.dependencies]\n", want: true},
		{name: "rust spaces, comment and CRLF", file: "Cargo.toml", content: "  [ workspace ]  # members\r\n", want: true},
		{name: "rust byte order mark", file: "Cargo.toml", content: "\ufeff[workspace]\r\n", want: true},
		{name: "rust package only", file: "Cargo.toml", content: "[package]\nworkspace = \"..\"\n"},
		{name: "rust workspace in a comment", file: "Cargo.toml", content: "# [workspace]\n"},
		{name: "rust similar table", file: "Cargo.toml", content: "[workspaces]\n[package.metadata.workspace]\n"},
		{name: "rust header not closed", file: "Cargo.toml", content: "[workspace"},
		{name: "rust text after the header", file: "Cargo.toml", content: "[workspace] members\n"},

		{name: "node workspaces", file: "package.json", content: nodeWorkspaces, want: true},
		{name: "node workspaces object", file: "package.json", content: `{"workspaces": {"packages": []}}`, want: true},
		{name: "node workspaces null", file: "package.json", content: `{"workspaces": null}`, want: true},
		{name: "node byte order mark", file: "package.json", content: "\ufeff" + nodeWorkspaces, want: true},
		{name: "node pnpm workspace", file: "pnpm-workspace.yaml", want: true},
		{name: "node package only", file: "package.json", content: `{"name": "web"}`},
		{name: "node key in another case", file: "package.json", content: `{"Workspaces": []}`},
		{name: "node key below the top", file: "package.json", content: `{"config": {"workspaces": []}}`},
		{name: "node cut short", file: "package.json", content: `{"workspaces": [`},
		{name: "node not an object", file: "package.json", content: `["workspaces"]`},
		{name: "node null", file: "package.json", content: `null`},

		{name: "dotnet solution", file: "Shop.sln", want: true},
		{name: "dotnet XML solution", file: "Shop.slnx", want: true},
		{name: "dotnet project only", file: "Shop.csproj", content: aggregator},

		{name: "go workspace", file: "go.work", want: true},
		{name: "go module only", file: "go.mod", content: "module shop\n"},

		{name: "file name case differs", file: "Pom.xml", content: aggregator},
		{name: "other file with the content", file: "parent.xml", content: aggregator},

		{
			name:    "as large as allowed",
			file:    "pom.xml",
			content: sized(maxBuildFile, "<project><modules/><!--", "--></project>"),
			want:    true,
		},
		{
			name:    "too large",
			file:    "pom.xml",
			content: sized(maxBuildFile+1, "<project><modules/><!--", "--></project>"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			writeFile(t, root, tt.file, tt.content)

			assert.Equal(t, tt.want, listed(t, root))
		})
	}
}

// rootCases is one file of each kind that declares a multi-module build.
var rootCases = []struct{ file, content string }{
	{file: "pom.xml", content: aggregator},
	{file: "Cargo.toml", content: cargoWorkspace},
	{file: "package.json", content: nodeWorkspaces},
	{file: "settings.gradle"},
	{file: "settings.gradle.kts"},
	{file: "pnpm-workspace.yaml"},
	{file: "Shop.sln"},
	{file: "Shop.slnx"},
	{file: "go.work"},
}

func TestIsRoot_notARegularFile(t *testing.T) {
	t.Parallel()

	for _, tt := range rootCases {
		t.Run("a link named "+tt.file, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			writeFile(t, root, "real/"+tt.file, tt.content)
			link(t, root, filepath.Join("real", tt.file), tt.file)

			assert.False(t, listed(t, root))
		})

		t.Run("a folder named "+tt.file, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			makeTree(t, root, tt.file+"/")

			assert.False(t, listed(t, root))
		})
	}
}

func TestIsRoot_severalFiles(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{
			name:  "a damaged file does not hide another",
			files: map[string]string{"Cargo.toml": "[package]", "package.json": "{", "pom.xml": aggregator},
			want:  true,
		},
		{
			name:  "none declares anything",
			files: map[string]string{"Cargo.toml": "[package]", "package.json": "{}", "pom.xml": "<project/>"},
		},
		{name: "no files"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			for name, content := range tt.files {
				writeFile(t, root, name, content)
			}

			assert.Equal(t, tt.want, listed(t, root))
		})
	}
}

func TestIsRoot_unreadable(t *testing.T) {
	t.Parallel()

	t.Run("no permission", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("file permissions are not enforced")
		}

		root := t.TempDir()
		writeFile(t, root, "pom.xml", aggregator)
		require.NoError(t, os.Chmod(filepath.Join(root, "pom.xml"), 0))

		assert.False(t, listed(t, root))
	})

	t.Run("gone since it was listed", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeFile(t, root, "pom.xml", aggregator)

		entries, err := os.ReadDir(root)
		require.NoError(t, err)
		require.NoError(t, os.Remove(filepath.Join(root, "pom.xml")))

		assert.False(t, isRoot(root, entries))
	})
}

func TestReadBuildFile(t *testing.T) {
	t.Parallel()

	t.Run("missing file", func(t *testing.T) {
		t.Parallel()

		data, err := readBuildFile(filepath.Join(t.TempDir(), "pom.xml"))

		require.ErrorIs(t, err, fs.ErrNotExist)
		assert.Nil(t, data)
	})

	// A folder can be opened but not read.
	t.Run("not readable", func(t *testing.T) {
		t.Parallel()

		data, err := readBuildFile(t.TempDir())

		require.Error(t, err)
		assert.Nil(t, data)
	})

	t.Run("too large", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeFile(t, root, "pom.xml", strings.Repeat("x", maxBuildFile+1))

		data, err := readBuildFile(filepath.Join(root, "pom.xml"))

		require.ErrorContains(t, err, "too large")
		assert.Nil(t, data)
	})
}
