//nolint:paralleltest // Tests here set the cache folder in the environment, so they run one at a time.
package cmd

// What the user's mappings.yaml changes about the commands. These tests run
// under the TestMain of scan_test.go.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

// userConfig is a configuration folder of the test's own.
type userConfig string

// write puts data into the user's mappings file.
func (c userConfig) write(t *testing.T, data string) {
	t.Helper()

	path := mapping.UserFile(string(c))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))
}

// run runs sapu with this configuration folder, not at a terminal.
func (c userConfig) run(t *testing.T, args ...string) deleteResult {
	t.Helper()

	return userRun(t, func() (string, error) { return string(c), nil }, args...)
}

func userRun(t *testing.T, configDir func() (string, error), args ...string) deleteResult {
	t.Helper()

	var stdout, stderr bytes.Buffer

	root := newRootCmd(func() bool { return false }, configDir)
	code := execute(t.Context(), root, args, &stdout, &stderr)

	return deleteResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

// userListed maps each folder of the document, by its path below root, to its
// first type and its status.
func userListed(t *testing.T, root, stdout string) map[string]string {
	t.Helper()

	document := deleteDecode(t, stdout)
	listed := map[string]string{}

	for _, folder := range document.Folders {
		rel, err := filepath.Rel(root, folder.Path)
		require.NoError(t, err)

		listed[filepath.ToSlash(rel)] = folder.Types[0] + " " + folder.Status
	}

	return listed
}

// A new, a replacing and a disabled entry work on the next scan.
func TestScan_UserMapping(t *testing.T) {
	deleteCache(t)

	config := userConfig(t.TempDir())
	config.write(t, `
mappings:
  - name: mystack
    markers: ["mystack.json"]
    outputs: ["made"]
    require_git: false
  - name: strict
    markers: ["strict.json"]
    outputs: ["made"]
  - name: vite
    markers: ["vite.config.*"]
    outputs: ["out"]
    require_git: false
  - name: python
    enabled: false
`)

	root := deleteTree(t, map[string]int{
		"new/mystack.json": 0, "new/made/a": 1,
		"strict/strict.json": 0, "strict/made/a": 1,
		"web/vite.config.js": 0, "web/out/a": 1, "web/dist/a": 1,
		"py/pyproject.toml": 0, "py/dist/a": 1,
	})

	got := config.run(t, "scan", root, "--json")

	require.Equal(t, exitPartial, got.code, got.stderr)
	assert.Equal(t, map[string]string{
		"new/made": "mystack eligible",
		// Outside Git, as require_git is true unless said otherwise.
		"strict/made": "strict skipped",
		"web/out":     "vite eligible",
	}, userListed(t, root, got.stdout))

	list := config.run(t, "list", "--json", "--type", "mystack")
	require.Equal(t, exitOK, list.code, list.stderr)
	assert.Equal(t, map[string]string{"new/made": "mystack eligible"}, userListed(t, root, list.stdout))

	for _, args := range [][]string{
		{"scan", root, "--type", "python"},
		{"list", "--type", "python"},
		{"delete", "--yes", "--type", "python"},
	} {
		off := config.run(t, args...)

		assert.Equal(t, exitFailure, off.code)
		assert.Contains(t, off.stderr, `unknown type "python"`)
		assert.Contains(t, off.stderr, "mystack")
	}

	deleted := config.run(t, "delete", "--yes", "--type", "mystack,vite")
	require.Equal(t, exitOK, deleted.code, deleted.stderr)
	assert.NoDirExists(t, filepath.Join(root, "new", "made"))
	assert.NoDirExists(t, filepath.Join(root, "web", "out"))
	assert.DirExists(t, filepath.Join(root, "web", "dist"))
	assert.DirExists(t, filepath.Join(root, "strict", "made"))
	assert.DirExists(t, filepath.Join(root, "py", "dist"))
}

// The second check uses the mappings as they are now.
func TestDelete_mappingsChangedAfterScan(t *testing.T) {
	const marker = `markers: ["pom.xml"]`

	tests := []struct {
		name string
		// mappings are written between the scan and the deletion.
		mappings string
		args     []string
		// kept names the folder that stays, with the reason.
		kept, reason string
		gone         []string
	}{
		{
			name:     "a type of the saved scan is now off",
			mappings: "mappings:\n  - {name: node, enabled: false}\n",
			args:     []string{"--deps"},
			kept:     "web/node_modules", reason: "no longer matches any type",
			gone: []string{"a/target"},
		},
		{
			name:     "an entry no longer names the folder",
			mappings: "mappings:\n  - {name: maven, " + marker + ", outputs: [other], require_git: false}\n",
			kept:     "a/target", reason: "no longer matches any type",
		},
		{
			name:     "an entry now requires Git",
			mappings: "mappings:\n  - {name: maven, " + marker + ", outputs: [target]}\n",
			kept:     "a/target", reason: "Git",
		},
		{
			name: "an entry now calls the folder a dependency",
			mappings: "mappings:\n  - {name: maven, " + marker +
				", dependencies: [target], require_git: false}\n",
			args: []string{"--deps"},
			kept: "a/target", reason: "now holds dependencies",
			gone: []string{"web/node_modules"},
		},
		{
			// The cleaner is given the mappings of every type, not only of
			// those asked for.
			name: "a new type matches inside a folder of the saved scan",
			mappings: "mappings:\n  - {name: inner, " + marker +
				", outputs: [target/inner], require_git: false}\n",
			args: []string{"--type", "maven"},
			kept: "a/target", reason: "contains `inner`, which is not being deleted",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deleteCache(t)

			config := userConfig(t.TempDir())
			root := deleteTree(t, map[string]int{
				"a/pom.xml": 0, "a/target/inner/a.jar": 1,
				"web/package.json": 0, "web/node_modules/m/index.js": 1,
			})

			scanned := config.run(t, "scan", root)
			require.Equal(t, exitOK, scanned.code, scanned.stderr)

			config.write(t, tt.mappings)

			got := config.run(t, append([]string{"delete", "--yes", "--json"}, tt.args...)...)

			require.Equal(t, exitPartial, got.code, got.stderr)

			statuses := deleteStatuses(t, root, deleteDecode(t, got.stdout))
			assert.True(t, strings.HasPrefix(statuses[tt.kept], "skipped: "), statuses)
			assert.Contains(t, statuses[tt.kept], tt.reason)
			assert.DirExists(t, filepath.Join(root, filepath.FromSlash(tt.kept)))

			for _, name := range tt.gone {
				assert.NoDirExists(t, filepath.Join(root, filepath.FromSlash(name)))
			}
		})
	}
}

