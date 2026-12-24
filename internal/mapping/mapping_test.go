package mapping_test

import (
	"path"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

func TestParse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data string
		want []mapping.Mapping
	}{
		{
			name: "every field",
			data: `
mappings:
  - name: odin
    markers: ["ols.json", "*.odin"]
    outputs: ["out", "public/build"]
    dependencies: ["deps"]
    require_git: true
`,
			want: []mapping.Mapping{{
				Name:         "odin",
				Markers:      []string{"ols.json", "*.odin"},
				Outputs:      []string{"out", "public/build"},
				Dependencies: []string{"deps"},
				RequireGit:   true,
			}},
		},
		{
			name: "entries keep their order",
			data: `
mappings:
  - name: maven
    markers: ["pom.xml"]
    outputs: ["target"]
  - name: node
    markers: ["package.json"]
    dependencies: ["node_modules"]
`,
			want: []mapping.Mapping{
				{Name: "maven", Markers: []string{"pom.xml"}, Outputs: []string{"target"}},
				{Name: "node", Markers: []string{"package.json"}, Dependencies: []string{"node_modules"}},
			},
		},
		{name: "empty input", data: ""},
		{name: "comment only", data: "# nothing here\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := mapping.Parse([]byte(tt.data))

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestParse_errors(t *testing.T) {
	t.Parallel()

	const decodeFailed = "decoding mappings"

	tests := []struct {
		name string
		data string
		want []string
	}{
		{
			name: "not YAML",
			data: "mappings: [",
			want: []string{decodeFailed},
		},
		{
			name: "wrong type",
			data: "mappings: maven",
			want: []string{decodeFailed},
		},
		{
			name: "unknown top-level field",
			data: "mapping: []",
			want: []string{decodeFailed, "field mapping not found"},
		},
		{
			name: "misspelt entry field",
			data: `
mappings:
  - name: odin
    markers: ["*.odin"]
    outputs: ["out"]
    require_gti: true
`,
			want: []string{decodeFailed, "field require_gti not found"},
		},
		{
			name: "invalid second entry is named",
			data: `
mappings:
  - name: maven
    markers: ["pom.xml"]
    outputs: ["target"]
  - name: odin
    outputs: ["out"]
`,
			want: []string{"entry 2", `mapping "odin"`, "no markers"},
		},
		{
			name: "entry without a name is numbered",
			data: `
mappings:
  - markers: ["pom.xml"]
    outputs: ["target"]
`,
			want: []string{"entry 1", "no name"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := mapping.Parse([]byte(tt.data))

			require.Error(t, err)
			assert.Nil(t, got)

			for _, want := range tt.want {
				assert.ErrorContains(t, err, want)
			}
		})
	}
}

func TestParse_badPatternKeepsCause(t *testing.T) {
	t.Parallel()

	_, err := mapping.Parse([]byte(`
mappings:
  - name: broken
    markers: ["["]
    outputs: ["out"]
`))

	require.ErrorIs(t, err, path.ErrBadPattern)
}
