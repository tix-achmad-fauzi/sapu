package output_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/output"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

const (
	buildHeading      = "BUILD OUTPUT"
	columns           = "TYPE      SIZE      LAST CHANGED   PATH"
	dependencyHeading = "DEPENDENCIES (kept unless you choose to delete them)"
	// cells are the size and age of a folder built by build or dependency.
	cells = "0 B       12 days ago    "
)

// now is the fixed time that ages are counted back from.
var now = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

// abs returns a made-up absolute path, written for the current platform.
func abs(parts ...string) string {
	return filepath.Join(append([]string{string(filepath.Separator)}, parts...)...)
}

// folder is an eligible folder that last changed a number of days ago.
func folder(kind scanner.Kind, path string, size int64, days int, types ...string) scanner.Folder {
	return scanner.Folder{
		Path: path, Types: types, Kind: kind, Status: scanner.StatusEligible,
		Size: size, LastChanged: now.AddDate(0, 0, -days),
	}
}

func build(path string, types ...string) scanner.Folder {
	return folder(scanner.KindBuild, path, 0, 12, types...)
}

func dependency(path string, types ...string) scanner.Folder {
	return folder(scanner.KindDependency, path, 0, 12, types...)
}

func skipped(kind scanner.Kind, path, message string) scanner.Folder {
	return scanner.Folder{
		Path: path, Types: []string{"maven"}, Kind: kind, Status: scanner.StatusSkipped,
		Reason: scanner.Reason{Code: scanner.ReasonNotIgnored, Message: message},
	}
}

// in puts folders under a root project.
func in(project string, folders ...scanner.Folder) []scanner.Folder {
	for i := range folders {
		folders[i].Project = project
	}

	return folders
}

func render(t *testing.T, folders []scanner.Folder, home string) string {
	t.Helper()

	var out strings.Builder

	require.NoError(t, output.Table(&out, folders, home, now))

	return out.String()
}

// The example of docs/PRD.md, with the total that ends each group.
func TestTable_example(t *testing.T) {
	t.Parallel()

	home := abs("home", "ann")
	project := func(parts ...string) string {
		return abs(append([]string{"home", "ann", "projects"}, parts...)...)
	}
	short := func(parts ...string) string {
		return filepath.Join(append([]string{"~", "projects"}, parts...)...)
	}

	folders := in(project("shop"),
		folder(scanner.KindDependency, project("shop", "vendor"), 95_000_000, 70, "php"),
		folder(scanner.KindBuild, project("shop", "public", "build"), 14_000_000, 65, "laravel"),
		folder(scanner.KindDependency, project("shop", "node_modules"), 640_000_000, 61, "node"),
	)
	folders = append(folders,
		skipped(scanner.KindBuild, project("legacy", "target"), "contains files Git does not ignore"),
		folder(scanner.KindBuild, project("parser", "target"), 3_800_000_000, 247, "rust"),
		folder(scanner.KindBuild, project("gateway", "build"), 1_100_000_000, 12, "gradle"),
	)

	got := render(t, folders, home)

	assert.Equal(t, strings.Join([]string{
		buildHeading,
		columns,
		"rust      3.8 GB    8 months ago   " + short("parser", "target"),
		"gradle    1.1 GB    12 days ago    " + short("gateway", "build"),
		"laravel   14 MB     2 months ago   " + short("shop", "public", "build"),
		"TOTAL     4.9 GB",
		"",
		dependencyHeading,
		columns,
		"          735 MB                   " + short("shop") + " (2 folders)",
		"node      640 MB    2 months ago     node_modules",
		"php       95 MB     2 months ago     vendor",
		"TOTAL     735 MB",
		"",
		"SKIPPED",
		short("legacy", "target") + "   contains files Git does not ignore",
	}, "\n")+"\n", got)
}