// One matched folder inside another: both are listed, the inner one is deleted
// first, and the outer one is kept while something matched inside it stays.
func TestDelete_overlappingMappings(t *testing.T) {
	const both = "mappings:\n" +
		"  - {name: site, markers: [site.json], outputs: [public], require_git: false}\n" +
		"  - {name: assets, markers: [site.json], %s: [public/build], require_git: false}\n"

	tests := []struct {
		name  string
		inner string
		args  []string
		code  int
		gone  bool
		want  map[string]string
	}{
		{
			name: "both are output", inner: "outputs", code: exitOK, gone: true,
			want: map[string]string{"public": "deleted", "public/build": "deleted"},
		},
		{
			name: "the inner one is a dependency that is kept", inner: "dependencies", code: exitPartial,
			want: map[string]string{
				"public":       "skipped: contains the dependency folder `build`, which is not being deleted",
				"public/build": "kept",
			},
		},
		{
			name: "the inner one is a dependency that goes too", inner: "dependencies",
			args: []string{"--deps"}, code: exitOK, gone: true,
			want: map[string]string{"public": "deleted", "public/build": "deleted"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deleteCache(t)

			config := userConfig(t.TempDir())
			config.write(t, strings.Replace(both, "%s", tt.inner, 1))

			root := deleteTree(t, map[string]int{"site.json": 0, "public/a": 2, "public/build/b": 3})

			scanned := config.run(t, "scan", root, "--json")
			require.Equal(t, exitOK, scanned.code, scanned.stderr)
			require.Len(t, deleteDecode(t, scanned.stdout).Folders, 2)

			got := config.run(t, append([]string{"delete", "--yes", "--json"}, tt.args...)...)

			require.Equal(t, tt.code, got.code, got.stderr)

			document := deleteDecode(t, got.stdout)
			assert.Equal(t, tt.want, deleteStatuses(t, root, document))

			if tt.gone {
				// Each byte is counted once, the inner folder's before the outer's.
				assert.Equal(t, int64(5), document.FreedBytes)
				assert.NoDirExists(t, filepath.Join(root, "public"))
			} else {
				assert.DirExists(t, filepath.Join(root, "public", "build"))
			}
		})
	}
}

// An error in mappings.yaml, or no folder to look for it in, stops every command
// before anything is scanned or deleted.
func TestCommands_unusableMappings(t *testing.T) {
	cache, root := deleteScanned(t, deleteShopFiles())
	tree, saved := deleteSnapshot(t, root), deleteSavedFile(t, cache)
	other := deleteTree(t, deleteShopFiles())

	broken := userConfig(t.TempDir())
	broken.write(t, "mappings:\n  - {name: odin}\n")

	folders := []struct {
		name      string
		configDir func() (string, error)
		want      []string
	}{
		{
			name:      "a broken file",
			configDir: func() (string, error) { return string(broken), nil },
			want:      []string{"mappings.yaml", `entry 1, mapping "odin", line 2: no markers`},
		},
		{
			name:      "no configuration folder",
			configDir: func() (string, error) { return "", errors.New("no home folder") },
			want:      []string{"finding the configuration folder: no home folder"},
		},
	}

	commands := [][]string{
		{"scan", other},
		{"list"},
		{"delete", "--yes", "--deps"},
		{"delete", "--yes", other},
		{"delete", "--dry-run"},
		{"mappings"},
	}
	for _, command := range slices.Clone(commands) {
		commands = append(commands, append(slices.Clone(command), "--json"))
	}

	for _, folder := range folders {
		t.Run(folder.name, func(t *testing.T) {
			for _, command := range commands {
				got := userRun(t, folder.configDir, command...)

				assert.Equal(t, exitFailure, got.code, command)
				assert.Empty(t, got.stdout, command)

				for _, want := range folder.want {
					assert.Contains(t, got.stderr, want, command)
				}
			}

			assert.Equal(t, tree, deleteSnapshot(t, root))
			assert.Equal(t, saved, deleteSavedFile(t, cache))
		})
	}
}

// The command is part of sapu, and reads the same file as the others.
func TestCommands_mappings(t *testing.T) {
	config := userConfig(t.TempDir())
	config.write(t, "mappings:\n  - {name: mystack, markers: [m.json], outputs: [made]}\n")

	got := config.run(t, "mappings")

	require.Equal(t, exitOK, got.code, got.stderr)
	assert.Contains(t, got.stdout, "mystack")
	assert.Contains(t, got.stdout, mapping.UserFile(string(config)))
}
