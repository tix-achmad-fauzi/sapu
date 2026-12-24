package scanner_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/cleaner"
	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

// shape is the content of a generated folder: packages, each with a few files at
// its top, in lib and in lib/internal.
type shape struct {
	packages int
	// top, lib and internal are the numbers of files at each level.
	top, lib, internal int
}

var (
	buildOutput   = shape{packages: 8, top: 3, lib: 4, internal: 3}
	heavyModules  = shape{packages: 150, top: 3, lib: 5, internal: 4}
	lightModules  = shape{packages: 20, top: 3, lib: 5, internal: 4}
	environment   = shape{packages: 60, top: 2, lib: 5, internal: 3}
	vendorFolders = shape{packages: 20, top: 2, lib: 5, internal: 3}
)

// stack is a kind of project.
type stack struct {
	name    string
	count   int
	markers []string
	// folders are the folders that sapu is expected to find.
	folders map[string]shape
}

// stacks add up to 200 projects.
var stacks = []stack{
	{name: "maven", count: 40, markers: []string{"pom.xml"}, folders: map[string]shape{"target": buildOutput}},
	{name: "gradle", count: 20, markers: []string{"build.gradle"}, folders: map[string]shape{"build": buildOutput}},
	{name: "node-heavy", count: 25, markers: []string{"package.json"}, folders: map[string]shape{"node_modules": heavyModules}},
	{name: "node", count: 5, markers: []string{"package.json"}, folders: map[string]shape{"node_modules": lightModules}},
	{
		name: "vite", count: 20, markers: []string{"package.json", "vite.config.ts"},
		folders: map[string]shape{"node_modules": lightModules, "dist": buildOutput},
	},
	{name: "rust", count: 15, markers: []string{"Cargo.toml"}, folders: map[string]shape{"target": buildOutput}},
	{
		name: "python", count: 15, markers: []string{"pyproject.toml"},
		folders: map[string]shape{".venv": environment, "dist": buildOutput},
	},
	{
		name: "go", count: 20, markers: []string{"go.mod"},
		folders: map[string]shape{"vendor": vendorFolders, "bin": buildOutput},
	},
	{name: "cmake", count: 10, markers: []string{"CMakeLists.txt"}, folders: map[string]shape{"build": buildOutput}},
	{
		name: "dotnet", count: 15, markers: []string{"App.csproj"},
		folders: map[string]shape{"bin": buildOutput, "obj": buildOutput},
	},
	{name: "php", count: 15, markers: []string{"composer.json"}, folders: map[string]shape{"vendor": vendorFolders}},
}

// The extra projects whose folder is skipped, by why.
const (
	notIgnored = 10
	tracked    = 5
	nested     = 5
)

// workspace is a generated tree and what a scan of it should find.
type workspace struct {
	root                  string
	projects, files, dirs int
	folders, skipped      int
	repositories          int
}

func BenchmarkScan200(b *testing.B) {
	isolateGit(b)

	ws := generate(b)

	mappings, err := mapping.BuiltIn()
	require.NoError(b, err)

	version, err := exec.CommandContext(b.Context(), "git", "--version").Output()
	require.NoError(b, err)

	program, err := exec.LookPath("git")
	require.NoError(b, err)

	b.Logf("%s at %s", strings.TrimSpace(string(version)), program)
	b.Logf("%d projects, %d repositories, %d files, %d folders; %d matches, %d of them skipped",
		ws.projects, ws.repositories, ws.files, ws.dirs, ws.folders, ws.skipped)

	benchmarks := []struct {
		name    string
		checker scanner.Checker
		skipped int
	}{
		{name: "full", checker: cleaner.New(), skipped: ws.skipped},
		// The two below leave out Git, then measuring too, to show where the
		// time goes.
		{name: "without-git", checker: measureOnly{}},
		{name: "walk-only", checker: acceptAll{}},
	}

	for _, bench := range benchmarks {
		b.Run(bench.name, func(b *testing.B) {
			options := scanner.Options{Mappings: mappings, Checker: bench.checker}

			// Untimed: it warms the file cache, and shows that the scan does
			// what is being timed. A Git that fails would be much faster.
			result, err := scanner.Scan(b.Context(), ws.root, options)
			require.NoError(b, err)
			requireResult(b, ws, bench.skipped, result)

			for b.Loop() {
				result, err = scanner.Scan(b.Context(), ws.root, options)
				require.NoError(b, err)
			}

			requireResult(b, ws, bench.skipped, result)
		})
	}
}

