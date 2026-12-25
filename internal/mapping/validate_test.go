package mapping_test

import (
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

func TestMapping_Validate(t *testing.T) {
	t.Parallel()

	valid := func() mapping.Mapping {
		return mapping.Mapping{Name: "maven", Markers: []string{"pom.xml"}, Outputs: []string{"target"}}
	}

	tests := []struct {
		name    string
		change  func(*mapping.Mapping)
		wantErr string
	}{
		{name: "valid", change: func(*mapping.Mapping) {}},
		{
			name: "valid with dependencies only",
			change: func(m *mapping.Mapping) {
				m.Outputs = nil
				m.Dependencies = []string{"node_modules"}
			},
		},
		{
			name: "valid patterns, hidden and nested folders",
			change: func(m *mapping.Mapping) {
				m.Markers = []string{"next.config.*", "*.csproj"}
				m.Outputs = []string{".next", "public/build", "cmake-build-*"}
			},
		},
		{
			name:    "missing name",
			change:  func(m *mapping.Mapping) { m.Name = "" },
			wantErr: "mapping has no name",
		},
		{
			name:    "blank name",
			change:  func(m *mapping.Mapping) { m.Name = "  " },
			wantErr: "mapping has no name",
		},
		{
			name:    "missing marker",
			change:  func(m *mapping.Mapping) { m.Markers = nil },
			wantErr: `mapping "maven": no markers`,
		},
		{
			name:    "empty marker",
			change:  func(m *mapping.Mapping) { m.Markers = []string{"pom.xml", ""} },
			wantErr: `marker "": is empty`,
		},
		{
			name:    "marker with a slash",
			change:  func(m *mapping.Mapping) { m.Markers = []string{"sub/pom.xml"} },
			wantErr: "must be a file name",
		},
		{
			name:    "marker with a backslash",
			change:  func(m *mapping.Mapping) { m.Markers = []string{`sub\pom.xml`} },
			wantErr: "must be a file name",
		},
		{
			name:    "bad marker pattern",
			change:  func(m *mapping.Mapping) { m.Markers = []string{"["} },
			wantErr: "invalid pattern",
		},
		{
			name:    "no folders at all",
			change:  func(m *mapping.Mapping) { m.Outputs = nil },
			wantErr: "no output or dependency folders",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := valid()
			tt.change(&m)

			err := m.Validate()

			if tt.wantErr == "" {
				require.NoError(t, err)

				return
			}

			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestMapping_Validate_folders(t *testing.T) {
	t.Parallel()

	const (
		absolute  = "is absolute"
		parent    = `contains ".."`
		emptyPart = `empty or "." part`
		gitFolder = `can match ".git"`
	)

	tests := []struct {
		name    string
		folder  string
		wantErr string
	}{
		{name: "empty", folder: "", wantErr: "is empty"},
		{name: "absolute", folder: "/tmp", wantErr: absolute},
		{name: "drive letter", folder: "C:/temp", wantErr: absolute},
		{name: "backslash", folder: `public\build`, wantErr: `must use "/"`},
		{name: "dot", folder: ".", wantErr: emptyPart},
		{name: "dot with a slash", folder: "./", wantErr: emptyPart},
		{name: "dot part inside", folder: "public/./build", wantErr: emptyPart},
		{name: "trailing slash", folder: "target/", wantErr: emptyPart},
		{name: "parent", folder: "..", wantErr: parent},
		{name: "parent part inside", folder: "target/../..", wantErr: parent},
		{name: "two dots inside a name", folder: "out..old", wantErr: parent},
		{name: "bad pattern", folder: "build[", wantErr: "invalid pattern"},
		{name: "git folder", folder: ".git", wantErr: gitFolder},
		{name: "git folder in upper case", folder: ".GIT", wantErr: gitFolder},
		{name: "star matches the git folder", folder: "*", wantErr: gitFolder},
		{name: "wildcards match the git folder", folder: "?*", wantErr: gitFolder},
		{name: "prefix pattern matches the git folder", folder: ".g*", wantErr: gitFolder},
		{name: "git folder as an inner part", folder: "vendor/.git/hooks", wantErr: gitFolder},
		// Lowercasing the pattern would turn "not G" into "not g".
		{name: "class that only matches as written", folder: ".[^G]it", wantErr: gitFolder},
		{name: "class that only matches lowercased", folder: ".[G]it", wantErr: gitFolder},
		{name: "not UTF-8 in a class", folder: "[\xc5]0", wantErr: "invalid pattern"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			output := mapping.Mapping{Name: "x", Markers: []string{"m"}, Outputs: []string{tt.folder}}
			dependency := mapping.Mapping{Name: "x", Markers: []string{"m"}, Dependencies: []string{tt.folder}}

			err := output.Validate()
			require.ErrorContains(t, err, "output folder")
			require.ErrorContains(t, err, tt.wantErr)

			err = dependency.Validate()
			require.ErrorContains(t, err, "dependency folder")
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestMapping_Validate_names(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value string
		ok    bool
	}{
		{name: "every kind of character", value: "az09-_", ok: true},
		{name: "upper case", value: "Maven"},
		{name: "space", value: "my stack"},
		{name: "comma", value: "a,b"},
		{name: "dot", value: "a.b"},
		{name: "not ASCII", value: "café"},
		{name: "full-width digit", value: "１"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := mapping.Mapping{Name: tt.value, Markers: []string{"m"}, Outputs: []string{"o"}}.Validate()

			if tt.ok {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, "name may only have")
		})
	}
}

func TestMapping_Validate_wildcards(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		pattern string
		refused bool
	}{
		{name: "star", pattern: "*", refused: true},
		{name: "stars", pattern: "**", refused: true},
		{name: "one character", pattern: "?", refused: true},
		{name: "any length from five", pattern: "?????*", refused: true},
		{name: "class", pattern: "[a-z]", refused: true},
		{name: "a class that looks negated", pattern: "[!x]", refused: true},
		{name: "negated class", pattern: "[^x]", refused: true},
		{name: "stars and dots", pattern: "*.*", refused: true},
		{name: "a literal before", pattern: "a*"},
		{name: "a literal after", pattern: "*.csproj"},
		{name: "a literal between classes", pattern: "[0-9]x[0-9]"},
		{name: "a literal bracket", pattern: "a]"},
		{name: "no wildcard at all", pattern: "..."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			marker := mapping.Mapping{Name: "x", Markers: []string{tt.pattern}, Outputs: []string{"o"}}.Validate()

			if tt.refused {
				require.ErrorContains(t, marker, "made only of wildcards")

				return
			}

			require.NoError(t, marker)
		})
	}
}

// A part of wildcards only is refused wherever it is in the folder.
func TestMapping_Validate_wildcardSegments(t *testing.T) {
	t.Parallel()

	for _, folder := range []string{"?", "[ab]", "a/?", "a/[^x]", "??/b", "a/?????*/b"} {
		t.Run(folder, func(t *testing.T) {
			t.Parallel()

			err := mapping.Mapping{Name: "x", Markers: []string{"m"}, Outputs: []string{folder}}.Validate()

			require.ErrorContains(t, err, "has a part made only of wildcards")
		})
	}
}

// Windows reads these names as devices, whatever the folder.
func TestMapping_Validate_reservedName(t *testing.T) {
	t.Parallel()

	for _, folder := range []string{"NUL", "a/con"} {
		t.Run(folder, func(t *testing.T) {
			t.Parallel()

			err := mapping.Mapping{Name: "x", Markers: []string{"m"}, Outputs: []string{folder}}.Validate()

			if runtime.GOOS != "windows" {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, "is not a path below the module folder")
		})
	}
}

// Whatever Validate accepts as a folder stays below the module folder and names
// no Git data.
func FuzzValidateFolder(f *testing.F) {
	for _, seed := range []string{
		"", ".", "./", "..", "a/../b", "../a", "/tmp", `C:\x`, "C:x", `a\b`, "a//b", "a/", "out",
		"public/build", ".next", "cmake-build-*", ".git", ".GIT", "a/.git", "*", "?", "*/*", "a/*", "[!x]",
		"[.]git", "a[/]b", "a:b", "NUL", ".[^G]it", "[\xc5]0",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, folder string) {
		m := mapping.Mapping{Name: "x", Markers: []string{"m"}, Outputs: []string{folder}}
		if m.Validate() != nil {
			return
		}

		local := filepath.FromSlash(folder)
		require.True(t, filepath.IsLocal(local), "not local")
		require.NotContains(t, folder, `\`)
		require.NotContains(t, folder, ":")

		base := filepath.Join(string(filepath.Separator), "module")
		below, err := filepath.Rel(base, filepath.Join(base, local))
		require.NoError(t, err)
		require.NotEqual(t, ".", below, "names the module folder")
		require.True(t, filepath.IsLocal(below), "leaves the module folder")

		for segment := range strings.SplitSeq(folder, "/") {
			require.NotContains(t, []string{"", ".", ".."}, segment)
			require.False(t, strings.EqualFold(segment, ".git"), "Git folder")

			matched, err := path.Match(segment, ".git")
			require.NoError(t, err)
			require.False(t, matched, "matches the Git folder")

			// A name that nothing in the mapping spells out.
			matched, err = path.Match(segment, "~")
			require.NoError(t, err)
			require.True(t, !matched || strings.ContainsRune(segment, '~'), "matches any name")
		}
	})
}
