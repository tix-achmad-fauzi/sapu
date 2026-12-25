// Command runner checks sapu's built-in mappings against projects that are
// really built. For each sample it copies project/ to a temporary folder, runs
// "git init" there, runs build.sh and compares what "sapu scan --json" finds in
// the copy with expected.json. It only ever scans; it never deletes with sapu.
//
// Run it from the root of the repository:
//
//	go run ./testdata/samples/runner [-offline] [-v] [type...]
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const (
	defaultDir = "testdata/samples"
	// self is the runner's own folder below defaultDir, which is not a sample.
	self = "runner"
)

// expected is the content of a sample's expected.json.
type expected struct {
	// Unverified says why no real build has been observed; empty when one has.
	Unverified string   `json:"unverified,omitempty"`
	Folders    []folder `json:"folders"`
}

// folder holds the fields of a scanned folder that don't change between runs.
type folder struct {
	// Path is relative to the project, with "/".
	Path   string   `json:"path"`
	Types  []string `json:"types"`
	Kind   string   `json:"kind"`
	Status string   `json:"status"`
}

func (f folder) String() string {
	return fmt.Sprintf("%s types=%s kind=%s status=%s",
		f.Path, strings.Join(f.Types, ","), f.Kind, f.Status)
}

// listing is what the runner reads of the document of "sapu scan --json".
type listing struct {
	Root    string `json:"root"`
	Folders []struct {
		folder

		Reason *string `json:"reason"`
	} `json:"folders"`
	Problems []struct {
		Path    string `json:"path"`
		Message string `json:"message"`
	} `json:"problems"`
}

// runner builds and checks samples.
type runner struct {
	// dir holds one folder per sample.
	dir string
	// sapu is the program to scan with.
	sapu string
	// offline forbids the build tools to use the network.
	offline bool
	// verbose prints the output of builds that pass too.
	verbose bool
	out     io.Writer
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)

	stop()
	os.Exit(code)
}

// run is the command: it returns 0 when every sample passed, and 1 otherwise.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(self, flag.ContinueOnError)
	flags.SetOutput(stderr)

	r := runner{out: stdout}
	flags.StringVar(&r.dir, "dir", defaultDir, "the `folder` that holds the samples")
	flags.StringVar(&r.sapu, "sapu", "", "the sapu `program`; built from the current folder when empty")
	flags.BoolVar(&r.offline, "offline", false, "forbid the build tools to use the network")
	flags.BoolVar(&r.verbose, "v", false, "print the output of every build")

	if err := flags.Parse(args); err != nil {
		return 1
	}

	failed, err := r.runAll(ctx, flags.Args())
	if err != nil {
		printf(stderr, "Error: %v\n", err)

		return 1
	}

	if len(failed) > 0 {
		printf(stderr, "Failed samples: %s\n", strings.Join(failed, ", "))

		return 1
	}

	return 0
}

// printf writes a line of the report. A failure to write it changes nothing that
// the exit code says.
func printf(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

// runAll checks the samples of the types, or all of them without any, and
// returns the types that failed. One failure doesn't stop the others.
func (r runner) runAll(ctx context.Context, types []string) ([]string, error) {
	if len(types) == 0 {
		var err error
		if types, err = sampleTypes(r.dir); err != nil {
			return nil, err
		}
	}

	if r.sapu == "" {
		tmp, err := os.MkdirTemp("", "sapu-runner-")
		if err != nil {
			return nil, fmt.Errorf("making a folder for sapu: %w", err)
		}
		defer r.remove(tmp)

		if r.sapu, err = r.buildSapu(ctx, tmp); err != nil {
			return nil, err
		}
	}

	var failed []string

	for _, name := range types {
		unverified, err := r.check(ctx, name)

		switch {
		case err != nil:
			failed = append(failed, name)

			printf(r.out, "FAIL %s: %v\n", name, err)
		case unverified != "":
			printf(r.out, "PASS %s (expected.json was marked unverified: %s)\n", name, unverified)
		default:
			printf(r.out, "PASS %s\n", name)
		}
	}

	return failed, nil
}

// sampleTypes returns the names of the samples in dir.
func sampleTypes(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("listing the samples: %w", err)
	}

	var types []string

	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != self {
			types = append(types, entry.Name())
		}
	}

	if len(types) == 0 {
		return nil, fmt.Errorf("no samples in %s", dir)
	}

	return types, nil
}