// BenchmarkWalk measures a scan that has little to check: nearly all of its
// folders lie outside the matches, so the time goes into walking them.
func BenchmarkWalk(b *testing.B) {
	ws := generateSources(b)

	mappings, err := mapping.BuiltIn()
	require.NoError(b, err)

	b.Logf("%d projects, %d files, %d folders; %d matches", ws.projects, ws.files, ws.dirs, ws.folders)

	options := scanner.Options{Mappings: mappings, Checker: acceptAll{}}

	// Untimed: it warms the file cache.
	result, err := scanner.Scan(b.Context(), ws.root, options)
	require.NoError(b, err)
	requireResult(b, ws, 0, result)

	for b.Loop() {
		result, err = scanner.Scan(b.Context(), ws.root, options)
		require.NoError(b, err)
	}

	requireResult(b, ws, 0, result)
}

// generateSources creates projects that are mostly source folders.
func generateSources(b *testing.B) workspace {
	b.Helper()

	// Each project gets one marker and the folder that it leads to. The last one
	// makes the scan look two folders deep.
	projects := []struct{ marker, match string }{
		{marker: "pom.xml", match: "target"},
		{marker: "package.json", match: "node_modules"},
		{marker: "vite.config.ts", match: "dist"},
		{marker: "artisan", match: "public/build"},
	}

	ws := workspace{root: b.TempDir()}

	for p := range 40 {
		project := projects[p%len(projects)]
		dir := filepath.Join(ws.root, fmt.Sprintf("project-%02d", p))

		ws.write(b, filepath.Join(dir, project.marker))
		ws.write(b, filepath.Join(dir, filepath.FromSlash(project.match), "output"))
		ws.projects++
		ws.folders++

		for module := range 10 {
			for part := range 10 {
				for leaf := range 7 {
					folder := filepath.Join(dir, "src", fmt.Sprintf("module-%d", module),
						fmt.Sprintf("part-%d", part), fmt.Sprintf("leaf-%d", leaf))

					for i := range 3 {
						ws.write(b, filepath.Join(folder, fmt.Sprintf("file-%d.java", i)))
					}
				}
			}
		}

		// The leaves, the parts, the modules and src itself.
		ws.dirs += 10*10*7 + 10*10 + 10 + 1
	}

	return ws
}

func requireResult(b *testing.B, ws workspace, wantSkipped int, result scanner.Result) {
	b.Helper()

	require.Empty(b, result.Problems)
	require.Len(b, result.Folders, ws.folders)

	skipped := 0

	for _, folder := range result.Folders {
		if folder.Status == scanner.StatusSkipped {
			require.NotEqual(b, scanner.ReasonGitFailed, folder.Reason.Code, folder.Reason.Message)

			skipped++
		}
	}

	require.Equal(b, wantSkipped, skipped)
}

// measureOnly does what the checker does apart from asking Git.
type measureOnly struct{}

func (measureOnly) Check(ctx context.Context, f scanner.Folder) (scanner.Verdict, error) {
	found, err := scanner.Inspect(ctx, f.Path)

	return scanner.Verdict{Status: scanner.StatusEligible, Size: found.Size, LastChanged: found.LastChanged}, err
}

type acceptAll struct{}

func (acceptAll) Check(context.Context, scanner.Folder) (scanner.Verdict, error) {
	return scanner.Verdict{Status: scanner.StatusEligible}, nil
}

