package cmd_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/cmd"
)

const nothingFound = "No build output or dependency folders found.\n"

// testHome is the home folder of every test, which holds its cache folder.
var testHome string

// cacheVariables are read for the home, cache and configuration folders, one set
// per platform.
var cacheVariables = []string{"HOME", "USERPROFILE", "XDG_CACHE_HOME", "LocalAppData", "AppData"}

// TestMain keeps every test away from the developer's home, cache, configuration
// and Git settings.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "sapu-home-")
	if err != nil {
		panic(err)
	}

	testHome = home

	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); strings.HasPrefix(name, "GIT_") {
			if err := os.Unsetenv(name); err != nil {
				panic(err)
			}
		}
	}

	settings := map[string]string{
		"XDG_CONFIG_HOME":     home,
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
	}
	for _, name := range cacheVariables {
		settings[name] = home
	}

	for name, value := range settings {
		if err := os.Setenv(name, value); err != nil {
			panic(err)
		}
	}

	code := m.Run()

	if err := os.RemoveAll(home); err != nil {
		panic(err)
	}

	os.Exit(code)
}

// tree creates a temporary folder holding the given files and returns its path
// with links resolved. A name ending in "/" is a folder.
func tree(t *testing.T, names ...string) string {
	t.Helper()

	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	create(t, root, names...)

	return root
}

func create(t *testing.T, root string, names ...string) {
	t.Helper()

	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))

		if strings.HasSuffix(name, "/") {
			require.NoError(t, os.MkdirAll(path, 0o750))

			continue
		}

		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, nil, 0o600))
	}
}

// mixedTree is a Maven project with a Vite module and a Node.js module inside.
func mixedTree(t *testing.T) string {
	t.Helper()

	return tree(t,
		"pom.xml", "target/",
		"web/vite.config.ts", "web/package.json", "web/dist/", "web/node_modules/",
	)
}

// shopTree is the shop/ project of docs/PRD.md, with a payment module that
// declares modules itself, next to a project of its own. The folders hold as many
// bytes as docs/v3/TECH.md gives them megabytes.
func shopTree(t *testing.T) string {
	t.Helper()

	root := tree(t,
		"shop/order-service/pom.xml", "shop/payment/payment-api/pom.xml",
		"shop/web/vite.config.ts", "shop/web/package.json",
		"parser/Cargo.toml",
	)

	// Only these two declare modules.
	for _, name := range []string{"shop/pom.xml", "shop/payment/pom.xml"} {
		write(t, root, name, []byte("<project><modules></modules></project>"))
	}

	for name, size := range map[string]int{
		"shop/target/a.jar":                      210,
		"shop/order-service/target/a.jar":        120,
		"shop/payment/payment-api/target/a.jar":  60,
		"shop/web/dist/app.js":                   22,
		"shop/web/node_modules/vite/package.txt": 5,
		"parser/target/parser":                   96,
	} {
		write(t, root, name, make([]byte, size))
	}

	return root
}

func write(t *testing.T, root, name string, data []byte) {
	t.Helper()

	path := filepath.Join(root, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, data, 0o600))
}

// shopTable is the table of shopTree at root, scanned within the last minute.
func shopTable(root string) string {
	at := func(name string) string { return filepath.Join(root, filepath.FromSlash(name)) }
	below := filepath.FromSlash

	return strings.Join([]string{
		"BUILD OUTPUT",
		"TYPE      SIZE      LAST CHANGED   PATH",
		"          412 B                    " + at("shop") + " (4 folders)",
		"maven     210 B     just now         target",
		"maven     120 B     just now         " + below("order-service/target"),
		"maven     60 B      just now         " + below("payment/payment-api/target"),
		"vite      22 B      just now         " + below("web/dist"),
		"rust      96 B      just now       " + at("parser/target"),
		"TOTAL     508 B",
		"",
		"DEPENDENCIES (kept unless you choose to delete them)",
		"TYPE      SIZE      LAST CHANGED   PATH",
		"node      5 B       just now       " + at("shop/web/node_modules"),
		"TOTAL     5 B",
	}, "\n") + "\n"
}

type run struct {
	code           int
	stdout, stderr string
}