func TestTable(t *testing.T) {
	t.Parallel()

	home := abs("home", "ann")
	shop := func(parts ...string) string {
		return abs(append([]string{"srv", "shop"}, parts...)...)
	}
	unchecked := build(shop("out"), "vite")
	unchecked.Status = ""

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
			name: "equal sizes are sorted by path, and only the first type is shown",
			folders: []scanner.Folder{
				dependency(shop("vendor"), "php", "go"),
				build(shop("web", "dist"), "vite"),
				dependency(shop("node_modules"), "node"),
				build(shop("target"), "maven"),
			},
			want: []string{
				buildHeading,
				columns,
				"maven     " + cells + shop("target"),
				"vite      " + cells + shop("web", "dist"),
				"TOTAL     0 B",
				"",
				dependencyHeading,
				columns,
				"node      " + cells + shop("node_modules"),
				"php       " + cells + shop("vendor"),
				"TOTAL     0 B",
			},
		},
		{
			name:    "dependencies only",
			folders: []scanner.Folder{dependency(shop("vendor"), "php")},
			want:    []string{dependencyHeading, columns, "php       " + cells + shop("vendor"), "TOTAL     0 B"},
		},
		{
			name: "skipped folders of both kinds, sorted by path and left out of totals",
			folders: []scanner.Folder{
				skipped(scanner.KindDependency, shop("vendor"), "contains files tracked by Git"),
				build(shop("target"), "maven"),
				skipped(scanner.KindBuild, shop("build"), "can't be read completely"),
			},
			want: []string{
				buildHeading,
				columns,
				"maven     " + cells + shop("target"),
				"TOTAL     0 B",
				"",
				"SKIPPED",
				shop("build") + strings.Repeat(" ", len(shop("vendor"))-len(shop("build"))+3) + "can't be read completely",
				shop("vendor") + "   contains files tracked by Git",
			},
		},
		{
			name:    "a folder without a verdict is not listed as deletable",
			folders: []scanner.Folder{unchecked},
			want:    []string{"SKIPPED", shop("out") + "   "},
		},
		{
			name: "a long type widens its column",
			folders: []scanner.Folder{
				build(shop("out"), "a-very-long-type"),
				build(shop("target"), "maven"),
			},
			want: []string{
				buildHeading,
				"TYPE               SIZE      LAST CHANGED   PATH",
				"a-very-long-type   " + cells + shop("out"),
				"maven              " + cells + shop("target"),
				"TOTAL              0 B",
			},
		},
		{
			name:    "control characters in a type are escaped",
			folders: []scanner.Folder{build(shop("out"), "a\tb")},
			want:    []string{buildHeading, columns, `a\tb      ` + cells + shop("out"), "TOTAL     0 B"},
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

// projects is a folder below the projects folder in the home of the grouping
// tests, and shortProjects is how the table writes it.
func projects(parts ...string) string {
	return abs(append([]string{"home", "ann", "projects"}, parts...)...)
}

func shortProjects(parts ...string) string {
	return filepath.Join(append([]string{"~", "projects"}, parts...)...)
}

// inModule is the folder output of a module, shown under a root project.
func inModule(root, module, output string, size int64, days int, typ string) scanner.Folder {
	f := folder(scanner.KindBuild, filepath.Join(module, output), size, days, typ)
	f.Module, f.Project = module, root

	return f
}

// mavenOutput is a folder of a Maven module that changed 12 days ago.
func mavenOutput(root, module, name string, size int64) scanner.Folder {
	return inModule(root, module, name, size, 12, "maven")
}

type tableCase struct {
	name    string
	folders []scanner.Folder
	want    []string
}

// testTables renders each case with the home of the grouping tests.
func testTables(t *testing.T, tests []tableCase) {
	t.Helper()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := render(t, tt.folders, abs("home", "ann"))

			assert.Equal(t, strings.Join(tt.want, "\n")+"\n", got)
		})
	}
}

