# Plan, phase 1: mappings and basic scan

Status: draft, waiting for approval. Read with [PRD.md](PRD.md) and [TECH.md](TECH.md).

## Summary

Create the Go module and a `sapu scan` command that finds every build output and dependency folder covered by the 20 built-in mappings. A folder is listed only when its name and a marker file agree. This is first because every later phase depends on correct matching, and it cannot delete anything.

**Difference from the source PRD:** the license moves from the last delivery step to this one, because the PRD also asks for it "from the first commit".

## Assumptions

- The module path is `github.com/tix-achmad-fauzi/sapu` (decided on 2026-12-24).
- When types overlap, the more cautious rule wins (dependency over build output, Git required over allowed).
- A path given on the command line may be a link; links found inside it are never followed.
- Folders inside a matched folder aren't searched, even if v2 later marks that folder as skipped. This follows step 4 of the PRD's scan description.

## Impact analysis

**Created**

| File | Purpose |
| --- | --- |
| `go.mod`, `go.sum`, `main.go` | Module and entry point |
| `LICENSE`, `.gitignore`, `.golangci.yml` | License, ignored files, lint rules |
| `cmd/root.go`, `cmd/scan.go` | Command tree, exit codes, `scan` |
| `internal/mapping/{mapping,validate,builtin}.go`, `builtin.yaml` | Types, checks, embedded mappings |
| `internal/scanner/{match,scan}.go` | Matching and walking |
| `internal/output/table.go` | Table output |

Each `.go` file except `main.go` has a `_test.go` file next to it.

**Modified:** `AGENTS.md`, to record the approved YAML library and the Go version.

**Must not be touched:** `docs/PRD.md`, `CLAUDE.md`, `.claude/`.

**New modules:** `cobra`, `testify` and `go.yaml.in/yaml/v3`; reasons are in TECH.md.

**Safety rules touched**

| Rule | How it is kept |
| --- | --- |
| Marker and name | The matcher requires both; tested for every built-in mapping |
| Stay inside the path | Links and junctions are never entered |
| No network calls | No network code is added |

## Implementation steps

- [x] Task 1: Create the module and root command
    - What: `go mod init github.com/tix-achmad-fauzi/sapu`, MIT license, `.gitignore`, lint configuration, and a root command with help. `cmd.Execute` takes a context, arguments and writers, and returns an exit code. `main` cancels the context on interrupt.
    - Files: `go.mod`, `go.sum`, `main.go`, `cmd/root.go`, `cmd/root_test.go`, `LICENSE`, `.gitignore`, `.golangci.yml`
    - Skills: `golang-project-layout`, `golang-cli`, `golang-spf13-cobra`, `golang-lint`
    - Verify: `go build ./... && go test -race ./cmd/...` passes; `go run . --help` prints help and exits 0

- [x] Task 2: Mapping type and validation
    - What: `Mapping`, YAML decoding and `Validate`. Refuse a missing name or marker, no folders at all, and folder names that are empty, absolute, `.` or contain `..`. Errors name the entry.
    - Files: `internal/mapping/mapping.go`, `mapping_test.go`, `validate.go`, `validate_test.go` (same folder), `go.mod`, `go.sum`, `AGENTS.md`
    - Skills: `golang-structs-interfaces`, `golang-security`, `golang-error-handling`
    - Verify: `go test -race ./internal/mapping/...` passes, with a named case for each refusal

- [x] Task 3: Built-in mappings
    - What: `builtin.yaml` with all 20 entries, included with `embed`. A test compares every entry with a table written out in the test, so an accidental change fails.
    - Files: `internal/mapping/builtin.yaml`, `builtin.go`, `builtin_test.go` (same folder)
    - Skills: `golang-design-patterns`, `golang-testing`
    - Verify: `go test -race -run TestBuiltIn ./internal/mapping/...` passes with 20 subtests

- [x] Task 4: Match one folder
    - What: given one folder and the mappings, return its matches, including marker patterns, multi-segment outputs, pattern outputs and the merge rules for several types.
    - Files: `internal/scanner/match.go`, `internal/scanner/match_test.go`
    - Skills: `golang-structs-interfaces`, `golang-safety`, `golang-testing`
    - Verify: `go test -race -run TestMatch ./internal/scanner/...` passes; every built-in mapping has a case with and without its marker

- [ ] Task 5: Walk the tree
    - What: `Scan(ctx, root)` with the walking rules in TECH.md. Unreadable folders become problems; cancellation stops the walk.
    - Files: `internal/scanner/scan.go`, `internal/scanner/scan_test.go`
    - Skills: `golang-context`, `golang-security`, `golang-error-handling`
    - Verify: `go test -race ./internal/scanner/...` passes

- [x] Task 6: Table output
    - What: two groups, `~` for the home folder, escaped control characters, and a clear message when nothing is found.
    - Files: `internal/output/table.go`, `internal/output/table_test.go`
    - Skills: `golang-cli`, `golang-testing`
    - Verify: `go test -race ./internal/output/...` passes

- [ ] Task 7: `sapu scan`
    - What: connect the pieces, with an optional path, `--type` and exit codes.
    - Files: `cmd/scan.go`, `cmd/scan_test.go`, `cmd/root.go`
    - Skills: `golang-spf13-cobra`, `golang-cli`
    - Verify: `go test -race ./...` passes; `go run . scan` on a temporary Maven and Vite tree lists `target` and `dist`

## Edge cases and risks

| Case | Handling |
| --- | --- |
| Symbolic link named `target` | Not a real folder, so never matched |
| Link loop | Links are never entered |
| Folder without read permission | Reported on stderr, scan continues, exit `2` |
| Nested modules and mixed stacks | The walk continues after each match |
| Nested Git repository | Walked like any folder; only its `.git` is skipped |
| Git missing | Not relevant until v2 |
| Windows paths | `filepath` for disk paths; mapping entries use `/` and are converted |
| `Makefile` or `*.odin` next to a hand-written `build/` | Listed here; v2 marks it unsafe unless Git ignores it |
| Go's `vendor/` in a PHP project | Same folder, one row, treated as a dependency |

## Test plan

- [ ] R1: Every folder matching a mapping is found at any depth, including nested modules and modules of a different stack
    - Tested in: Tasks 4, 5
    - How: `TestScan` on the PRD's `shop/` tree, a module four levels deep and a Vite module inside a Maven project
- [ ] R2: A `build/` or `target/` folder without its marker file is never listed
    - Tested in: Tasks 4, 5
    - How: `TestMatch`, a "without marker" case for each of the 20 mappings
- [ ] R3: Each row has type, size, last change and path, sorted by largest first, with totals; build output and dependencies are separate groups
    - Tested in: Tasks 6, 7 (type, path and groups only; completed in v2)
    - How: `TestTable` checks headings, group membership and that a folder with several types appears once
- [ ] R12: Symbolic links are never followed during scan or delete
    - Tested in: Task 5 (scan only; completed in v4)
    - How: `TestScan` with a link to a project outside the path, a link loop and a link named `target`
- [ ] R13: A locked or forbidden folder is reported, and the rest still get processed
    - Tested in: Tasks 5, 7 (scan only; completed in v4)
    - How: a folder with no permissions beside a valid project; the project is listed and the exit code is `2`. Skipped on Windows and when run as root
- [ ] AC1: **License file** in the repository from the first commit.
    - Tested in: Task 1
    - How: `git ls-tree HEAD LICENSE` after the first commit

## Open questions

1. **Copyright line.** Which name should the MIT license carry? Default: "Achmad Fauzi", the PRD's author.