func execute(ctx context.Context, args ...string) run {
	var stdout, stderr bytes.Buffer

	code := cmd.Execute(ctx, args, &stdout, &stderr)

	return run{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

// executeIn is execute with another configuration folder.
func executeIn(ctx context.Context, config string, args ...string) run {
	var stdout, stderr bytes.Buffer

	code := cmd.ExecuteIn(ctx, config, args, &stdout, &stderr)

	return run{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

// columnGap separates the columns of the table.
var columnGap = regexp.MustCompile(` {3,}`)

// rows returns the type and path of every folder listed as deletable.
func rows(stdout string) []string {
	var found []string

	for line := range strings.SplitSeq(stdout, "\n") {
		// TYPE, SIZE, LAST CHANGED and PATH.
		if cells := columnGap.Split(line, -1); len(cells) == 4 && cells[0] != "TYPE" {
			found = append(found, cells[0]+" "+cells[3])
		}
	}

	return found
}

func TestExecute_scan(t *testing.T) {
	t.Parallel()

	root := mixedTree(t)
	target := "maven " + filepath.Join(root, "target")
	dist := "vite " + filepath.Join(root, "web", "dist")
	modules := "node " + filepath.Join(root, "web", "node_modules")

	tests := []struct {
		name string
		args []string
		want []string
	}{
		{name: "maven and vite tree", args: []string{"scan", root}, want: []string{target, dist, modules}},
		{name: "one type", args: []string{"scan", root, "--type", "maven"}, want: []string{target}},
		{name: "two types", args: []string{"scan", "--type", "maven,vite", root}, want: []string{target, dist}},
		{
			name: "repeated flag",
			args: []string{"scan", root, "--type", "vite", "--type", "node"},
			want: []string{dist, modules},
		},
		{
			name: "lists in repeated flags",
			args: []string{"scan", root, "--type=maven,vite", "--type", "node"},
			want: []string{target, dist, modules},
		},
		{name: "type with no match", args: []string{"scan", root, "--type", "rust"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := execute(t.Context(), tt.args...)

			require.Equal(t, 0, got.code, got.stderr)
			assert.Empty(t, got.stderr)
			assert.Equal(t, tt.want, rows(got.stdout))

			if tt.want == nil {
				assert.Equal(t, nothingFound, got.stdout)
			}
		})
	}
}

// Modules are shown under their root project, whatever their depth and stack.
func TestExecute_scanGroupsModules(t *testing.T) {
	t.Parallel()

	root := shopTree(t)

	got := execute(t.Context(), "scan", root)

	require.Equal(t, 0, got.code, got.stderr)
	assert.Empty(t, got.stderr)
	assert.Equal(t, shopTable(root), got.stdout)
}

// The search starts at the given path, so a root above it groups nothing.
func TestExecute_scanInsideAProject(t *testing.T) {
	t.Parallel()

	root := shopTree(t)

	got := execute(t.Context(), "scan", filepath.Join(root, "shop", "web"))

	require.Equal(t, 0, got.code, got.stderr)
	assert.Equal(t, []string{
		"vite " + filepath.Join(root, "shop", "web", "dist"),
		"node " + filepath.Join(root, "shop", "web", "node_modules"),
	}, rows(got.stdout))
}

// A folder of several types is listed when any of them is selected, and stays as
// cautious as the strictest of them.
func TestExecute_scanTypeOfSharedFolder(t *testing.T) {
	t.Parallel()

	root := tree(t, "composer.json", "go.mod", "vendor/")

	for _, name := range []string{"php", "go"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := execute(t.Context(), "scan", root, "--type", name)

			require.Equal(t, 2, got.code, got.stderr)
			assert.Empty(t, got.stderr)
			assert.Equal(t, "SKIPPED\n"+filepath.Join(root, "vendor")+
				"   outside Git, and one of `php`, `go` has no fixed output folder\n", got.stdout)
		})
	}
}

func TestExecute_scanFailures(t *testing.T) {
	t.Parallel()

	root := tree(t, "pom.xml", "target/")

	const validTypes = "valid types are maven, gradle, rust, dotnet, zig, nextjs, nuxt, vite, angular, " +
		"laravel, flutter, python, node, php, go, cmake, meson, make, vcpkg, odin"

	tests := []struct {
		name string
		args []string
		want []string
	}{
		{name: "two paths", args: []string{"scan", root, root}, want: []string{"accepts at most 1 arg(s)"}},
		{name: "empty path", args: []string{"scan", ""}, want: []string{"no folder to scan"}},
		{name: "missing path", args: []string{"scan", filepath.Join(root, "absent")}, want: []string{"resolving", "absent"}},
		{name: "file as path", args: []string{"scan", filepath.Join(root, "pom.xml")}, want: []string{"pom.xml is not a folder"}},
		{
			name: "unknown type",
			args: []string{"scan", root, "--type", "maven,cobol"},
			want: []string{`unknown type "cobol"`, validTypes},
		},
		{name: "empty type", args: []string{"scan", root, "--type", ""}, want: []string{`unknown type ""`, validTypes}},
		{
			name: "empty type after a valid one",
			args: []string{"scan", root, "--type", "maven", "--type", ""},
			want: []string{`unknown type ""`, validTypes},
		},
		{name: "trailing comma", args: []string{"scan", root, "--type", "maven,"}, want: []string{`unknown type ""`, validTypes}},
		{
			name: "line break before a known type",
			args: []string{"scan", root, "--type", "maven\ngradle"},
			want: []string{`unknown type "maven\ngradle"`, validTypes},
		},
		{
			name: "line break before an unknown type",
			args: []string{"scan", root, "--type", "maven\ncobol"},
			want: []string{`unknown type "maven\ncobol"`, validTypes},
		},
		{name: "type without a value", args: []string{"scan", "--type"}, want: []string{"flag needs an argument"}},
		{
			name: "control characters in the path",
			args: []string{"scan", filepath.Join(root, "a\x1b[2J\nb")},
			want: []string{`a\x1b[2J\nb`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := execute(t.Context(), tt.args...)

			assert.Equal(t, 1, got.code)
			assert.Empty(t, got.stdout)
			assert.True(t, strings.HasPrefix(got.stderr, "Error: "), got.stderr)
			assert.Equal(t, 1, strings.Count(got.stderr, "\n"), got.stderr)
			assert.NotContains(t, got.stderr, "\x1b")

			for _, want := range tt.want {
				assert.Contains(t, got.stderr, want)
			}
		})
	}
}

func TestExecute_scanCancelled(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	got := execute(ctx, "scan", tree(t, "pom.xml", "target/"))

	assert.Equal(t, 1, got.code)
	assert.Empty(t, got.stdout)
	assert.Contains(t, got.stderr, context.Canceled.Error())
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestExecute_scanOutputFails(t *testing.T) {
	t.Parallel()

	var stderr bytes.Buffer

	code := cmd.Execute(t.Context(), []string{"scan", tree(t)}, brokenWriter{}, &stderr)

	assert.Equal(t, 1, code)
	assert.Contains(t, stderr.String(), "disk full")
}

// skipWithoutPermissions skips a test that needs a folder to be unreadable.
func skipWithoutPermissions(t *testing.T) {
	t.Helper()

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("folder permissions don't stop this user from reading")
	}
}

// lock takes away every permission on a folder until the test ends.
func lock(t *testing.T, dir string) {
	t.Helper()
	skipWithoutPermissions(t)

	require.NoError(t, os.Chmod(dir, 0))
	t.Cleanup(func() { assert.NoError(t, os.Chmod(dir, 0o700)) }) //nolint:gosec // restores a test folder
}

func TestExecute_scanUnreadableRoot(t *testing.T) {
	t.Parallel()

	root := tree(t, "locked/pom.xml", "locked/target/")
	locked := filepath.Join(root, "locked")
	lock(t, locked)

	got := execute(t.Context(), "scan", locked)

	assert.Equal(t, 1, got.code)
	assert.Empty(t, got.stdout)
	assert.Contains(t, got.stderr, "permission denied")
}

func TestExecute_scanUnreadableFolder(t *testing.T) {
	t.Parallel()
	// Before the tree is made: Windows allows no control character in a name.
	skipWithoutPermissions(t)

	root := tree(t, "ok/pom.xml", "ok/target/", "locked\x1bname/")
	locked := filepath.Join(root, "locked\x1bname")

	lock(t, locked)

	got := execute(t.Context(), "scan", root)

	assert.Equal(t, 2, got.code)
	assert.Equal(t, []string{"maven " + filepath.Join(root, "ok", "target")}, rows(got.stdout))
	assert.Contains(t, got.stderr, "Warning: "+filepath.Join(root, `locked\x1bname`)+": ")
	assert.Contains(t, got.stderr, "permission denied")
	assert.NotContains(t, got.stderr, "\x1b")
	assert.NotContains(t, got.stderr, "Error:")
}

func TestExecute_scanCurrentFolder(t *testing.T) {
	root := tree(t, "pom.xml", "target/")
	t.Chdir(root)

	got := execute(t.Context(), "scan")

	require.Equal(t, 0, got.code, got.stderr)
	assert.Equal(t, []string{"maven " + filepath.Join(root, "target")}, rows(got.stdout))
}

func TestExecute_scanHome(t *testing.T) {
	root := tree(t, "home/p/pom.xml", "home/p/target/")
	home := filepath.Join(root, "home")
	link := filepath.Join(root, "link")
	target := filepath.Join(home, "p", "target")

	tests := []struct {
		name string
		home string
		link bool
		want string
	}{
		{name: "path below home", home: home, want: filepath.Join("~", "p", "target")},
		{name: "home behind a link", home: link, link: true, want: filepath.Join("~", "p", "target")},
		{name: "home not set", home: "", want: target},
		{name: "home does not exist", home: filepath.Join(root, "absent"), want: target},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.link {
				if err := os.Symlink(home, link); err != nil {
					t.Skipf("symbolic links are not available: %v", err)
				}
			}

			// Without a home, a platform may have no configuration folder.
			config := t.TempDir()

			t.Setenv("HOME", tt.home)
			t.Setenv("USERPROFILE", tt.home)

			got := executeIn(t.Context(), config, "scan", filepath.Join(home, "p"))

			if tt.home != "" {
				require.Equal(t, 0, got.code, got.stderr)
			}

			assert.Equal(t, []string{"maven " + tt.want}, rows(got.stdout))
		})
	}
}
