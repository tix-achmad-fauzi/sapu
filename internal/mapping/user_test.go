package mapping_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

// configWith returns a configuration folder whose user file holds data.
func configWith(t *testing.T, data string) string {
	t.Helper()

	dir := t.TempDir()
	path := mapping.UserFile(dir)

	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))

	return dir
}

// userMapping is what an entry of the user file becomes.
func userMapping(name string, markers, outputs, dependencies []string, requireGit bool) mapping.Mapping {
	return mapping.Mapping{
		Name: name, Markers: markers, Outputs: outputs, Dependencies: dependencies,
		RequireGit: requireGit, Source: mapping.SourceUser,
	}
}

// symlink creates a symbolic link, or skips where Windows doesn't allow it.
func symlink(t *testing.T, target, link string) {
	t.Helper()

	err := os.Symlink(target, link)
	if err != nil && runtime.GOOS == "windows" {
		t.Skipf("symbolic links are not available: %v", err)
	}

	require.NoError(t, err)
}

func TestUserFile(t *testing.T) {
	t.Parallel()

	assert.Equal(t, filepath.Join("config", "sapu", "mappings.yaml"), mapping.UserFile("config"))
}

// loadAdded loads a user file and returns what follows the built-in mappings,
// which must be untouched.
func loadAdded(t *testing.T, data string) []mapping.Mapping {
	t.Helper()

	got, err := mapping.Load(configWith(t, data))
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(got), len(builtInTable))
	require.Equal(t, builtInTable, got[:len(builtInTable)])

	return got[len(builtInTable):]
}

func TestLoad_entries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data string
		want []mapping.Mapping
	}{
		{name: "empty file", data: ""},
		{name: "comment only", data: "# nothing yet\n"},
		{name: "a null document", data: "---\n~\n"},
		{name: "no entries", data: "mappings:\n"},
		{name: "empty list", data: "mappings: []\n"},
		{
			name: "require_git and enabled default to true",
			data: "mappings:\n  - {name: odin-2, markers: [ols.json], outputs: [out]}\n",
			want: []mapping.Mapping{
				userMapping("odin-2", []string{"ols.json"}, []string{"out"}, nil, true),
			},
		},
		{
			name: "every field given",
			data: `
mappings:
  - name: my_stack
    markers: ["*.stack", "stack.json"]
    outputs: ["public/build", "cmake-build-*"]
    dependencies: ["deps"]
    require_git: false
    enabled: true
`,
			want: []mapping.Mapping{userMapping("my_stack", []string{"*.stack", "stack.json"},
				[]string{"public/build", "cmake-build-*"}, []string{"deps"}, false)},
		},
		{
			name: "null is not false",
			data: "mappings:\n  - {name: x, markers: [m], outputs: [o], require_git: , enabled: ~}\n",
			want: []mapping.Mapping{userMapping("x", []string{"m"}, []string{"o"}, nil, true)},
		},
		{
			name: "entries share values through anchors",
			data: `
mappings:
  - &first
    name: first
    markers: &markers [m]
    outputs: [o]
  - {<<: *first, name: second, markers: *markers}
`,
			want: []mapping.Mapping{
				userMapping("first", []string{"m"}, []string{"o"}, nil, true),
				userMapping("second", []string{"m"}, []string{"o"}, nil, true),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := loadAdded(t, tt.data)

			if tt.want == nil {
				assert.Empty(t, got)

				return
			}

			assert.Equal(t, tt.want, got)
		})
	}
}

// refusal is a user file that must be refused, and parts of the error.
type refusal struct {
	name string
	data string
	want []string
}

func testRefusals(t *testing.T, tests []refusal) {
	t.Helper()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := loadError(t, configWith(t, tt.data))

			for _, want := range tt.want {
				require.ErrorContains(t, err, want)
			}
		})
	}
}

// loadError loads a user file that must be refused, and checks that the error
// names the file.
func loadError(t *testing.T, dir string) error {
	t.Helper()

	got, err := mapping.Load(dir)

	require.Error(t, err)
	assert.Nil(t, got)
	require.ErrorContains(t, err, "loading user mappings from "+mapping.UserFile(dir)+": ")
	assert.NotContains(t, err.Error(), "\n")

	return err
}

