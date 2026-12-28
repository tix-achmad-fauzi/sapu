//nolint:paralleltest // Tests here set the cache folder in the environment, so they run one at a time.
package cmd_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/cmd"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
	"github.com/tix-achmad-fauzi/sapu/internal/store"
)

// useCache gives the test a cache folder of its own and returns it. A test that
// calls it can't run in parallel with others.
func useCache(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	for _, name := range cacheVariables {
		t.Setenv(name, home)
	}

	// Windows would otherwise keep the configuration in the cache folder, where a
	// test puts a file in the way.
	t.Setenv("AppData", t.TempDir())

	dir, err := os.UserCacheDir()
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(dir, home), dir)

	return dir
}

// scanFile is where the scan is saved below the cache folder.
func scanFile(cacheDir string) string {
	return filepath.Join(cacheDir, "sapu", "last-scan.json")
}

// header is the first line that list prints for the scan.
func header(scan store.Scan) string {
	return "Scanned " + scan.Root + " on " + scan.ScannedAt.Local().Format("2006-01-02 15:04") + "\n"
}

// gitRepository makes a Git repository holding the empty files.
func gitRepository(t *testing.T, ignore string, names ...string) string {
	t.Helper()

	root := tree(t, names...)
	command := exec.CommandContext(t.Context(), "git", "init", "--quiet", root) //nolint:gosec // G204: a test folder.
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".gitignore"), []byte(ignore), 0o600))

	return root
}

func TestExecute_testsCannotReachTheRealCache(t *testing.T) {
	t.Parallel()

	dir, err := os.UserCacheDir()

	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(dir, testHome), dir)
}

func TestExecute_scanSavesAndExits(t *testing.T) {
	tests := []struct {
		name  string
		root  func(t *testing.T) string
		args  []string
		code  int
		types []string
		// status of the folders that are saved, by path below the root.
		status map[string]scanner.Status
	}{
		{
			name:   "everything eligible",
			root:   func(t *testing.T) string { t.Helper(); return tree(t, "pom.xml", "target/") },
			status: map[string]scanner.Status{"target": scanner.StatusEligible},
		},
		{
			name:   "nothing found",
			root:   func(t *testing.T) string { t.Helper(); return tree(t) },
			status: map[string]scanner.Status{},
		},
		{
			name:   "a skipped folder",
			root:   func(t *testing.T) string { t.Helper(); return tree(t, "Makefile", "build/") },
			code:   2,
			status: map[string]scanner.Status{"build": scanner.StatusSkipped},
		},
		{
			name: "a skipped folder of a type not asked for",
			root: func(t *testing.T) string {
				t.Helper()
				return tree(t, "pom.xml", "target/", "c/Makefile", "c/build/")
			},
			args:   []string{"--type", "maven"},
			types:  []string{"maven"},
			status: map[string]scanner.Status{"target": scanner.StatusEligible},
		},
		{
			name: "ignored in a Git project",
			root: func(t *testing.T) string {
				t.Helper()
				return gitRepository(t, "target/\n", "pom.xml", "target/a.jar")
			},
			status: map[string]scanner.Status{"target": scanner.StatusEligible},
		},
		{
			name: "not ignored in a Git project",
			root: func(t *testing.T) string {
				t.Helper()
				return gitRepository(t, "", "pom.xml", "target/a.jar")
			},
			code:   2,
			status: map[string]scanner.Status{"target": scanner.StatusSkipped},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache := useCache(t)
			root := tt.root(t)
			before := time.Now().Add(-time.Second)

			got := execute(t.Context(), append([]string{"scan", root}, tt.args...)...)

			require.Equal(t, tt.code, got.code, got.stderr)
			assert.Empty(t, got.stderr)

			saved, err := store.Load(cache)
			require.NoError(t, err)
			assert.Equal(t, root, saved.Root)
			assert.Empty(t, saved.Problems)
			assert.Equal(t, tt.types, saved.Types)
			assert.WithinRange(t, saved.ScannedAt, before, time.Now())

			status := map[string]scanner.Status{}

			for _, folder := range saved.Folders {
				rel, err := filepath.Rel(root, folder.Path)
				require.NoError(t, err)

				status[rel] = folder.Status
			}

			assert.Equal(t, tt.status, status)
		})
	}
}

