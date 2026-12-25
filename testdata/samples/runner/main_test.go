package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// write makes the files of a tree below dir, and their folders.
func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
}

// buildProgram compiles the repository's sapu once for the end-to-end tests.
func buildProgram(t *testing.T) string {
	t.Helper()

	program := filepath.Join(t.TempDir(), "sapu")
	if runtime.GOOS == "windows" {
		program += ".exe"
	}

	build := exec.CommandContext(t.Context(), "go", "build", "-o", program, "../../..") //nolint:gosec // a folder of the test
	output, err := build.CombinedOutput()
	require.NoError(t, err, string(output))

	return program
}

const (
	// A fake build of a Makefile project: the runner can't tell, which is why
	// no real sample may be written like this.
	fakeBuild    = "set -euo pipefail\nmkdir build\necho x > build/out\n"
	wantBuild    = `{"folders": [{"path": "build", "types": ["make"], "kind": "build", "status": "eligible"}]}`
	wantTwoBuild = `{"folders": [
		{"path": "build", "types": ["make"], "kind": "build", "status": "eligible"},
		{"path": "obj", "types": ["make"], "kind": "build", "status": "eligible"}]}`
)

// sample makes a sample folder with a Makefile project.
func sample(t *testing.T, dir, name, build, want string) {
	t.Helper()

	write(t, filepath.Join(dir, name), map[string]string{
		"project/Makefile":   "all:\n",
		"project/.gitignore": "/build/\n/obj/\n",
		"build.sh":           build,
		"expected.json":      want,
	})
}

func TestRun_samples(t *testing.T) {
	t.Parallel()

	program := buildProgram(t)

	tests := []struct {
		name  string
		build string
		want  string
		code  int
		out   []string
	}{
		{name: "as expected", build: fakeBuild, want: wantBuild, out: []string{"PASS make\n"}},
		{
			name:  "unverified",
			build: fakeBuild,
			want: `{"unverified": "no tool", "folders": [
				{"path": "build", "types": ["make"], "kind": "build", "status": "eligible"}]}`,
			out: []string{"PASS make (expected.json was marked unverified: no tool)\n"},
		},
		{
			name: "failing build", build: "echo broken\nexit 3\n", want: wantBuild, code: 1,
			out: []string{"FAIL make: the build failed: exit status 3\nbroken\n"},
		},
		{
			name: "missing folder", build: fakeBuild, want: wantTwoBuild, code: 1,
			out: []string{"missing:    obj types=make kind=build status=eligible"},
		},
		{
			name: "unexpected folder", build: fakeBuild + "mkdir obj\n", want: wantBuild, code: 1,
			out: []string{"unexpected: obj types=make kind=build status=eligible"},
		},
		{
			name: "wrong type", build: fakeBuild, code: 1,
			want: `{"folders": [{"path": "build", "types": ["cmake"], "kind": "build", "status": "eligible"}]}`,
			out: []string{
				"want:       build types=cmake kind=build status=eligible",
				"got:        build types=make kind=build status=eligible",
			},
		},
		{
			// Nothing ignores the folder's file, so sapu must keep it.
			name: "skipped folder", build: fakeBuild + "rm .gitignore\n", want: wantBuild, code: 1,
			out: []string{"got:        build types=make kind=build status=skipped ("},
		},
		{
			// The project is gone, so there is nothing to scan.
			name: "sapu fails", build: "mv \"$PWD\" \"$PWD.gone\"\n",
			want: wantBuild, code: 1, out: []string{"FAIL make: sapu scan: exit status 1"},
		},
		{
			name: "broken expected.json", build: fakeBuild, want: `{"folder": []}`, code: 1,
			out: []string{`unknown field "folder"`},
		},
		{
			name: "no folders", build: fakeBuild, want: `{"folders": []}`, code: 1,
			out: []string{"lists no folders"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			sample(t, dir, "make", tt.build, tt.want)

			var stdout, stderr bytes.Buffer

			code := run(t.Context(), []string{"-offline", "-dir", dir, "-sapu", program}, &stdout, &stderr)

			assert.Equal(t, tt.code, code, stdout.String())

			for _, want := range tt.out {
				assert.Contains(t, stdout.String(), want)
			}

			if tt.code != 0 {
				assert.Equal(t, "Failed samples: make\n", stderr.String())
			}
		})
	}
}

// One failure doesn't hide the samples after it, and -v shows a build's output.
func TestRun_several(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	sample(t, dir, "a", "exit 1\n", wantBuild)
	sample(t, dir, "b", "echo building\n"+fakeBuild, wantBuild)
	// Not a sample, though it is a folder.
	write(t, dir, map[string]string{"runner/main.go": "package main\n"})

	var stdout, stderr bytes.Buffer

	code := run(t.Context(), []string{"-v", "-dir", dir, "-sapu", buildProgram(t)}, &stdout, &stderr)

	assert.Equal(t, 1, code)
	assert.Contains(t, stdout.String(), "FAIL a: the build failed")
	assert.Contains(t, stdout.String(), "building\nPASS b\n")
	assert.Equal(t, "Failed samples: a\n", stderr.String())
}