// The shop/ tree of docs/PRD.md, laid out as in docs/v3/TECH.md.
func TestTable_Grouped(t *testing.T) {
	t.Parallel()

	shop := projects("shop")

	testTables(t, []tableCase{
		{
			name: "modules at any depth and of other stacks under their root",
			folders: []scanner.Folder{
				inModule(shop, projects("shop", "web"), "dist", 22_000_000, 5, "vite"),
				inModule(shop, projects("shop", "payment", "payment-api"), "target", 60_000_000, 3, "maven"),
				inModule(projects("parser"), projects("parser"), "target", 96_000_000, 247, "rust"),
				inModule(shop, shop, "target", 210_000_000, 3, "maven"),
				inModule(shop, projects("shop", "order-service"), "target", 120_000_000, 3, "maven"),
			},
			want: []string{
				buildHeading,
				columns,
				"          412 MB                   " + shortProjects("shop") + " (4 folders)",
				"maven     210 MB    3 days ago       target",
				"maven     120 MB    3 days ago       " + filepath.Join("order-service", "target"),
				"maven     60 MB     3 days ago       " + filepath.Join("payment", "payment-api", "target"),
				"vite      22 MB     5 days ago       " + filepath.Join("web", "dist"),
				"rust      96 MB     8 months ago   " + shortProjects("parser", "target"),
				"TOTAL     508 MB",
			},
		},
		{
			name: "a project is placed by its combined size",
			folders: []scanner.Folder{
				mavenOutput(projects("big"), projects("big"), "target", 100),
				mavenOutput(shop, shop, "target", 60),
				mavenOutput(shop, projects("shop", "api"), "target", 50),
			},
			want: []string{
				buildHeading,
				columns,
				"          110 B                    " + shortProjects("shop") + " (2 folders)",
				"maven     60 B      12 days ago      target",
				"maven     50 B      12 days ago      " + filepath.Join("api", "target"),
				"maven     100 B     12 days ago    " + shortProjects("big", "target"),
				"TOTAL     210 B",
			},
		},
		{
			name: "equal sizes are sorted by path, of projects and of the folders inside",
			folders: []scanner.Folder{
				mavenOutput(projects("b"), projects("b"), "target", 0),
				mavenOutput(projects("a"), projects("a", "y"), "target", 0),
				mavenOutput(projects("c"), projects("c"), "target", 0),
				mavenOutput(projects("a"), projects("a", "x"), "target", 0),
				mavenOutput(projects("c"), projects("c", "z"), "target", 0),
			},
			want: []string{
				buildHeading,
				columns,
				"          0 B                      " + shortProjects("a") + " (2 folders)",
				"maven     " + cells + "  " + filepath.Join("x", "target"),
				"maven     " + cells + "  " + filepath.Join("y", "target"),
				"maven     " + cells + shortProjects("b", "target"),
				"          0 B                      " + shortProjects("c") + " (2 folders)",
				"maven     " + cells + "  target",
				"maven     " + cells + "  " + filepath.Join("z", "target"),
				"TOTAL     0 B",
			},
		},
		{
			name: "each kind has its own combined size, and several types count once",
			folders: in(shop,
				folder(scanner.KindDependency, projects("shop", "vendor"), 7, 12, "php", "go"),
				folder(scanner.KindBuild, projects("shop", "target"), 1, 12, "maven", "rust"),
				folder(scanner.KindDependency, projects("shop", "web", "node_modules"), 5, 12, "node"),
				folder(scanner.KindBuild, projects("shop", "web", "dist"), 2, 12, "vite"),
			),
			want: []string{
				buildHeading,
				columns,
				"          3 B                      " + shortProjects("shop") + " (2 folders)",
				"vite      2 B       12 days ago      " + filepath.Join("web", "dist"),
				"maven     1 B       12 days ago      target",
				"TOTAL     3 B",
				"",
				dependencyHeading,
				columns,
				"          12 B                     " + shortProjects("shop") + " (2 folders)",
				"php       7 B       12 days ago      vendor",
				"node      5 B       12 days ago      " + filepath.Join("web", "node_modules"),
				"TOTAL     12 B",
			},
		},
		{
			name: "without a root, the project is the module",
			folders: []scanner.Folder{
				mavenOutput("", projects("app"), "bin", 4),
				mavenOutput(projects("app"), projects("app"), "obj", 3),
				mavenOutput("", projects("app", "tool"), "bin", 2),
				mavenOutput("", projects("other"), "bin", 1),
			},
			want: []string{
				buildHeading,
				columns,
				"          7 B                      " + shortProjects("app") + " (2 folders)",
				"maven     4 B       12 days ago      bin",
				"maven     3 B       12 days ago      obj",
				"maven     2 B       12 days ago    " + shortProjects("app", "tool", "bin"),
				"maven     1 B       12 days ago    " + shortProjects("other", "bin"),
				"TOTAL     10 B",
			},
		},
	})
}