// isolateGit keeps the developer's Git settings, global ignore file included,
// away from the test.
func isolateGit(b *testing.B) {
	b.Helper()

	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if strings.HasPrefix(name, "GIT_") {
			// Setenv restores the value afterwards; only then remove it.
			b.Setenv(name, "")
			require.NoError(b, os.Unsetenv(name))
		}
	}

	home := b.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME"} {
		b.Setenv(name, home)
	}

	b.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	b.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// generate creates the projects in a temporary folder.
func generate(b *testing.B) workspace {
	b.Helper()

	ws := workspace{root: b.TempDir()}

	for _, s := range stacks {
		for i := range s.count {
			ws.project(b, fmt.Sprintf("%s-%02d", s.name, i), s.markers, s.folders, true)
		}
	}

	maven := map[string]shape{"target": buildOutput}

	for i := range notIgnored {
		ws.project(b, fmt.Sprintf("unignored-%02d", i), []string{"pom.xml"}, maven, false)
		ws.skipped++
	}

	for i := range tracked {
		dir := ws.project(b, fmt.Sprintf("tracked-%02d", i), []string{"pom.xml"}, maven, true)
		ws.write(b, filepath.Join(dir, "target", "kept.txt"))
		git(b, dir, "add", "--force", "target/kept.txt")

		ws.skipped++
	}

	for i := range nested {
		cmake := map[string]shape{"build": buildOutput}
		dir := ws.project(b, fmt.Sprintf("nested-%02d", i), []string{"CMakeLists.txt"}, cmake, true)
		ws.repository(b, filepath.Join(dir, "build", "_deps", "fmt-src"))
		ws.skipped++
	}

	return ws
}

// project creates one Git repository with sources, and returns its path.
func (ws *workspace) project(b *testing.B, name string, markers []string, folders map[string]shape, ignore bool) string {
	b.Helper()

	// Projects are spread over a few folders, as in a real workspace.
	group := []string{"work", "personal", "archive"}[ws.projects%3]
	dir := filepath.Join(ws.root, group, name)
	ws.projects++

	ws.fill(b, filepath.Join(dir, "src"), shape{packages: 4, top: 2, lib: 2, internal: 1})
	ws.repository(b, dir)

	for _, marker := range markers {
		ws.write(b, filepath.Join(dir, marker))
	}

	var ignored strings.Builder

	for folder, content := range folders {
		ws.fill(b, filepath.Join(dir, folder), content)
		ws.folders++

		if ignore {
			ignored.WriteString(folder + "/\n")
		}
	}

	require.NoError(b, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(ignored.String()), 0o600))

	ws.files++

	return dir
}

// fill creates the packages of content below dir.
func (ws *workspace) fill(b *testing.B, dir string, content shape) {
	b.Helper()

	for p := range content.packages {
		top := filepath.Join(dir, fmt.Sprintf("package-%03d", p))
		lib := filepath.Join(top, "lib")
		internal := filepath.Join(lib, "internal")

		require.NoError(b, os.MkdirAll(internal, 0o750))

		ws.dirs += 3

		for level, count := range map[string]int{top: content.top, lib: content.lib, internal: content.internal} {
			for i := range count {
				ws.write(b, filepath.Join(level, fmt.Sprintf("module-%d.js", i)))
			}
		}
	}
}

// write creates a small file.
func (ws *workspace) write(b *testing.B, path string) {
	b.Helper()

	require.NoError(b, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(b, os.WriteFile(path, []byte("export default 1;\n"), 0o600))

	ws.files++
}

func (ws *workspace) repository(b *testing.B, dir string) {
	b.Helper()

	require.NoError(b, os.MkdirAll(dir, 0o750))
	git(b, dir, "init", "--quiet")

	ws.repositories++
}

func git(b *testing.B, dir string, args ...string) {
	b.Helper()

	command := exec.CommandContext(b.Context(), "git", args...) //nolint:gosec // fixed arguments on a test folder
	command.Dir = dir

	out, err := command.CombinedOutput()
	require.NoError(b, err, string(out))
}