func TestExecute_scanCannotSave(t *testing.T) {
	tests := []struct {
		name string
		tree []string
		// spoil stops the scan from being saved.
		spoil func(t *testing.T)
		want  string
	}{
		{
			name: "a file is in the way",
			tree: []string{"pom.xml", "target/"},
			spoil: func(t *testing.T) {
				t.Helper()
				create(t, useCache(t), "sapu")
			},
			want: "Error: saving the scan: ",
		},
		{
			// Exit code 1 outranks the 2 of a skipped folder.
			name: "a file is in the way and a folder is skipped",
			tree: []string{"Makefile", "build/"},
			spoil: func(t *testing.T) {
				t.Helper()
				create(t, useCache(t), "sapu")
			},
			want: "Error: saving the scan: ",
		},
		{
			name: "no cache folder",
			tree: []string{"pom.xml", "target/"},
			spoil: func(t *testing.T) {
				t.Helper()

				for _, name := range cacheVariables {
					t.Setenv(name, "")
				}
			},
			want: "Error: saving the scan: ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := tree(t, tt.tree...)
			config := t.TempDir()
			tt.spoil(t)

			got := executeIn(t.Context(), config, "scan", root)

			assert.Equal(t, 1, got.code)
			assert.Contains(t, got.stdout, root)
			assert.True(t, strings.HasPrefix(got.stderr, tt.want), got.stderr)
		})
	}
}

func TestExecute_scanCancelledKeepsTheSavedScan(t *testing.T) {
	cache := useCache(t)
	require.Equal(t, 0, execute(t.Context(), "scan", tree(t, "pom.xml", "target/")).code)

	before, err := os.ReadFile(scanFile(cache))
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	got := execute(ctx, "scan", tree(t, "Cargo.toml", "target/"))
	require.Equal(t, 1, got.code)

	after, err := os.ReadFile(scanFile(cache))
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
}

func TestExecute_list(t *testing.T) {
	cache := useCache(t)
	root := tree(t, "pom.xml", "target/", "web/package.json", "web/node_modules/", "c/Makefile", "c/build/")

	scanned := execute(t.Context(), "scan", root)
	require.Equal(t, 2, scanned.code, scanned.stderr)

	saved, err := store.Load(cache)
	require.NoError(t, err)

	// The disk is not searched again.
	require.NoError(t, os.RemoveAll(root))

	t.Run("the same table after the tree is gone", func(t *testing.T) {
		got := execute(t.Context(), "list")

		// Skipped folders don't change the exit code of list.
		require.Equal(t, 0, got.code, got.stderr)
		assert.Empty(t, got.stderr)
		assert.Equal(t, header(saved)+"\n"+scanned.stdout, got.stdout)
		assert.NoDirExists(t, root)
	})

	t.Run("one type", func(t *testing.T) {
		got := execute(t.Context(), "list", "--type", "node")

		require.Equal(t, 0, got.code, got.stderr)
		assert.Equal(t, []string{"node " + filepath.Join(root, "web", "node_modules")}, rows(got.stdout))
		assert.NotContains(t, got.stdout, "SKIPPED")
		assert.NotContains(t, got.stdout, "Only these types")
	})

	failures := []struct {
		name string
		args []string
		want string
	}{
		{name: "unknown type", args: []string{"list", "--type", "maven,cobol"}, want: `unknown type "cobol"`},
		{name: "empty type", args: []string{"list", "--type", ""}, want: `unknown type ""`},
		{name: "a path", args: []string{"list", root}, want: "unknown command"},
	}

	for _, tt := range failures {
		t.Run(tt.name, func(t *testing.T) {
			got := execute(t.Context(), tt.args...)

			assert.Equal(t, 1, got.code)
			assert.Empty(t, got.stdout)
			assert.Contains(t, got.stderr, tt.want)
		})
	}

	t.Run("output fails", func(t *testing.T) {
		var stderr bytes.Buffer

		code := cmd.Execute(t.Context(), []string{"list"}, brokenWriter{}, &stderr)

		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "disk full")
	})

	t.Run("output fails after the date", func(t *testing.T) {
		var stderr bytes.Buffer

		code := cmd.Execute(t.Context(), []string{"list"}, &fullAfterOneWrite{}, &stderr)

		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "writing table: disk full")
	})
}

