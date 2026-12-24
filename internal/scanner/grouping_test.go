package scanner_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/cleaner"
	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

// Grouping is only for display: a root's build file changes the project of the
// folders below it and nothing else about them, their verdicts included.
//
//nolint:paralleltest // isolate sets the environment.
func TestScan_groupingIsDisplayOnly(t *testing.T) {
	isolate(t)

	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	// Each module has its marker and one folder to find.
	module(t, root, "eligible", "pom.xml", "target/")
	module(t, root, "unignored", "pom.xml", "target/")
	module(t, root, "tracked", "pom.xml", "target/")
	module(t, root, "outside", "pom.xml", "target/")
	module(t, root, "requires-git", "Makefile", "build/")

	repository(t, filepath.Join(root, "eligible"), "target/\n")
	repository(t, filepath.Join(root, "unignored"), "")
	repository(t, filepath.Join(root, "tracked"), "target/\n")
	run(t, filepath.Join(root, "tracked"), "add", "--force", "target/output")

	mappings, err := mapping.BuiltIn()
	require.NoError(t, err)

	options := scanner.Options{Mappings: mappings, Checker: cleaner.New()}

	scan := func(t *testing.T) []scanner.Folder {
		t.Helper()

		result, err := scanner.Scan(t.Context(), root, options)
		require.NoError(t, err)
		require.Empty(t, result.Problems)

		return result.Folders
	}

	alone := scan(t)
	verdicts := map[string]scanner.ReasonCode{}

	for _, found := range alone {
		assert.Equal(t, found.Module, found.Project)

		verdicts[filepath.Base(found.Module)] = found.Reason.Code
	}

	require.Equal(t, map[string]scanner.ReasonCode{
		"eligible":     "",
		"unignored":    scanner.ReasonNotIgnored,
		"tracked":      scanner.ReasonTracked,
		"outside":      "",
		"requires-git": scanner.ReasonRequiresGit,
	}, verdicts)

	// Neither file is a marker, so it declares a build and matches nothing.
	for _, declaring := range []string{"settings.gradle", "go.work"} {
		t.Run(declaring, func(t *testing.T) {
			file := filepath.Join(root, declaring)
			require.NoError(t, os.WriteFile(file, nil, 0o600))
			t.Cleanup(func() { require.NoError(t, os.Remove(file)) })

			grouped := scan(t)
			require.Len(t, grouped, len(alone))

			for i := range grouped {
				assert.Equal(t, root, grouped[i].Project)

				want := alone[i]
				want.Project, grouped[i].Project = "", ""
				assert.Equal(t, want, grouped[i])
			}
		})
	}
}

// The cleaner must never read a folder's project, so that grouping can't decide
// what gets deleted.
func TestCleanerNeverReadsProject(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob(filepath.Join("..", "cleaner", "*.go"))
	require.NoError(t, err)

	checked := 0

	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}

		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		require.NoError(t, err)

		assert.False(t, selectsProject(file), "%s selects .Project", name)

		checked++
	}

	require.Positive(t, checked, "no file of the cleaner was checked")
}

func TestSelectsProject(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
		want bool
	}{
		{name: "reads the field", body: "_ = f.Project", want: true},
		{name: "reads it further down", body: "_ = len(c.folder.Project)", want: true},
		{name: "a variable of that name", body: "project := f.Module; _ = project"},
		{name: "another field", body: "_ = f.Path"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			source := "package p\nfunc _() { " + tt.body + " }"

			file, err := parser.ParseFile(token.NewFileSet(), "p.go", source, 0)
			require.NoError(t, err)

			assert.Equal(t, tt.want, selectsProject(file))
		})
	}
}

// selectsProject reports whether file selects .Project of anything.
func selectsProject(file *ast.File) bool {
	found := false

	ast.Inspect(file, func(node ast.Node) bool {
		if selector, ok := node.(*ast.SelectorExpr); ok && selector.Sel.Name == "Project" {
			found = true
		}

		return !found
	})

	return found
}

// isolate keeps the developer's Git settings away from the test.
func isolate(t *testing.T) {
	t.Helper()

	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if strings.HasPrefix(name, "GIT_") {
			// Setenv restores the value afterwards; only then remove it.
			t.Setenv(name, "")
			require.NoError(t, os.Unsetenv(name))
		}
	}

	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}

	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// module creates a folder below root with its marker and one file of output.
func module(t *testing.T, root, name, marker, output string) {
	t.Helper()

	dir := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, output), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, marker), nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, output, "output"), []byte("built"), 0o600))
}

// repository makes dir a Git repository with the given ignore rules.
func repository(t *testing.T, dir, ignored string) {
	t.Helper()

	run(t, dir, "init", "--quiet")
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(ignored), 0o600))
}

// run runs git in dir.
func run(t *testing.T, dir string, args ...string) {
	t.Helper()

	command := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // fixed arguments on a test folder
	command.Dir = dir

	out, err := command.CombinedOutput()
	require.NoError(t, err, string(out))
}