// Without -sapu, the runner builds the one of the current folder.
func TestRun_buildsSapu(t *testing.T) {
	dir := t.TempDir()
	sample(t, dir, "make", fakeBuild, wantBuild)
	t.Chdir("../../..")

	var stdout, stderr bytes.Buffer

	code := run(t.Context(), []string{"-offline", "-dir", dir}, &stdout, &stderr)

	assert.Equal(t, 0, code, stderr.String())
	assert.Equal(t, "PASS make\n", stdout.String())
}

func TestRun_errors(t *testing.T) {
	t.Parallel()

	empty := t.TempDir()

	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "unknown flag", args: []string{"-nope"}, want: "flag provided but not defined"},
		{name: "no folder", args: []string{"-dir", filepath.Join(empty, "none")}, want: "listing the samples"},
		{name: "no samples", args: []string{"-dir", empty}, want: "no samples in"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer

			code := run(t.Context(), tt.args, &stdout, &stderr)

			assert.Equal(t, 1, code)
			assert.Contains(t, stdout.String()+stderr.String(), tt.want)
		})
	}
}

// There is no program to build in an empty folder.
func TestRun_noSapuToBuild(t *testing.T) {
	t.Chdir(t.TempDir())

	var stdout, stderr bytes.Buffer

	code := run(t.Context(), []string{"-offline", "make"}, &stdout, &stderr)

	assert.Equal(t, 1, code)
	assert.Contains(t, stderr.String(), "Error: building sapu")
}

func TestCheck_outputBeforeBuild(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	sample(t, dir, "make", fakeBuild, wantBuild)
	write(t, dir, map[string]string{"make/project/build/left": "x"})

	_, err := runner{dir: dir, out: &bytes.Buffer{}}.check(t.Context(), "make")

	require.EqualError(t, err, "build exists before the build")
}

func TestCheck_missingFiles(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write(t, dir, map[string]string{"make/expected.json": wantBuild})
	r := runner{dir: dir, out: &bytes.Buffer{}}

	_, err := r.check(t.Context(), "none")
	require.ErrorContains(t, err, "reading expected.json")

	_, err = r.check(t.Context(), "make")
	require.ErrorContains(t, err, "copying the project")
}

func TestCopyTree(t *testing.T) {
	t.Parallel()

	src := t.TempDir()
	write(t, src, map[string]string{"a/b.txt": "b"})

	dst := filepath.Join(t.TempDir(), "copy")
	require.NoError(t, copyTree(src, dst))

	data, err := os.ReadFile(filepath.Join(dst, "a", "b.txt")) //nolint:gosec // a folder of the test
	require.NoError(t, err)
	assert.Equal(t, "b", string(data))

	if err := os.Symlink("a", filepath.Join(src, "link")); err != nil {
		t.Skip("symbolic links are not available")
	}

	require.ErrorContains(t, copyTree(src, filepath.Join(t.TempDir(), "copy")), "not a regular file or folder")
}

func TestReadListing(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	quoted := func(path string) string {
		return `"` + filepath.ToSlash(path) + `"`
	}

	tests := []struct {
		name    string
		data    string
		want    []folder
		wantErr string
	}{
		{
			name: "relative paths with slashes, and the reason of a skip",
			data: `{"root": ` + quoted(root) + `, "problems": [], "folders": [
				{"path": ` + quoted(filepath.Join(root, "public", "build")) + `, "types": ["laravel"],
				 "kind": "build", "status": "skipped", "reason": "tracked", "size_bytes": 1}]}`,
			want: []folder{{
				Path: "public/build", Types: []string{"laravel"}, Kind: "build", Status: "skipped (tracked)",
			}},
		},
		{name: "not JSON", data: "no", wantErr: "reading the output of sapu"},
		{
			name:    "problems",
			data:    `{"problems": [{"path": "/p", "message": "denied"}]}`,
			wantErr: "sapu reported problems",
		},
		{
			name:    "a path outside any root",
			data:    `{"root": "relative", "folders": [{"path": ` + quoted(root) + `}]}`,
			wantErr: "reading the output of sapu",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := readListing([]byte(tt.data))

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGitIsolated(t *testing.T) {
	t.Parallel()

	got := gitIsolated([]string{"PATH=/bin", "GIT_DIR=/repo/.git", "GIT_WORK_TREE=/repo"})

	assert.Equal(t, []string{"PATH=/bin", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"}, got)
}