// The saved scan keeps each folder's project, so list groups them as scan did.
func TestExecute_listGroupsModules(t *testing.T) {
	cache := useCache(t)
	root := shopTree(t)
	require.Equal(t, 0, execute(t.Context(), "scan", root).code)

	saved, err := store.Load(cache)
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(root))

	t.Run("every type", func(t *testing.T) {
		got := execute(t.Context(), "list")

		require.Equal(t, 0, got.code, got.stderr)
		assert.Equal(t, header(saved)+"\n"+shopTable(root), got.stdout)
	})

	// The combined size and count are of the folders shown.
	t.Run("one type", func(t *testing.T) {
		got := execute(t.Context(), "list", "--type", "maven")

		require.Equal(t, 0, got.code, got.stderr)
		assert.Contains(t, got.stdout, "          390 B                    "+filepath.Join(root, "shop")+" (3 folders)\n")
		assert.Contains(t, got.stdout, "TOTAL     390 B\n")
	})

	t.Run("one folder of a project takes one line", func(t *testing.T) {
		got := execute(t.Context(), "list", "--type", "vite")

		require.Equal(t, 0, got.code, got.stderr)
		assert.Equal(t, []string{"vite " + filepath.Join(root, "shop", "web", "dist")}, rows(got.stdout))
		assert.NotContains(t, got.stdout, "folders)")
	})
}

// fullAfterOneWrite accepts one write and then fails.
type fullAfterOneWrite struct{ written bool }

func (w *fullAfterOneWrite) Write(p []byte) (int, error) {
	if w.written {
		return brokenWriter{}.Write(p)
	}

	w.written = true

	return len(p), nil
}

func TestExecute_listOfSomeTypes(t *testing.T) {
	cache := useCache(t)
	root := tree(t, "pom.xml", "target/")
	require.Equal(t, 0, execute(t.Context(), "scan", root, "--type", "maven,rust").code)

	saved, err := store.Load(cache)
	require.NoError(t, err)

	got := execute(t.Context(), "list")

	require.Equal(t, 0, got.code, got.stderr)
	assert.True(t, strings.HasPrefix(got.stdout, header(saved)+"Only these types were scanned: maven, rust\n\n"), got.stdout)
}

func TestExecute_listWithoutScan(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T)
		want  []string
	}{
		{
			name:  "nothing saved",
			setup: func(t *testing.T) { t.Helper(); useCache(t) },
			want:  []string{"Error: no saved scan: run `sapu scan` first\n"},
		},
		{
			name: "damaged file",
			setup: func(t *testing.T) {
				t.Helper()
				cache := useCache(t)
				create(t, cache, "sapu/last-scan.json")
			},
			want: []string{"Error: loading the scan from ", "damaged", "run `sapu scan` again"},
		},
		{
			name: "no cache folder",
			setup: func(t *testing.T) {
				t.Helper()

				for _, name := range cacheVariables {
					t.Setenv(name, "")
				}
			},
			want: []string{"Error: loading the scan: "},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := t.TempDir()
			tt.setup(t)

			got := executeIn(t.Context(), config, "list")

			assert.Equal(t, 1, got.code)
			assert.Empty(t, got.stdout)

			for _, want := range tt.want {
				assert.Contains(t, got.stderr, want)
			}
		})
	}
}

func TestExecute_listShowsTheScansProblems(t *testing.T) {
	cache := useCache(t)
	require.NoError(t, store.Save(cache, store.Scan{
		ScannedAt: time.Now(),
		Root:      testHome,
		Problems: []store.Problem{
			{Path: "/r/first", Message: "permission denied"},
			{Path: "/r/second", Message: "gone"},
		},
	}))

	const warnings = "Warning: /r/first: permission denied\nWarning: /r/second: gone\n"

	for name, args := range map[string][]string{
		"all types": {"list"},
		"one type":  {"list", "--type", "rust"},
	} {
		t.Run(name, func(t *testing.T) {
			got := execute(t.Context(), args...)

			assert.Equal(t, 0, got.code)
			assert.Equal(t, warnings, got.stderr)
			assert.NotContains(t, got.stdout, "Warning")
		})
	}
}

// An unreadable folder is warned about by scan, and again by list.
func TestExecute_listRepeatsTheWarningsOfScan(t *testing.T) {
	useCache(t)
	root := tree(t, "ok/pom.xml", "ok/target/", "locked/")
	lock(t, filepath.Join(root, "locked"))

	scanned := execute(t.Context(), "scan", root)
	require.Equal(t, 2, scanned.code, scanned.stderr)
	require.Contains(t, scanned.stderr, "Warning: "+filepath.Join(root, "locked")+": ")

	got := execute(t.Context(), "list")

	assert.Equal(t, 0, got.code)
	assert.Equal(t, scanned.stderr, got.stderr)
}