// Every row of the table of refusals in docs/v5/TECH.md. An error names the
// entry and the line.
func TestLoad_refusedMappings(t *testing.T) {
	t.Parallel()

	const (
		wildcards = "made only of wildcards"
		separator = "must be a file name, not a path"
		badName   = `name may only have a-z, 0-9, "-" and "_"`
	)

	// entry is a user file with one entry, whose fields replace these.
	entry := func(fields string) string {
		return "mappings:\n  - {" + fields + "}\n"
	}
	output := func(folder string) string {
		return entry("name: x, markers: [m], outputs: ['" + folder + "']")
	}
	dependency := func(folder string) string {
		return entry("name: x, markers: [m], dependencies: ['" + folder + "']")
	}
	marker := func(pattern string) string {
		return entry("name: x, markers: ['" + pattern + "'], outputs: [o]")
	}
	// checked is how the error of the one entry starts.
	const checked = `entry 1, mapping "x", line 2: `

	testRefusals(t, []refusal{
		{name: "empty folder", data: output(""), want: []string{checked, "is empty"}},
		{name: "absolute folder", data: output("/tmp"), want: []string{checked, "is absolute"}},
		{name: "folder with a drive letter", data: output(`C:\x`), want: []string{checked, "is absolute"}},
		{name: "dot folder", data: output("."), want: []string{checked, `empty or "." part`}},
		{name: "dot folder with a slash", data: output("./"), want: []string{checked, `empty or "." part`}},
		{name: "parent folder", data: output(".."), want: []string{checked, `contains ".."`}},
		{name: "parent inside", data: output("a/../b"), want: []string{checked, `contains ".."`}},
		{name: "parent first", data: dependency("../a"), want: []string{checked, "dependency folder", `contains ".."`}},
		{name: "git folder", data: output(".git"), want: []string{checked, `can match ".git"`}},
		{name: "git as a segment", data: dependency("a/.git/b"), want: []string{checked, `can match ".git"`}},
		{name: "folder of one star", data: output("*"), want: []string{checked, `can match ".git"`}},
		{name: "folder of question marks", data: output("??"), want: []string{checked, wildcards}},
		{name: "folder of a class", data: dependency("a/[!x]"), want: []string{checked, wildcards}},
		{name: "folder with a backslash", data: output(`a\b`), want: []string{checked, `must use "/"`}},
		{name: "folder with a colon", data: output("a/b:c"), want: []string{checked, `contains ":"`}},
		{name: "marker of one star", data: marker("*"), want: []string{checked, "marker", wildcards}},
		{name: "marker of stars and a dot", data: marker("*.*"), want: []string{checked, wildcards}},
		{name: "marker with a slash", data: marker("a/b"), want: []string{checked, separator}},
		{name: "marker with a backslash", data: marker(`a\b`), want: []string{checked, separator}},
		{name: "invalid marker pattern", data: marker("["), want: []string{checked, "invalid pattern"}},
		{name: "invalid folder pattern", data: output("a["), want: []string{checked, "invalid pattern"}},
		{name: "empty marker", data: marker(""), want: []string{checked, `marker "": is empty`}},
		{
			name: "name in upper case", data: entry("name: Odin, markers: [m], outputs: [o]"),
			want: []string{`entry 1, mapping "Odin", line 2: `, badName},
		},
		{
			name: "name with a comma", data: entry("name: 'a,b', markers: [m], outputs: [o]"),
			want: []string{badName},
		},
		{
			name: "no markers", data: entry("name: x, outputs: [o]"),
			want: []string{checked, "no markers"},
		},
		{
			name: "no folders", data: entry("name: x, markers: [m], outputs: []"),
			want: []string{checked, "no output or dependency folders"},
		},
	})
}