// What is printed for the paths of grouped and skipped folders.
func TestTable_groupedPaths(t *testing.T) {
	t.Parallel()

	shop := projects("shop")

	testTables(t, []tableCase{
		{
			name: "skipped folders keep their full path and are not counted",
			folders: append(in(shop,
				skipped(scanner.KindBuild, projects("shop", "a", "target"), "not ignored"),
				skipped(scanner.KindBuild, projects("shop", "b", "target"), "not ignored"),
				build(projects("shop", "c", "target"), "maven"),
				dependency(projects("shop", "vendor"), "php"),
				dependency(projects("shop", "web", "node_modules"), "node"),
			), in(projects("parser"),
				build(projects("parser", "target"), "rust"),
				skipped(scanner.KindBuild, projects("parser", "x", "target"), "not ignored"),
			)...),
			want: []string{
				buildHeading,
				columns,
				"rust      " + cells + shortProjects("parser", "target"),
				"maven     " + cells + shortProjects("shop", "c", "target"),
				"TOTAL     0 B",
				"",
				dependencyHeading,
				columns,
				"          0 B                      " + shortProjects("shop") + " (2 folders)",
				"php       " + cells + "  vendor",
				"node      " + cells + "  " + filepath.Join("web", "node_modules"),
				"TOTAL     0 B",
				"",
				"SKIPPED",
				shortProjects("parser", "x", "target") + "   not ignored",
				shortProjects("shop", "a", "target") + "     not ignored",
				shortProjects("shop", "b", "target") + "     not ignored",
			},
		},
		{
			name: "folders that can't be made relative to their project keep their full path",
			// A relative project has no path to an absolute folder.
			folders: in("shop",
				build(abs("srv", "a"), "maven"),
				build(projects("b"), "vite"),
			),
			want: []string{
				buildHeading,
				columns,
				"          0 B                      shop (2 folders)",
				"vite      " + cells + "  " + shortProjects("b"),
				"maven     " + cells + "  " + abs("srv", "a"),
				"TOTAL     0 B",
			},
		},
		{
			name: "control characters in a project and below it are escaped",
			folders: in(projects("a\x1b]0;\nb"),
				build(projects("a\x1b]0;\nb", "c\td", "target"), "maven"),
				build(projects("a\x1b]0;\nb", "target"), "maven"),
			),
			want: []string{
				buildHeading,
				columns,
				"          0 B                      " + shortProjects(`a\x1b]0;\nb`) + " (2 folders)",
				"maven     " + cells + "  " + filepath.Join(`c\td`, "target"),
				"maven     " + cells + "  target",
				"TOTAL     0 B",
			},
		},
	})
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

			assert.Contains(t, got, "maven     "+cells+tt.want+"\n")
		})
	}
}

