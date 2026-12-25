# sapu: codebase conventions

`sapu` is a Go command-line tool that finds build output folders, lists them with their sizes, and
deletes them safely. The full product requirements are in [docs/PRD.md](docs/PRD.md). If this file and
the PRD disagree, stop and ask.

## Go development

Before any Go coding, review, debugging, troubleshooting, or setup task, load the `samber/cc-skills-golang@golang-how-to` skill first — it routes to whichever other Go skills the task needs.

The skills are installed in `.claude/skills/`, so `samber/cc-skills-golang@golang-testing` means
`.claude/skills/golang-testing/SKILL.md`. When a skill's general advice conflicts with this file, this
file wins.

## Safety rules

These protect users' files. Never weaken them to make a test pass or a task simpler.

- **Marker and name.** A folder matches only when its name matches a mapping and a marker file proves
  the project type.
- **Git guarantee.** In a Git project, delete a folder only if
  `git -c core.fsmonitor= ls-files --cached --others --exclude-standard -- <folder>`, run from
  the module's own folder, succeeds with empty output, and `git rev-parse --show-toplevel` names the
  folder that holds the project's `.git`. Any other output, on stderr too, or any error means skip.
  The `-c` option stops a repository's own configuration from running a program.
- **Outside Git.** Skip types whose mapping requires Git.
- **Nested repositories.** Skip a folder that is or contains another Git repository, bare ones included,
  in or outside a Git project.
- **Check again.** Repeat the mapping and Git checks just before each deletion.
- **Stay inside the path.** Delete through `os.Root`, and never follow symbolic links. `os.Root`
  still follows a link that stays inside the root, so check every part of the path.
- **Dependencies are separate.** Never delete them without their own confirmation or `--deps`.
- **Grouping is display only.** A module's root project never affects what gets deleted.
- **No network calls and no usage tracking.**

When developing, run `delete` only against temporary folders made for that purpose, never against real
projects.

## Layout

```
cmd/                 commands: scan, list, delete, mappings
internal/mapping/    load, validate and merge mappings
internal/scanner/    walk folders, match, measure size
internal/cleaner/    safety checks and deletion
internal/store/      save and load the last scan
internal/output/     table and JSON output
```

Commands parse flags, call `internal/` packages and print. Business logic doesn't belong in `cmd/`.

## Technical choices

| Need | Choice |
| --- | --- |
| Go version | `go 1.26.0` in `go.mod`: 1.25 or newer is needed for `os.Root.RemoveAll`, and `golang.org/x/term` (delete confirmation) requires 1.26 |
| Commands and options | `spf13/cobra` |
| Built-in mappings | YAML file included with `embed` |
| Reading YAML | `go.yaml.in/yaml/v3` |
| Walking folders | Our own parallel walk for the search, which lists each folder once; `filepath.WalkDir` for measuring. Neither follows links |
| Config and saved scan | `os.UserConfigDir` and `os.UserCacheDir` |
| Test assertions | `stretchr/testify` (`assert` and `require`) |
| Releases | GoReleaser |

Prefer the standard library. Ask before adding any other dependency.

## Code conventions

- Wrap errors with context: `fmt.Errorf("reading mappings: %w", err)`. Handle or return an error, never
  both.
- One folder's failure must not stop the others. Collect the error, continue, and report it.
- Write command output through `cmd.OutOrStdout()` and `cmd.ErrOrStderr()` so that tests can capture it.
- With `--json`, stdout holds only valid JSON.
- Exit codes: `0` success, `1` failure, `2` finished but some folders were skipped or failed.
- Build paths with `filepath`, never with hard-coded separators. Linux, macOS and Windows are all
  supported, on amd64 and arm64.
- Limit the number of concurrent workers and make sure every goroutine ends.

## Testing

- Put `foo_test.go` next to `foo.go`. Use table-driven tests with named subtests.
- Aim for 100% statement coverage where reachable, and test both outcomes of every branch. List code that
  can't be reached, with the reason, instead of writing contrived tests.
- Build project trees in `t.TempDir()`. Tests that use temporary files or run the real `git` are normal
  tests here and need no `integration` build tag.
- Isolate tests from the developer's Git settings: set `GIT_CONFIG_GLOBAL` to `os.DevNull` and
  `GIT_CONFIG_NOSYSTEM=1`.
- Tests must never read or write the real user config or cache folder.

## Commands to run

```bash
gofmt -l .                # must print nothing
go mod tidy -diff         # must print nothing
go vet ./...
golangci-lint run ./...   # needs golangci-lint and a .golangci.yml
go build ./...
go test -race ./...
```

## Release commands

Pushing a `v*` tag publishes a release: `.github/workflows/release.yml` runs the tests, then
GoReleaser, and takes the notes from the version's section of `CHANGELOG.md`. Tag or push only when
the user asks.

```bash
# Check the configuration and build every archive into dist/. Publishes nothing.
go run github.com/goreleaser/goreleaser/v2@v2.20.7 check
go run github.com/goreleaser/goreleaser/v2@v2.20.7 release --snapshot --clean

# After the version's date is in CHANGELOG.md and committed:
git tag -a v0.1.0 -m v0.1.0
git push origin v0.1.0
```