// The saved file is read from disk, so nothing in it reaches the terminal raw.
func TestExecute_listEscapesTheSavedScan(t *testing.T) {
	cache := useCache(t)
	hostile := "a\x1b[2J\nb"
	path := filepath.Join(testHome, hostile)

	require.NoError(t, store.Save(cache, store.Scan{
		ScannedAt: time.Now(),
		Root:      path,
		Types:     []string{hostile},
		Folders: []scanner.Folder{
			{
				Path: path, Module: path, Project: path, Evidence: path, Types: []string{hostile},
				Kind: scanner.KindBuild, Status: scanner.StatusEligible,
			},
			{
				Path: path, Module: path, Project: path, Evidence: path, Types: []string{hostile},
				Kind: scanner.KindBuild, Status: scanner.StatusSkipped,
				Reason: scanner.Reason{Code: scanner.ReasonGitFailed, Message: hostile},
			},
		},
		Problems: []store.Problem{{Path: path, Message: hostile}},
	}))

	got := execute(t.Context(), "list")

	require.Equal(t, 0, got.code, got.stderr)
	assert.NotContains(t, got.stdout, "\x1b")
	assert.NotContains(t, got.stdout, "a\x1b")
	assert.NotContains(t, got.stderr, "\x1b")
	assert.Equal(t, 1, strings.Count(got.stderr, "\n"), got.stderr)
	// Header, type notice, gap, group with its total, gap and skipped group.
	assert.Equal(t, 10, strings.Count(got.stdout, "\n"), got.stdout)
}

// listing is the JSON of "scan" and "list" as a script reads it.
type listing struct {
	SchemaVersion int    `json:"schema_version"`
	Root          string `json:"root"`
	ScannedAt     string `json:"scanned_at"`
	Folders       []struct {
		Path        string   `json:"path"`
		Project     string   `json:"project"`
		Types       []string `json:"types"`
		Kind        string   `json:"kind"`
		SizeBytes   int64    `json:"size_bytes"`
		LastChanged *string  `json:"last_changed"`
		Status      string   `json:"status"`
		Reason      *string  `json:"reason"`
	} `json:"folders"`
	Totals struct {
		BuildBytes      int64 `json:"build_bytes"`
		DependencyBytes int64 `json:"dependency_bytes"`
	} `json:"totals"`
	Problems []struct {
		Path    string `json:"path"`
		Message string `json:"message"`
	} `json:"problems"`
}

// decodeListing requires stdout to hold exactly one JSON document.
func decodeListing(t *testing.T, stdout string) listing {
	t.Helper()

	decoder := json.NewDecoder(strings.NewReader(stdout))
	decoder.DisallowUnknownFields()

	var document listing

	require.NoError(t, decoder.Decode(&document), stdout)
	require.ErrorIs(t, decoder.Decode(new(any)), io.EOF, stdout)
	assert.Equal(t, 1, document.SchemaVersion)
	assert.NotNil(t, document.Folders, stdout)
	assert.NotNil(t, document.Problems, stdout)

	parsed, err := time.Parse(time.RFC3339, document.ScannedAt)
	require.NoError(t, err)
	assert.Equal(t, time.UTC, parsed.Location())

	return document
}

// found returns the type, path and status of each folder of the document.
func found(document listing) []string {
	var folders []string

	for _, folder := range document.Folders {
		folders = append(folders, folder.Types[0]+" "+folder.Path+" "+folder.Status)
	}

	return folders
}