// buildSapu compiles the sapu of the current folder into dir. It keeps the
// caller's home folder, where Go's module cache is.
func (r runner) buildSapu(ctx context.Context, dir string) (string, error) {
	program := filepath.Join(dir, "sapu")
	if runtime.GOOS == "windows" {
		program += ".exe"
	}

	build := exec.CommandContext(ctx, "go", "build", "-o", program, ".") //nolint:gosec // program is in a folder we made
	if r.offline {
		build.Env = append(os.Environ(), "GOPROXY=off", "GOTOOLCHAIN=local")
	}

	if output, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("building sapu: %w\n%s", err, output)
	}

	return program, nil
}

// check builds one sample in a temporary folder and compares what sapu finds
// there with the sample's expected.json, whose unverified note it returns.
func (r runner) check(ctx context.Context, name string) (string, error) {
	sample, err := filepath.Abs(filepath.Join(r.dir, name))
	if err != nil {
		return "", fmt.Errorf("finding the sample: %w", err)
	}

	want, err := readExpected(filepath.Join(sample, "expected.json"))
	if err != nil {
		return "", err
	}

	tmp, err := os.MkdirTemp("", "sapu-sample-")
	if err != nil {
		return "", fmt.Errorf("making a temporary folder: %w", err)
	}
	defer r.remove(tmp)

	project := filepath.Join(tmp, name)
	if err := copyTree(filepath.Join(sample, "project"), project); err != nil {
		return "", fmt.Errorf("copying the project: %w", err)
	}

	// Otherwise the folder would prove nothing about the build.
	for _, f := range want.Folders {
		if _, err := os.Lstat(filepath.Join(project, filepath.FromSlash(f.Path))); !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("%s exists before the build", f.Path)
		}
	}

	if err := r.build(ctx, filepath.Join(sample, "build.sh"), project); err != nil {
		return "", err
	}

	found, err := r.scan(ctx, project, filepath.Join(tmp, "home"))
	if err != nil {
		return "", err
	}

	return want.Unverified, compare(want.Folders, found)
}

// remove deletes a temporary folder that the runner made.
func (r runner) remove(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		printf(r.out, "Warning: removing %s: %v\n", dir, err)
	}
}

func readExpected(path string) (expected, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the sample the caller named
	if err != nil {
		return expected{}, fmt.Errorf("reading expected.json: %w", err)
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	// A misspelled field would otherwise be a check that never happens.
	decoder.DisallowUnknownFields()

	var want expected
	if err := decoder.Decode(&want); err != nil {
		return expected{}, fmt.Errorf("reading %s: %w", path, err)
	}

	if len(want.Folders) == 0 {
		return expected{}, fmt.Errorf("%s lists no folders", path)
	}

	return want, nil
}

// copyTree copies the folders and regular files of src to the new folder dst.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		target := filepath.Join(dst, rel)

		switch {
		case entry.IsDir():
			return os.MkdirAll(target, 0o750)
		case entry.Type().IsRegular():
			return copyFile(path, target)
		default:
			return fmt.Errorf("%s is not a regular file or folder", path)
		}
	})
}

func copyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}

	data, err := os.ReadFile(src) //nolint:gosec // a file of the sample
	if err != nil {
		return err
	}

	return os.WriteFile(dst, data, info.Mode().Perm()) //nolint:gosec // dst is below our temporary folder
}

// build makes project a Git repository and runs the build script in it.
func (r runner) build(ctx context.Context, script, project string) error {
	env := gitIsolated(os.Environ())
	env = append(env, "GOWORK=off")

	if r.offline {
		env = append(env, offlineEnv()...)
	}

	git := exec.CommandContext(ctx, "git", "init", "--quiet")
	git.Dir, git.Env = project, env

	if output, err := git.CombinedOutput(); err != nil {
		return fmt.Errorf("git init: %w\n%s", err, output)
	}

	build := exec.CommandContext(ctx, "bash", script) //nolint:gosec // running the sample's script is the point
	build.Dir, build.Env = project, env

	output, err := build.CombinedOutput()
	if err != nil {
		return fmt.Errorf("the build failed: %w\n%s", err, output)
	}

	if r.verbose {
		printf(r.out, "%s", output)
	}

	return nil
}