// Every way that an entry or the file itself can be wrong.
func TestLoad_refusedEntries(t *testing.T) {
	t.Parallel()

	// entry is a user file with one entry of these fields.
	entry := func(fields string) string {
		return "mappings:\n  - {" + fields + "}\n"
	}

	testRefusals(t, []refusal{
		{
			name: "no name", data: entry("markers: [m], outputs: [o]"),
			want: []string{"entry 1, line 2: no name"},
		},
		{
			name: "blank name", data: entry("name: ' ', enabled: false"),
			want: []string{"entry 1", "no name"},
		},
		{
			name: "an entry that is an alias of another",
			data: "mappings:\n  - &x {name: python, enabled: false}\n  - *x\n",
			want: []string{`entry 2, mapping "python", line 3: entry 1 has the same name`},
		},
		{
			name: "an entry that is an alias of a list",
			data: "mappings:\n  - {name: a, markers: &l [m], outputs: [o]}\n  - *l\n",
			want: []string{"entry 2: line 3: not a set of fields"},
		},
		{
			name: "null is not a name",
			data: entry("name: null, markers: [m], outputs: [o]"),
			want: []string{"entry 1, line 2: no name"},
		},
		{
			name: "a null name with an unknown field",
			data: entry("name: ~, extra: 1"),
			want: []string{`entry 1: line 2: unknown field "extra"`},
		},
		{name: "empty entry", data: "mappings:\n  -\n", want: []string{"entry 1, line 2: no name"}},
		{
			name: "misspelt field",
			data: `
mappings:
  - name: odin
    markers: ["*.odin"]
    outputs: ["out"]
    require_gti: true
`,
			want: []string{`entry 1, mapping "odin": line 6: unknown field "require_gti"`},
		},
		{
			name: "the first unknown field by name",
			data: entry("name: x, zz: 1, aa: 2"),
			want: []string{`unknown field "aa"`},
		},
		{
			name: "source can't be set", data: entry("name: x, source: built-in"),
			want: []string{`unknown field "source"`},
		},
		{
			name: "require_git is not a boolean",
			data: entry("name: x, require_git: never"),
			want: []string{`entry 1, mapping "x": line 2: cannot unmarshal`, "into bool"},
		},
		{
			name: "markers are not a list",
			data: entry("name: x, markers: pom.xml"),
			want: []string{`entry 1, mapping "x": line 2: cannot unmarshal`},
		},
		{
			name: "name is not a string",
			data: entry("name: [x]"),
			want: []string{"entry 1: line 2: cannot unmarshal"},
		},
		{
			name: "name is an alias of a list",
			data: "mappings:\n  - {name: a, markers: &l [m], outputs: [o]}\n  - {name: *l, enabled: false}\n",
			// The line is where the value is written, at its anchor.
			want: []string{"entry 2: line 2: cannot unmarshal"},
		},
		{
			name: "field given twice",
			data: "mappings:\n  - name: x\n    name: y\n",
			want: []string{`entry 1: line 3: mapping key "name" already defined`},
		},
		{
			name: "entry is not a set of fields",
			data: "mappings:\n  - python\n",
			want: []string{"entry 1: line 2: not a set of fields"},
		},
		{
			name: "entry is a list",
			data: "mappings:\n  - [python]\n",
			want: []string{"entry 1: line 2: not a set of fields"},
		},
		{
			name: "field name is not a string",
			data: "mappings:\n  - {? [a] : b}\n",
			want: []string{"invalid map key"},
		},
		{
			name: "a later entry is named",
			data: "mappings:\n  - {name: a, markers: [m], outputs: [o]}\n\n  - {name: b}\n",
			want: []string{`entry 2, mapping "b", line 4: no markers`},
		},
	})
}

// Two entries of one name, and a name that turns nothing off.
func TestLoad_refusedNames(t *testing.T) {
	t.Parallel()

	testRefusals(t, []refusal{
		{
			name: "same name twice",
			data: `
mappings:
  - {name: x, markers: [m], outputs: [o]}
  - {name: x, enabled: false}
`,
			want: []string{`entry 2, mapping "x", line 4: entry 1 has the same name`},
		},
		{
			name: "same built-in name disabled twice",
			data: "mappings:\n  - {name: go, enabled: false}\n  - {name: go, enabled: false}\n",
			want: []string{`entry 2, mapping "go", line 3: entry 1 has the same name`},
		},
		{
			name: "disabled entry with an unknown name",
			data: "mappings:\n  - {name: pyhton, enabled: false}\n",
			want: []string{`entry 1, mapping "pyhton", line 2: no built-in mapping has this name`},
		},
	})
}

func TestLoad_refusedFiles(t *testing.T) {
	t.Parallel()

	testRefusals(t, []refusal{
		{name: "not YAML", data: "mappings: [", want: []string{"yaml:", "line 1"}},
		{name: "mappings is not a list", data: "mappings: maven", want: []string{"line 1: cannot unmarshal"}},
		{name: "unknown top-level field", data: "mapping: []", want: []string{"line 1: field mapping not found"}},
		{
			name: "second document",
			data: "mappings: []\n---\nmappings:\n  - {name: go, enabled: false}\n",
			want: []string{"more than one YAML document"},
		},
		{name: "second document is not YAML", data: "mappings: []\n---\n[", want: []string{"yaml:"}},
		{name: "anchor holding itself", data: "mappings:\n  - &a {name: *a}\n", want: []string{"contains itself"}},
		{name: "aliases that expand too far", data: aliasBomb(), want: []string{"excessive aliasing"}},
		{
			name: "larger than 1 MiB",
			data: "mappings: []\n#" + strings.Repeat("x", 1<<20),
			want: []string{"larger than 1 MiB"},
		},
	})
}

// aliasBomb is a small file whose entries repeat one long list many times over.
func aliasBomb() string {
	var data strings.Builder

	data.WriteString("mappings:\n  - {name: a, markers: &list [" + strings.Repeat("m,", 5000) + "m], outputs: [o]}\n")

	for i := range 5000 {
		fmt.Fprintf(&data, "  - {name: b%d, markers: *list, outputs: [o]}\n", i)
	}

	return data.String()
}