func TestExecute_json(t *testing.T) {
	useCache(t)
	// Outside Git a Makefile project is skipped.
	root := tree(t, "pom.xml", "web/package.json", "c/Makefile", "c/build/")
	write(t, root, "target/a.jar", make([]byte, 5))
	write(t, root, "web/node_modules/m/index.js", make([]byte, 3))

	build := "make " + filepath.Join(root, "c", "build") + " skipped"
	target := "maven " + filepath.Join(root, "target") + " eligible"
	modules := "node " + filepath.Join(root, "web", "node_modules") + " eligible"
	all := []string{build, target, modules}

	tests := []struct {
		name string
		args []string
		code int
		want []string
		// totals are the build and the dependency bytes.
		totals [2]int64
	}{
		{name: "scan", args: []string{"scan", root, "--json"}, code: 2, want: all, totals: [2]int64{5, 3}},
		// Skipped folders don't change the exit code of list.
		{name: "list", args: []string{"list", "--json"}, want: all, totals: [2]int64{5, 3}},
		{
			name: "list of one type", args: []string{"list", "--json", "--type", "node"},
			want: []string{modules}, totals: [2]int64{0, 3},
		},
		{name: "list of a type with no folder", args: []string{"list", "--json", "--type", "rust"}},
		{
			name: "scan of one type", args: []string{"scan", root, "--json", "--type", "maven"},
			want: []string{target}, totals: [2]int64{5, 0},
		},
		{name: "scan with nothing to find", args: []string{"scan", tree(t), "--json"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := execute(t.Context(), tt.args...)

			require.Equal(t, tt.code, got.code, got.stderr)
			assert.Empty(t, got.stderr)

			document := decodeListing(t, got.stdout)
			assert.Equal(t, tt.want, found(document))
			totals := [2]int64{document.Totals.BuildBytes, document.Totals.DependencyBytes}
			assert.Equal(t, tt.totals, totals)

			for _, folder := range document.Folders {
				assert.Equal(t, folder.Status == "skipped", folder.Reason != nil, folder.Path)
				assert.True(t, filepath.IsAbs(folder.Path), folder.Path)
				assert.True(t, filepath.IsAbs(folder.Project), folder.Project)
				// A folder that was skipped before its walk was never measured.
				assert.Equal(t, folder.Status == "skipped", folder.LastChanged == nil, folder.Path)
			}
		})
	}

	t.Run("false is no JSON", func(t *testing.T) {
		got := execute(t.Context(), "list", "--json=false")

		require.Equal(t, 0, got.code, got.stderr)
		assert.True(t, strings.HasPrefix(got.stdout, "Scanned "), got.stdout)
	})
}

// A folder that can't be read is warned about on stderr and listed in the
// document.
func TestExecute_jsonProblems(t *testing.T) {
	useCache(t)
	root := tree(t, "ok/pom.xml", "ok/target/", "locked/")
	locked := filepath.Join(root, "locked")
	lock(t, locked)

	for _, tt := range []struct {
		name string
		args []string
		code int
	}{
		{name: "scan", args: []string{"scan", root, "--json"}, code: 2},
		{name: "list", args: []string{"list", "--json"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := execute(t.Context(), tt.args...)

			require.Equal(t, tt.code, got.code, got.stderr)
			assert.Contains(t, got.stderr, "Warning: "+locked+": ")

			document := decodeListing(t, got.stdout)
			require.Len(t, document.Problems, 1)
			assert.Equal(t, locked, document.Problems[0].Path)
			assert.Contains(t, document.Problems[0].Message, "permission denied")
		})
	}
}

// After a fatal error stdout is empty.
func TestExecute_jsonFatal(t *testing.T) {
	root := tree(t, "pom.xml", "target/")

	tests := []struct {
		name  string
		setup func(t *testing.T)
		args  []string
	}{
		{name: "missing path", args: []string{"scan", filepath.Join(root, "absent"), "--json"}},
		{name: "unknown type", args: []string{"scan", root, "--json", "--type", "cobol"}},
		{
			name: "the scan can't be saved",
			setup: func(t *testing.T) {
				t.Helper()
				create(t, useCache(t), "sapu")
			},
			args: []string{"scan", root, "--json"},
		},
		{
			name:  "nothing saved",
			setup: func(t *testing.T) { t.Helper(); useCache(t) },
			args:  []string{"list", "--json"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setup != nil {
				tt.setup(t)
			}

			got := execute(t.Context(), tt.args...)

			assert.Equal(t, 1, got.code)
			assert.Empty(t, got.stdout)
			assert.Contains(t, got.stderr, "Error: ")
		})
	}
}

func TestExecute_jsonOutputFails(t *testing.T) {
	useCache(t)
	root := tree(t, "pom.xml", "target/")

	for _, args := range [][]string{{"scan", root, "--json"}, {"list", "--json"}} {
		t.Run(args[0], func(t *testing.T) {
			var stderr bytes.Buffer

			code := cmd.Execute(t.Context(), args, brokenWriter{}, &stderr)

			assert.Equal(t, 1, code)
			assert.Contains(t, stderr.String(), "writing JSON: disk full")
		})
	}
}
