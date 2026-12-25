package cmd

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

// mappingsConfig returns a configuration folder whose user file holds data.
func mappingsConfig(t *testing.T, data string) string {
	t.Helper()

	dir := t.TempDir()
	path := mapping.UserFile(dir)

	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))

	return dir
}

// runMappingsCmd runs "mappings" with dir as the configuration folder, writing
// its output to out.
func runMappingsCmd(out io.Writer, dir func() (string, error), args ...string) error {
	command := newMappingsCmd(dir)
	// The slice must not be nil: cobra reads os.Args when it is.
	command.SetArgs(append([]string{}, args...))
	command.SetOut(out)
	command.SetErr(io.Discard)
	command.SilenceUsage = true

	return command.Execute()
}

func inFolder(dir string) func() (string, error) {
	return func() (string, error) { return dir, nil }
}

func TestMappings(t *testing.T) {
	t.Parallel()

	dir := mappingsConfig(t, `
mappings:
  - name: vite
    markers: ["vite.config.*"]
    outputs: ["out"]
  - name: mystack
    markers: ["mystack.json"]
    outputs: ["public/build"]
    dependencies: ["deps"]
    require_git: false
  - name: python
    enabled: false
`)

	var out strings.Builder

	require.NoError(t, runMappingsCmd(&out, inFolder(dir)))

	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	rows := map[string][]string{}

	var names []string

	for _, line := range lines[1 : len(lines)-2] {
		cells := strings.Fields(line)
		rows[cells[0]] = cells[1:]
		names = append(names, cells[0])
	}

	builtIn, err := mapping.BuiltIn()
	require.NoError(t, err)

	want := make([]string, 0, len(builtIn))
	for _, m := range builtIn {
		want = append(want, m.Name)
	}

	// The replaced one keeps its place, the new one is last.
	want = append(slices.DeleteFunc(want, func(name string) bool { return name == "python" }), "mystack")

	assert.Equal(t, want, names)
	assert.Equal(t, []string{"user", "vite.config.*", "out", "-", "yes"}, rows["vite"])
	assert.Equal(t, []string{"user", "mystack.json", "public/build", "deps", "no"}, rows["mystack"])
	assert.Equal(t, []string{"built-in", "pom.xml", "target", "-", "no"}, rows["maven"])
	assert.Equal(t, "User mappings file: "+mapping.UserFile(dir), lines[len(lines)-1])
}

// decodeMappings requires out to hold exactly one JSON document, with no list
// written as null.
func decodeMappings(t *testing.T, out string) (userFile string, mappings []map[string]any) {
	t.Helper()

	decoder := json.NewDecoder(strings.NewReader(out))
	decoder.DisallowUnknownFields()

	var document struct {
		SchemaVersion int              `json:"schema_version"`
		UserFile      string           `json:"user_file"`
		Mappings      []map[string]any `json:"mappings"`
	}

	require.NoError(t, decoder.Decode(&document), out)
	require.ErrorIs(t, decoder.Decode(new(any)), io.EOF, out)
	assert.Equal(t, 1, document.SchemaVersion)
	assert.NotContains(t, out, "null")

	return document.UserFile, document.Mappings
}

func TestMappings_json(t *testing.T) {
	t.Parallel()

	builtIn, err := mapping.BuiltIn()
	require.NoError(t, err)

	var allOff strings.Builder

	allOff.WriteString("mappings:\n")

	for _, m := range builtIn {
		allOff.WriteString("  - {name: " + m.Name + ", enabled: false}\n")
	}

	tests := []struct {
		name string
		data string
		// want is the source of each mapping named.
		want  map[string]string
		count int
	}{
		{
			name: "replaced, added and disabled",
			data: "mappings:\n" +
				"  - {name: vite, markers: [v.json], outputs: [out]}\n" +
				"  - {name: mystack, markers: [m.json], dependencies: [deps]}\n" +
				"  - {name: python, enabled: false}\n",
			want:  map[string]string{"vite": "user", "mystack": "user", "maven": "built-in"},
			count: len(builtIn),
		},
		{name: "everything off", data: allOff.String(), want: map[string]string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := mappingsConfig(t, tt.data)

			var out strings.Builder

			require.NoError(t, runMappingsCmd(&out, inFolder(dir), "--json"))

			userFile, mappings := decodeMappings(t, out.String())
			assert.Equal(t, mapping.UserFile(dir), userFile)
			assert.Len(t, mappings, tt.count)

			sources := map[string]string{}

			for _, m := range mappings {
				if name, _ := m["name"].(string); tt.want[name] != "" {
					sources[name], _ = m["source"].(string)
				}

				assert.NotEqual(t, "python", m["name"])
			}

			assert.Equal(t, tt.want, sources)
		})
	}
}

func TestMappings_noUserFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	var out strings.Builder

	require.NoError(t, runMappingsCmd(&out, inFolder(dir)))

	assert.Contains(t, out.String(), "built-in")
	assert.Contains(t, out.String(), "User mappings file: "+mapping.UserFile(dir)+"\n")
	assert.NoFileExists(t, mapping.UserFile(dir), "showing the mappings creates nothing")
}

func TestMappings_errors(t *testing.T) {
	t.Parallel()

	errNoFolder := errors.New("no home folder")

	tests := []struct {
		name string
		dir  func() (string, error)
		args []string
		want []string
	}{
		{
			name: "no configuration folder",
			dir:  func() (string, error) { return "", errNoFolder },
			want: []string{"finding the configuration folder", errNoFolder.Error()},
		},
		{
			name: "a user file that can't be used",
			dir:  inFolder(mappingsConfig(t, "mappings:\n  - {name: odin}\n")),
			want: []string{"mappings.yaml", `entry 1, mapping "odin", line 2: no markers`},
		},
		{
			name: "an argument",
			dir:  inFolder(t.TempDir()),
			args: []string{"odin"},
			want: []string{"unknown command"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// With --json too, an error leaves the output empty.
			for _, args := range [][]string{tt.args, append([]string{"--json"}, tt.args...)} {
				var out strings.Builder

				err := runMappingsCmd(&out, tt.dir, args...)

				for _, want := range tt.want {
					require.ErrorContains(t, err, want)
				}

				assert.Empty(t, out.String())
			}
		})
	}
}

func TestMappings_writeError(t *testing.T) {
	t.Parallel()

	reader, writer := io.Pipe()
	require.NoError(t, reader.Close())

	for _, args := range [][]string{nil, {"--json"}} {
		require.ErrorIs(t, runMappingsCmd(writer, inFolder(t.TempDir()), args...), io.ErrClosedPipe)
	}
}
