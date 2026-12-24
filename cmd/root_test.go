package cmd_test

import (
	"bytes"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/cmd"
)

func TestExecute(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "no arguments prints help", args: []string{}, wantStdout: "Usage:\n  sapu"},
		// Under go test, os.Args holds -test.* flags that sapu would refuse.
		{name: "nil arguments do not read os.Args", args: nil, wantStdout: "Usage:\n  sapu"},
		{name: "help flag prints help", args: []string{"--help"}, wantStdout: "Usage:\n  sapu"},
		{name: "unknown command fails", args: []string{"bogus"}, wantCode: 1, wantStderr: `unknown command "bogus"`},
		{name: "unknown flag fails", args: []string{"--bogus"}, wantCode: 1, wantStderr: "unknown flag: --bogus"},
		{name: "error text is escaped", args: []string{"--a\x1bb"}, wantCode: 1, wantStderr: `unknown flag: --a\x1bb`},
		{name: "help lists scan", args: []string{"--help"}, wantStdout: "scan "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			is := assert.New(t)

			var stdout, stderr bytes.Buffer

			code := cmd.Execute(t.Context(), tt.args, &stdout, &stderr)

			is.Equal(tt.wantCode, code)

			if tt.wantStdout == "" {
				is.Empty(stdout.String())
			} else {
				is.Contains(stdout.String(), tt.wantStdout)
			}

			if tt.wantStderr == "" {
				is.Empty(stderr.String())
			} else {
				is.Contains(stderr.String(), tt.wantStderr)
				is.NotContains(stderr.String(), "Usage:")
			}
		})
	}
}

// sapu makes no network calls, so none of its own packages may import one that
// can. Indirect imports are left out: pflag, which Cobra uses, imports "net" to
// read IP address options and never connects.
func TestNoNetworkImports(t *testing.T) {
	t.Parallel()

	imports := directImports(t, "..")

	// A search that misses the code would prove nothing.
	for _, name := range []string{"main.go", "cmd/root.go", "internal/cleaner/git.go", "internal/scanner/walk.go"} {
		require.Contains(t, imports, name)
	}

	assert.Empty(t, networkImports(imports))
}

func TestNetworkImports(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	for name, source := range map[string]string{
		"a.go":          `import "net"`,
		"deep/b.go":     `import ( "os"; web "net/http" )`,
		"deep/c.go":     "//go:build windows\n\npackage p\n\nimport _ `net/url`",
		"d.go":          `import ( "network"; "golang.org/x/network" )`,
		"a_test.go":     `import "net"`,
		".hidden/e.go":  `import "net"`,
		"_old/f.go":     `import "net"`,
		"testdata/g.go": `import "net"`,
		"notes.txt":     `import "net"`,
	} {
		if !strings.Contains(source, "package ") {
			source = "package p\n\n" + source
		}

		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	}

	assert.Equal(t, []string{
		"a.go imports net",
		"deep/b.go imports net/http",
		"deep/c.go imports net/url",
	}, networkImports(directImports(t, root)))
}

// directImports returns what each Go file below root imports, leaving out tests
// and the folders that the go command ignores. Files for every platform are
// read, which "go list" would not do.
func directImports(t *testing.T, root string) map[string][]string {
	t.Helper()

	imports := map[string][]string{}
	files := os.DirFS(root)

	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		base := entry.Name()
		if entry.IsDir() {
			if name != "." && (strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") || base == "testdata") {
				return fs.SkipDir
			}

			return nil
		}

		if !strings.HasSuffix(base, ".go") || strings.HasSuffix(base, "_test.go") {
			return nil
		}

		source, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}

		file, err := parser.ParseFile(token.NewFileSet(), name, source, parser.ImportsOnly)
		if err != nil {
			return err
		}

		imports[name] = []string{}

		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}

			imports[name] = append(imports[name], path)
		}

		return nil
	})
	require.NoError(t, err)

	return imports
}

// networkImports names each import of "net" or of a package below it.
func networkImports(imports map[string][]string) []string {
	var found []string

	for name, paths := range imports {
		for _, path := range paths {
			if path == "net" || strings.HasPrefix(path, "net/") {
				found = append(found, name+" imports "+path)
			}
		}
	}

	slices.Sort(found)

	return found
}