func TestTable_escapesPathsAndReasons(t *testing.T) {
	t.Parallel()

	home := abs("home", "ann")
	hostile := filepath.Join(home, "a\x1b[2J\nb")
	escaped := filepath.Join("~", `a\x1b[2J\nb`)

	got := render(t, []scanner.Folder{
		build(hostile, "maven"),
		skipped(scanner.KindBuild, hostile, "add `x\x1b]0;\n\ty/`"),
	}, home)

	assert.Contains(t, got, "maven     "+cells+escaped+"\n")
	assert.Contains(t, got, escaped+"   add `x\\x1b]0;\\n\\ty/`\n")
	assert.Equal(t, 7, strings.Count(got, "\n"), "one line per heading, row, total and gap")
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

	folders := append(in(abs("shop"),
		build(abs("shop", "target"), "maven"),
		build(abs("shop", "web", "dist"), "vite"),
	),
		dependency(abs("vendor"), "php"),
		skipped(scanner.KindBuild, abs("build"), "not ignored"),
	)
	counter := &failingWriter{left: 1000}
	require.NoError(t, output.Table(counter, folders, "", now))

	writes := 1000 - counter.left
	require.Positive(t, writes)

	// Fail at every write in turn, so that no failure can get lost.
	for accepted := range writes {
		err := output.Table(&failingWriter{left: accepted}, folders, "", now)

		require.ErrorIs(t, err, errFull, "after %d writes", accepted)
	}
}

func TestMappings(t *testing.T) {
	t.Parallel()

	const userFile = "/home/ann/.config/sapu/mappings.yaml"

	tests := []struct {
		name     string
		mappings []mapping.Mapping
		userFile string
		want     []string
	}{
		{
			name: "in the order given, with empty lists marked",
			mappings: []mapping.Mapping{
				{
					Name: "zig", Source: mapping.SourceBuiltIn, Markers: []string{"build.zig"},
					Outputs: []string{"zig-out", "out"}, Dependencies: []string{"zig-pkg"},
				},
				{
					Name: "node", Source: mapping.SourceUser, Markers: []string{"package.json", "*.node"},
					Dependencies: []string{}, RequireGit: true,
				},
			},
			userFile: userFile,
			want: []string{
				"TYPE   SOURCE     MARKERS                OUTPUTS        DEPENDENCIES   REQUIRES GIT",
				"zig    built-in   build.zig              zig-out, out   zig-pkg        no",
				"node   user       package.json, *.node   -              -              yes",
				"",
				"User mappings file: " + userFile,
			},
		},
		{
			name:     "none active",
			userFile: userFile,
			want:     []string{"No active mappings.", "", "User mappings file: " + userFile},
		},
		{
			name: "text from the user's file and its path are escaped",
			mappings: []mapping.Mapping{{
				Name: "a\tb", Source: mapping.SourceUser, Markers: []string{"m\x1b[2J"},
				Outputs: []string{"o\np"}, Dependencies: []string{"d\u202e"},
			}},
			userFile: "/home/a\x1bnn/mappings.yaml",
			want: []string{
				"TYPE   SOURCE   MARKERS    OUTPUTS   DEPENDENCIES   REQUIRES GIT",
				`a\tb   user     m\x1b[2J   o\np      d\u202e        no`,
				"",
				`User mappings file: /home/a\x1bnn/mappings.yaml`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out strings.Builder

			require.NoError(t, output.Mappings(&out, tt.mappings, tt.userFile))

			assert.Equal(t, strings.Join(tt.want, "\n")+"\n", out.String())
		})
	}
}

func TestMappings_writeErrors(t *testing.T) {
	t.Parallel()

	mappings := []mapping.Mapping{{Name: "maven"}, {Name: "gradle"}}
	counter := &failingWriter{left: 1000}
	require.NoError(t, output.Mappings(counter, mappings, "file"))

	writes := 1000 - counter.left
	require.Positive(t, writes)

	for accepted := range writes {
		err := output.Mappings(&failingWriter{left: accepted}, mappings, "file")

		require.ErrorIs(t, err, errFull, "after %d writes", accepted)
	}
}
