package mapping_test

import (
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
