# Plan, phase 3: multi-module projects

Status: approved on 2026-12-24. Needs v2. Read with [PRD.md](PRD.md) and [TECH.md](TECH.md).

## Summary

Show the modules of one project together with a combined size, and find Gradle modules that have no build file of their own. This completes the read-only part of the product. Grouping can't affect deletion; the Gradle rule can, so it is built and tested separately and always requires Git.

It also adds automated tests on Linux, macOS and Windows, so they are in place before v4 can delete anything.

**Differences from the source PRD**, both decided on 2026-12-24:

- The root is the *topmost* folder that declares a multi-module build, not the nearest. Task 2 updates the source PRD.
- Automated tests move here from the last delivery step.

## Assumptions

- A module that declares modules itself is a root only when no folder above it, within the scanned path, does.
- The repository exists on GitHub by Task 5. You create and push it, or I do when you ask.
- Whether the root's build file really lists a module isn't checked.
- `settings.gradle` in any parent within the scanned path is enough for the Gradle rule.

## Impact analysis

**Created:** `internal/scanner/project.go` (root detection) and `internal/scanner/gradle.go` (R18), each with a `_test.go` file; `.github/workflows/ci.yml` (tests for every change).

**Modified**

| File | Reason |
| --- | --- |
| `internal/scanner/match.go`, `scan.go` | New fields; call both features |
| `internal/store/store.go` | Version 2 with the new fields |
| `internal/output/table.go` | Grouped rows |
| `cmd/scan_test.go`, `cmd/list_test.go` | Grouped output from end to end |
| `cmd/root_test.go` | Privacy test |
| `docs/PRD.md` | Topmost root; automated tests before deletion |

**Must not be touched:** `internal/cleaner/`, `internal/mapping/`, `.claude/`.

**New modules:** none.

**Safety rules touched**

| Rule | How it is kept |
| --- | --- |
| Marker and name | The Gradle settings file is the marker, and `build` the name |
| Git guarantee | R18 folders always require Git |
| Grouping is display only | `cleaner` doesn't change and never reads `Project`; a test enforces it |
| No network calls and no usage tracking | A test on imports, run for every change |

## Implementation steps

- [x] Task 1: Detect project roots
    - What: a function that says whether a folder declares a multi-module build, for all six stacks, with the size limit.
    - Files: `internal/scanner/project.go`, `internal/scanner/project_test.go`
    - Skills: `golang-security`, `golang-safety`, `golang-testing`
    - Verify: `go test -race -run TestIsRoot ./internal/scanner/...` passes, with positive, negative and damaged files for each stack

- [x] Task 2: Give each folder its project
    - What: find the topmost root during the walk and set `Project` and `Evidence`. Save both. Update the root rule and delivery order in the source PRD.
    - Files: `internal/scanner/project.go`, `project_test.go`, `match.go`, `match_test.go`, `scan.go`, `scan_test.go` (same folder), `internal/store/store.go`, `internal/store/store_test.go`, `docs/PRD.md`
    - Skills: `golang-structs-interfaces`, `golang-testing`
    - Verify: `go test -race ./internal/scanner/... ./internal/store/...` passes

- [ ] Task 3: Find Gradle modules without a build file
    - What: the three conditions in TECH.md, always requiring Git.
    - Files: `internal/scanner/gradle.go`, `gradle_test.go`, `scan.go`, `scan_test.go` (same folder)
    - Skills: `golang-security`, `golang-testing`
    - Verify: `go test -race -run Gradle ./internal/scanner/...` passes

- [ ] Task 4: Group the table
    - What: project rows with combined size and folder count; single folders stay on one line.
    - Files: `internal/output/table.go`, `internal/output/table_test.go`, `cmd/scan_test.go`, `cmd/list_test.go`
    - Skills: `golang-cli`, `golang-testing`
    - Verify: `go test -race ./...` passes; `BenchmarkScan200` still meets its target

- [x] Task 5: Tests for every change
    - What: the three CI jobs and the privacy test. Fix nothing else here: a platform bug found by CI gets its own task.
    - Files: `.github/workflows/ci.yml`, `cmd/root_test.go`
    - Skills: `golang-continuous-integration`, `golang-lint`, `golang-security`
    - Verify: `go test -race ./...` passes locally; after pushing, all jobs pass on Linux, macOS and Windows

## Edge cases and risks

| Case | Handling |
| --- | --- |
| Symbolic link to a build file or settings file | Not a regular file, so ignored |
| Build file without read permission | Not a root; the scan continues |
| Module nested two or more levels down | The search for a root goes all the way up to the scanned path |
| Nested Maven aggregators | One group, under the topmost root |
| Unrelated project inside a multi-module project | Shown as part of it; deletion checks don't change |
| Scanned folder itself declares workspaces | Everything below it becomes one group |
| Module that is its own Git repository | Grouped for display; checked against its own ignore rules |
| Root above the scanned path | Not used, so modules may be listed separately |
| Git missing | R18 folders are skipped, since they always require Git |
| Windows paths | Compare paths with `filepath.Rel`, not text prefixes |
| Very large or malicious XML | Size limit; Go's decoder doesn't load external entities |
| Hand-written `build/` next to `src/` below a Gradle root | Skipped unless Git ignores it |
| `src` is a file or a link | The Gradle rule doesn't apply |
| One folder matched by R18 and by another type | One row, with the more cautious rules |

## Test plan

- [ ] R17: Modules appear under their root project with a combined size, and each folder is counted once
    - Tested in: Tasks 1, 2, 4
    - How: `TestTable_Grouped` on the PRD's `shop/` tree expects 412 MB in 4 folders; other cases cover nested aggregators, a module with no root and a folder with several types
- [ ] R18: Below a Gradle root, a build folder next to a src folder is found if Git ignores it, and skipped otherwise
    - Tested in: Task 3
    - How: `TestScan_GradleWithoutBuildFile`: ignored, not ignored, outside Git, no `src`, and no Gradle root
- [ ] R1: Every folder matching a mapping is found at any depth, including nested modules and modules of a different stack
    - Tested in: Tasks 2, 3 (completes v1)
    - How: the v1 tests still pass, plus the R18 cases
- [ ] AC1: **Grouping is only for display.** It never decides what gets deleted; every folder passes the mapping and Git checks on its own.
    - Tested in: Task 2
    - How: `TestScan` compares each folder's status with and without its root's build file; only `Project` may differ
- [ ] AC2: **Automated tests** on Linux, macOS and Windows for every change.
    - Tested in: Task 5
    - How: a pull request shows all three passing, and a deliberately broken test makes them fail
- [ ] AC3: **Privacy:** no network calls and no usage tracking.
    - Tested in: Task 5
    - How: `TestNoNetworkImports`

## Decisions

1. **The grouped layout in TECH.md is approved.** A single module with several folders in a group gets a project line too. Decided on 2026-12-24.
