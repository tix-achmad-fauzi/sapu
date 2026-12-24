# TECH, phase 1: mappings and basic scan

- **Source:** [docs/PRD.md](../PRD.md), "Directory mapping", "Commands" and "Technical approach"
- **Feature covered:** built-in mappings, folder walk, matching, `sapu scan`
- **Date extracted:** 2026-12-24
- **Summary:** embedded YAML mappings feed a `filepath.WalkDir` scanner; Cobra prints two groups.

Items marked **(decided here)** are not in the source PRD. They were chosen while planning and can be changed at review.

## Architecture

```
main.go              calls cmd.Execute and exits with its code
cmd/                 root.go, scan.go
internal/mapping/    mapping.go, validate.go, builtin.go, builtin.yaml
internal/scanner/    match.go, scan.go
internal/output/     table.go
LICENSE              MIT
```

- `main.go` sits at the repository root, so `go install github.com/tix-achmad-fauzi/sapu@latest` produces a binary called `sapu` **(decided here)**.
- Dependencies go one way: `cmd` → `output`, `scanner` → `mapping`.
- Plain constructor arguments, no dependency injection library and no Viper **(decided here)**: there is no layered configuration to manage.

## Data formats

### Mapping YAML

`builtin.yaml` uses the same fields as the PRD's user mappings, so one loader serves both.

```yaml
mappings:
  - name: maven
    markers: ["pom.xml"]
    outputs: ["target"]
    dependencies: []
    require_git: false
```

`require_git: true` represents "Skipped" in the PRD's "Outside Git" column: `go`, `cmake`, `meson`, `make`, `odin`. Built-in entries always state it explicitly.

Type names, in PRD table order: `maven`, `gradle`, `rust`, `dotnet`, `zig`, `nextjs`, `nuxt`, `vite`, `angular`, `laravel`, `flutter`, `python`, `node`, `php`, `go`, `cmake`, `meson`, `make`, `vcpkg`, `odin`. The PRD fixes only some of these; the rest are **decided here**.

### Main types

```go
// package mapping
type Mapping struct {
    Name         string
    Markers      []string
    Outputs      []string
    Dependencies []string
    RequireGit   bool
}

// package scanner
type Folder struct {
    Path        string   // absolute path of the matched folder
    Module      string   // absolute path of the folder holding the marker
    Types       []string // every matching type, in mapping order
    Kind        Kind     // KindBuild or KindDependency
    RequiresGit bool
}

type Problem struct {
    Path string
    Err  error
}

type Result struct {
    Root     string
    Folders  []Folder
    Problems []Problem
}
```

## Matching rules

1. In each folder, compare entry names with every mapping's markers, using `path.Match` for patterns such as `next.config.*`. A marker must be a regular file.
2. For each mapping whose marker is present, look for its outputs and dependencies. An output may have several segments (`public/build`); match one segment at a time, each a real folder and not a link.
3. Matching is case-sensitive on every platform **(decided here)**.
4. A folder matched by several types is recorded once **(merge rules decided here)**:
   - `Types` holds all of them; the table shows the first.
   - If any type calls it a dependency, it is a dependency.
   - If any type requires Git, the folder requires Git.
   - Each rule takes the more cautious side.
5. Only folder names from mappings count. `target/` without a marker is never recorded.

## Walking rules

- Use `filepath.WalkDir`. Skip `.git`, symbolic links and matched folders.
- Finding a project never stops the search; its other subfolders are still walked.
- Resolve the given path once, because the user named it explicitly **(decided here)**. After that, no link is followed.
- Resolve `..` the way `ls` and `find` do: apply `filepath.EvalSymlinks` to the current folder, append the given path without cleaning it, then apply `EvalSymlinks` again. `filepath.Abs` first would drop `..` as text, so `sapu scan ..` from inside a linked folder would search a different tree. On Windows `..` is resolved as text, as is normal there **(decided here)**.
- Windows junctions are reported by Go as irregular files, not folders, so checking for a real folder also excludes them.
- `--type` filters results after matching. The walk still skips `node_modules` when the user asks only for `maven`.
- The given folder itself is a possible module, never a possible match: its parent isn't examined.

## Command contract

| Command | What it does |
| --- | --- |
| `sapu scan [path]` | Searches the path (default: current folder), shows what it found, and saves the result |

| Option | Commands | Effect |
| --- | --- | --- |
| `--type maven,gradle` | all except `mappings` | Only these stacks |

Saving the result arrives in v2.

- At most one argument. A missing path or a file instead of a folder is a failure (`1`).
- An unknown `--type` name is a failure that lists the valid names **(decided here)**.
- Usage errors exit `1`, because the PRD gives `2` another meaning. This departs from the `golang-cli` skill's convention, and the PRD wins.
- Exit `2` if any folder could not be read.
- Cobra: `RunE`, `SilenceUsage`, `SilenceErrors`. `cmd.Execute` returns the exit code; only `main` calls `os.Exit`.

## Output

Group headings and columns follow the PRD example: `BUILD OUTPUT`, then `DEPENDENCIES (kept unless you choose to delete them)`, with columns `TYPE` and `PATH` for now. Use `text/tabwriter`. Rows are sorted by path until sizes exist.

Shorten the home folder to `~` in tables. Escape control characters in paths, so that a folder name can't alter the terminal.

## Errors

- Wrap errors with context. An unreadable folder becomes a `Problem`, printed to stderr, and the walk continues.
- Failure to read the root itself is fatal.
- An invalid embedded mapping is a bug, caught by a test, but is still returned as an error rather than a panic.

## Libraries

| Module | Version checked | Why |
| --- | --- | --- |
| `github.com/spf13/cobra` | v1.10.2 | Chosen in the PRD |
| `github.com/stretchr/testify` | v1.12.1 | Chosen in AGENTS.md |
| `go.yaml.in/yaml/v3` | v3.0.6 | The standard library has no YAML parser. Approved on 2026-12-24 |

Use `go 1.26.0` in `go.mod`. It satisfies "1.25 or newer", and `golang.org/x/term` v0.49.0, needed in v4, requires it.

## Concurrency and performance

The walk is sequential. `WalkDir` and the matcher each read a folder, so each is read twice; v2 measures whether that matters.

The module path is `github.com/tix-achmad-fauzi/sapu`.

## Not specified in the source

- Behaviour for an unknown `--type`
- Which type to show when several match

Both are decided above.

## Open questions

Listed in [PLAN.md](PLAN.md#open-questions).