// offlineEnv are the settings that keep each build tool off the network.
// Build scripts read SAMPLE_OFFLINE for a tool that has only an option.
func offlineEnv() []string {
	return []string{
		"SAMPLE_OFFLINE=1",
		"MAVEN_ARGS=-o",
		"CARGO_NET_OFFLINE=true",
		"npm_config_offline=true",
		"GOPROXY=off",
		"GOTOOLCHAIN=local",
		"COMPOSER_DISABLE_NETWORK=1",
		"PIP_NO_INDEX=1",
		"UV_OFFLINE=1",
		"UV_PYTHON_DOWNLOADS=never",
	}
}

// gitIsolated removes the caller's Git settings from env.
func gitIsolated(env []string) []string {
	env = slices.DeleteFunc(slices.Clone(env), func(v string) bool {
		return strings.HasPrefix(v, "GIT_")
	})

	return append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
}

// scan returns what sapu finds in project, with home as its home folder, so
// that the user's mappings and saved scan are neither read nor written.
func (r runner) scan(ctx context.Context, project, home string) ([]folder, error) {
	scan := exec.CommandContext(ctx, r.sapu, "scan", "--json", project) //nolint:gosec // the sapu the caller named

	scan.Env = append(gitIsolated(os.Environ()),
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, "config"),
		"XDG_CACHE_HOME="+filepath.Join(home, "cache"),
		"USERPROFILE="+home,
		"AppData="+filepath.Join(home, "config"),
		"LocalAppData="+filepath.Join(home, "cache"),
	)

	var stdout, stderr bytes.Buffer

	scan.Stdout, scan.Stderr = &stdout, &stderr

	// Exit code 2 means that folders were skipped, which the comparison judges.
	var exit *exec.ExitError
	if err := scan.Run(); err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 2) {
		return nil, fmt.Errorf("sapu scan: %w\n%s", err, stderr.String())
	}

	return readListing(stdout.Bytes())
}

// readListing returns the folders of the document of "sapu scan --json".
func readListing(data []byte) ([]folder, error) {
	var document listing
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("reading the output of sapu: %w", err)
	}

	if len(document.Problems) > 0 {
		return nil, fmt.Errorf("sapu reported problems: %+v", document.Problems)
	}

	folders := make([]folder, 0, len(document.Folders))

	for _, found := range document.Folders {
		rel, err := filepath.Rel(document.Root, found.Path)
		if err != nil {
			return nil, fmt.Errorf("reading the output of sapu: %w", err)
		}

		f := found.folder
		f.Path = filepath.ToSlash(rel)

		if found.Reason != nil {
			f.Status += " (" + *found.Reason + ")"
		}

		folders = append(folders, f)
	}

	return folders, nil
}

// compare reports every missing, unexpected and different folder.
func compare(want, got []folder) error {
	found := make(map[string]folder, len(got))
	for _, f := range got {
		found[f.Path] = f
	}

	var differences []string

	for _, w := range want {
		g, ok := found[w.Path]

		switch {
		case !ok:
			differences = append(differences, "missing:    "+w.String())
		case !same(w, g):
			differences = append(differences, "want:       "+w.String(), "got:        "+g.String())
		}

		delete(found, w.Path)
	}

	for _, g := range got {
		if _, ok := found[g.Path]; ok {
			differences = append(differences, "unexpected: "+g.String())
		}
	}

	if len(differences) > 0 {
		return fmt.Errorf("the scan differs from expected.json:\n  %s", strings.Join(differences, "\n  "))
	}

	return nil
}

// same reports whether two folders agree. The order of the types is the order
// of the mappings, so it is compared too.
func same(a, b folder) bool {
	return a.Path == b.Path && slices.Equal(a.Types, b.Types) && a.Kind == b.Kind && a.Status == b.Status
}
