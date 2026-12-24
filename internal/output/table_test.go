package output_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/output"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

const (
	buildHeading      = "BUILD OUTPUT"
	columns           = "TYPE      PATH"
	dependencyHeading = "DEPENDENCIES (kept unless you choose to delete them)"
)

// abs returns a made-up absolute path, written for the current platform.
func abs(parts ...string) string {
	return filepath.Join(append([]string{string(filepath.Separator)}, parts...)...)
}

func build(path string, types ...string) scanner.Folder {
	return scanner.Folder{Path: path, Types: types, Kind: scanner.KindBuild}
}

func dependency(path string, types ...string) scanner.Folder {
	return scanner.Folder{Path: path, Types: types, Kind: scanner.KindDependency}
}

func render(t *testing.T, folders []scanner.Folder, home string) string {
	t.Helper()

	var out strings.Builder

	require.NoError(t, output.Table(&out, folders, home))

	return out.String()
}

func TestTable(t *testing.T) {
	t.Parallel()

	home := abs("home", "ann")
	shop := func(parts ...string) string {
		return abs(append([]string{"srv", "shop"}, parts...)...)
	}

	tests := []struct {
		name    string
		folders []scanner.Folder
		want    []string
	}{
		{
			name: "nothing found",
			want: []string{"No build output or dependency folders found."},
		},
		{
			name: "both groups, sorted by path, first type only",
			folders: []scanner.Folder{
				dependency(shop("vendor"), "php", "go"),
				build(shop("web", "dist"), "vite"),
				dependency(shop("node_modules"), "node"),
				build(shop("target"), "maven"),
			},
			want: []string{
				buildHeading,
				columns,
				"maven     " + shop("target"),
				"vite      " + shop("web", "dist"),
				"",
				dependencyHeading,
				columns,
				"node      " + shop("node_modules"),
				"php       " + shop("vendor"),
			},
		},
		{
			name:    "build output only",
			folders: []scanner.Folder{build(shop("target"), "maven")},
			want:    []string{buildHeading, columns, "maven     " + shop("target")},
		},
		{
			name:    "dependencies only",
			folders: []scanner.Folder{dependency(shop("vendor"), "php")},
			want:    []string{dependencyHeading, columns, "php       " + shop("vendor")},
		},
		{
			name: "a long type widens its column",
			folders: []scanner.Folder{
				build(shop("out"), "a-very-long-type"),
				build(shop("target"), "maven"),
			},
			want: []string{
				buildHeading,
				"TYPE               PATH",
				"a-very-long-type   " + shop("out"),
				"maven              " + shop("target"),
			},
		},
		{
			name:    "control characters in a type are escaped",
			folders: []scanner.Folder{build(shop("out"), "a\tb")},
			want:    []string{buildHeading, columns, `a\tb      ` + shop("out")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := render(t, tt.folders, home)

			assert.Equal(t, strings.Join(tt.want, "\n")+"\n", got)
		})
	}
}

func TestTable_keepsCallersOrder(t *testing.T) {
	t.Parallel()

	folders := []scanner.Folder{build(abs("b"), "maven"), build(abs("a"), "maven")}
	want := slices.Clone(folders)

	render(t, folders, "")

	assert.Equal(t, want, folders)
}

func TestTable_home(t *testing.T) {
	t.Parallel()

	home := abs("home", "ann")

	tests := []struct {
		name string
		home string
		path string
		want string
	}{
		{name: "below home", home: home, path: abs("home", "ann", "p", "target"), want: filepath.Join("~", "p", "target")},
		{name: "home itself", home: home, path: home, want: "~"},
		{name: "home with a trailing separator", home: home + string(filepath.Separator), path: abs("home", "ann", "p"), want: filepath.Join("~", "p")},
		{name: "name that only starts like home", home: home, path: abs("home", "anna", "target"), want: abs("home", "anna", "target")},
		{name: "name starting with two dots", home: home, path: abs("home", "ann", "..p"), want: filepath.Join("~", "..p")},
		{name: "parent of home", home: home, path: abs("home"), want: abs("home")},
		{name: "outside home", home: home, path: abs("srv", "target"), want: abs("srv", "target")},
		{name: "unknown home", home: "", path: abs("home", "ann", "p"), want: abs("home", "ann", "p")},
		{name: "relative home", home: "ann", path: abs("home", "ann", "p"), want: abs("home", "ann", "p")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := render(t, []scanner.Folder{build(tt.path, "maven")}, tt.home)

			assert.Contains(t, got, "maven     "+tt.want+"\n")
		})
	}
}

func TestTable_escapesPaths(t *testing.T) {
	t.Parallel()

	home := abs("home", "ann")

	got := render(t, []scanner.Folder{build(filepath.Join(home, "a\x1b[2J\nb"), "maven")}, home)

	assert.Contains(t, got, "maven     "+filepath.Join("~", `a\x1b[2J\nb`)+"\n")
	assert.Equal(t, 3, strings.Count(got, "\n"), "one line per heading and row")
}

func TestEscape(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "empty", text: "", want: ""},
		{name: "escape sequence", text: "a\x1b[2Jb", want: `a\x1b[2Jb`},
		{name: "null", text: "a\x00b", want: `a\x00b`},
		{name: "newline", text: "a\nb", want: `a\nb`},
		{name: "carriage return", text: "a\rb", want: `a\rb`},
		{name: "tab", text: "a\tb", want: `a\tb`},
		{name: "delete", text: "a\x7fb", want: `a\x7fb`},
		{name: "C1 control", text: "a\u009bb", want: `a\u009bb`},
		{name: "bidirectional override", text: "a\u202eb", want: `a\u202eb`},
		{name: "bidirectional isolate", text: "a\u2067b", want: `a\u2067b`},
		{name: "right-to-left mark", text: "a\u200fb", want: `a\u200fb`},
		{name: "line separator", text: "a\u2028b", want: `a\u2028b`},
		{name: "paragraph separator", text: "a\u2029b", want: `a\u2029b`},
		{name: "invalid UTF-8", text: "a\xffb", want: `a\xffb`},
		{name: "truncated UTF-8", text: "a\xe2\x80", want: `a\xe2\x80`},
		{name: "replacement character is valid", text: "a\ufffdb", want: "a\ufffdb"},
		{name: "printable text is kept", text: `héllo 世界　🧹 C:\dir`, want: `héllo 世界　🧹 C:\dir`},
		{
			name: "error naming a folder",
			text: "open /srv/a\x1b]0;x\x07: permission denied",
			want: `open /srv/a\x1b]0;x\a: permission denied`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, output.Escape(tt.text))
		})
	}
}

var errFull = errors.New("disk full")

// failingWriter accepts a number of writes and then fails.
type failingWriter struct{ left int }

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.left == 0 {
		return 0, errFull
	}

	w.left--

	return len(p), nil
}

func TestTable_writeErrors(t *testing.T) {
	t.Parallel()

	folders := []scanner.Folder{build(abs("target"), "maven"), dependency(abs("vendor"), "php")}
	counter := &failingWriter{left: 1000}
	require.NoError(t, output.Table(counter, folders, ""))

	writes := 1000 - counter.left
	require.Positive(t, writes)

	// Fail at every write in turn, so that no failure can get lost.
	for accepted := range writes {
		err := output.Table(&failingWriter{left: accepted}, folders, "")

		require.ErrorIs(t, err, errFull, "after %d writes", accepted)
	}
}