func TestLoad_largestFile(t *testing.T) {
	t.Parallel()

	const data = "mappings: []\n#"

	assert.Empty(t, loadAdded(t, data+strings.Repeat("x", 1<<20-len(data))))
}

func TestLoad_noFile(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		dir  func(t *testing.T) string
	}{
		{name: "no file", dir: func(t *testing.T) string { t.Helper(); return t.TempDir() }},
		{name: "no configuration folder", dir: func(t *testing.T) string {
			t.Helper()

			return filepath.Join(t.TempDir(), "missing")
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := mapping.Load(tt.dir(t))

			require.NoError(t, err)
			assert.Equal(t, builtInTable, got)
		})
	}
}

func TestLoad_link(t *testing.T) {
	t.Parallel()

	const data = "mappings:\n  - {name: x, markers: [m], outputs: [o]}\n"

	// linked returns a configuration folder whose user file is a link to target.
	linked := func(t *testing.T, target string) string {
		t.Helper()

		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Dir(mapping.UserFile(dir)), 0o750))
		symlink(t, target, mapping.UserFile(dir))

		return dir
	}

	t.Run("to a file", func(t *testing.T) {
		t.Parallel()

		dir := linked(t, mapping.UserFile(configWith(t, data)))

		got, err := mapping.Load(dir)

		require.NoError(t, err)
		assert.Len(t, got, len(builtInTable)+1)
	})

	// Falling back to the built-in mappings would turn disabled types on again.
	t.Run("to nothing", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, loadError(t, linked(t, filepath.Join(t.TempDir(), "gone"))), os.ErrNotExist)
	})

	t.Run("to itself", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Dir(mapping.UserFile(dir)), 0o750))
		symlink(t, mapping.UserFile(dir), mapping.UserFile(dir))

		require.Error(t, loadError(t, dir))
	})
}

// The folder of the user file may be absent, but what is there in its place must
// be a folder or lead to one.
func TestLoad_folder(t *testing.T) {
	t.Parallel()

	const data = "mappings:\n  - {name: x, markers: [m], outputs: [o]}\n"

	// sapu is the folder of the user file below dir.
	sapu := func(dir string) string {
		return filepath.Dir(mapping.UserFile(dir))
	}
	// linked returns a configuration folder whose sapu folder is a link to target.
	linked := func(t *testing.T, target string) string {
		t.Helper()

		dir := t.TempDir()
		symlink(t, target, sapu(dir))

		return dir
	}

	usable := []struct {
		name  string
		dir   func(t *testing.T) string
		added int
	}{
		{name: "empty", dir: func(t *testing.T) string {
			t.Helper()

			dir := t.TempDir()
			require.NoError(t, os.Mkdir(sapu(dir), 0o750))

			return dir
		}},
		{name: "a link to a folder with the file", added: 1, dir: func(t *testing.T) string {
			t.Helper()

			return linked(t, sapu(configWith(t, data)))
		}},
		{name: "a link to an empty folder", dir: func(t *testing.T) string {
			t.Helper()

			return linked(t, t.TempDir())
		}},
	}

	for _, tt := range usable {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := mapping.Load(tt.dir(t))

			require.NoError(t, err)
			assert.Len(t, got, len(builtInTable)+tt.added)
		})
	}

	// file returns a regular file that could pass for nothing else.
	file := func(t *testing.T) string {
		t.Helper()

		path := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(path, nil, 0o600))

		return path
	}

	t.Run("a file", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(sapu(dir), nil, 0o600))

		require.ErrorContains(t, loadError(t, dir), sapu(dir)+" is not a folder")
	})

	t.Run("a link to a file", func(t *testing.T) {
		t.Parallel()

		require.ErrorContains(t, loadError(t, linked(t, file(t))), "is not a folder")
	})

	// Falling back to the built-in mappings would turn disabled types on again.
	t.Run("a link to nothing", func(t *testing.T) {
		t.Parallel()

		dir := linked(t, filepath.Join(t.TempDir(), "gone"))

		require.ErrorIs(t, loadError(t, dir), os.ErrNotExist)
	})

	t.Run("a link to itself", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		symlink(t, sapu(dir), sapu(dir))

		require.Error(t, loadError(t, dir))
	})
}

func TestLoad_unreadable(t *testing.T) {
	t.Parallel()

	t.Run("a folder", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(mapping.UserFile(dir), 0o750))

		assert.ErrorContains(t, loadError(t, dir), "not a regular file")
	})

	t.Run("no permission", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("file permissions don't stop reading here")
		}

		dir := configWith(t, "mappings: []\n")
		require.NoError(t, os.Chmod(mapping.UserFile(dir), 0))

		require.ErrorIs(t, loadError(t, dir), os.ErrPermission)
	})
}
