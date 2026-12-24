# Plan, phase 2: Git check, sizes and saved scan

Status: done on 2026-12-24. Needs v1. Read with [PRD.md](PRD.md) and [TECH.md](TECH.md).

## Summary

Turn the v1 list into something a user can decide with: size, age and a safety verdict for each folder. Folders that fail the Git check appear under "SKIPPED" with a reason. The result is saved, and `sapu list` shows it again. Deletion still doesn't exist, so the verdict can be tried on real projects.

**Differences from the source PRD**

- **P1 is new:** a folder holding another Git repository is skipped. CMake projects using FetchContent, and Composer source installs, will often be skipped as a result.
- **The PRD says empty output with a successful exit is safe.** Testing showed that Git also exits successfully with an empty stdout when it can't read a folder, so stderr counts as output.

## Assumptions

- A module is "in a Git project" when it or any parent has a `.git` entry, including parents above the scanned path.
- A home folder kept in Git makes every project below it a Git project. Unignored folders there are skipped, which is safe.
- Sizes are sums of file sizes, not disk blocks.
- `scan` exits `2` even when it only skipped folders (decided on 2026-12-24). Scripts that use `set -e` must allow for it.

## Impact analysis

**Created**

| File | Purpose |
| --- | --- |
| `internal/cleaner/git.go`, `check.go` | Run Git; decide the verdict |
| `internal/scanner/inspect.go`, `pool.go` | Measure folders; limited workers |
| `internal/store/store.go` | Save and load the scan |
| `internal/output/format.go` | Sizes and ages |
| `cmd/list.go` | `sapu list` |

Each has a `_test.go` file next to it.

**Modified:** `internal/scanner/{match,scan}.go` (new fields and the checker), `internal/output/table.go` (columns, totals, skipped group), `cmd/{root,scan}.go`, and `AGENTS.md` and `docs/PRD.md` (record P1 and the stderr rule).

**Must not be touched:** `internal/mapping/`, `CLAUDE.md`, `.claude/`.

**New modules:** none.

**Safety rules touched**

| Rule | How it is kept |
| --- | --- |
| Git guarantee | The exact command, from the module's folder, then the top folder is confirmed; any other output or error means skip |
| Outside Git | Types that require Git are skipped |
| Stay inside the path | Measuring never follows links |
| No network calls | `git ls-files` works locally |

## Implementation steps

- [x] Task 1: Inspect a folder
    - What: one walk returning size, newest change and the first nested `.git`, without following links.
    - Files: `internal/scanner/inspect.go`, `internal/scanner/inspect_test.go`
    - Skills: `golang-safety`, `golang-context`, `golang-testing`
    - Verify: `go test -race -run TestInspect ./internal/scanner/...` passes

- [x] Task 2: Run the Git check
    - What: find the enclosing repository and run the command with the environment, time limit and early stop from TECH.md.
    - Files: `internal/cleaner/git.go`, `internal/cleaner/git_test.go`
    - Skills: `golang-security`, `golang-context`, `golang-error-handling`
    - Verify: `go test -race -run TestGit ./internal/cleaner/...` passes using the real `git`

- [x] Task 3: Decide the verdict
    - What: the five ordered checks, with reason codes and messages.
    - Files: `internal/cleaner/check.go`, `internal/cleaner/check_test.go`, `internal/scanner/match.go`, `internal/scanner/match_test.go`
    - Skills: `golang-structs-interfaces`, `golang-security`
    - Verify: `go test -race ./internal/cleaner/...` passes, with a case for each reason

- [x] Task 4: Check and measure in parallel
    - What: a limited worker pool in `Scan`. Results have a stable order, and one failure doesn't affect the others.
    - Files: `internal/scanner/pool.go`, `pool_test.go`, `scan.go`, `scan_test.go` (same folder)
    - Skills: `golang-concurrency`, `golang-context`
    - Verify: `go test -race -count=10 ./internal/scanner/...` passes, including a cancellation case

- [x] Task 5: Save and load the scan
    - What: the versioned JSON file, replaced atomically, with clear errors for missing, damaged and unknown versions.
    - Files: `internal/store/store.go`, `internal/store/store_test.go`
    - Skills: `golang-security`, `golang-error-handling`
    - Verify: `go test -race ./internal/store/...` passes

- [x] Task 6: Complete the table
    - What: size and age columns, sorting, totals and the "SKIPPED" group.
    - Files: `internal/output/table.go`, `table_test.go`, `format.go`, `format_test.go` (same folder)
    - Skills: `golang-cli`, `golang-testing`
    - Verify: `go test -race ./internal/output/...` passes

- [x] Task 7: Update `scan` and add `list`
    - What: `scan` checks, measures, prints and saves; `list` prints the saved scan. Exit codes as in TECH.md.
    - Files: `cmd/root.go`, `cmd/scan.go`, `cmd/scan_test.go`, `cmd/list.go`, `cmd/list_test.go`
    - Skills: `golang-spf13-cobra`, `golang-cli`
    - Verify: `go test -race ./cmd/...` passes

- [x] Task 8: Benchmark and record decisions
    - What: a benchmark that generates 200 projects, and notes on P1 and the stderr rule in AGENTS.md and the source PRD.
    - Files: `internal/scanner/scan_bench_test.go`, `AGENTS.md`, `docs/PRD.md`
    - Skills: `golang-benchmark`, `golang-performance`
    - Verify: `go test -run '^$' -bench Scan200 ./internal/scanner/...` reports under 10 seconds per scan with the real Git check

## Edge cases and risks

| Case | Handling |
| --- | --- |
| Symbolic link inside a matched folder | Counted as a link, target not read |
| Permission error inside a matched folder | Skipped as `unreadable` |
| Nested module | Git runs from that module's folder |
| Module that is its own repository inside a project | Its own ignore rules apply, since Git runs from there |
| Repository inside a matched folder | Skipped as `nested-repo` |
| Git worktree or submodule | `.git` is a file there, and is recognised |
| Repository owned by another user | Git refuses, so skip |
| Git missing | Folders in Git projects are skipped; others follow the "outside Git" rule |
| Windows paths | Git gets a path relative to the module, with `/` |
| Project outside Git, but inside an ignored folder of a repository | Passes the Git check, as the PRD's rule says |
| Folder disappears during the scan | Reported as a problem, scan continues |
| Generated benchmark tree differs from real projects | Also time one real folder with `scan`, which is read-only |

## Test plan

- [x] R3: Each row has type, size, last change and path, sorted by largest first, with totals; build output and dependencies are separate groups
    - Tested in: Tasks 1, 6, 7
    - How: `TestTable` compares the full output of the PRD example with a fixed clock
- [x] R4: `list` shows the saved result and its date; with no saved scan, it says to run `scan`
    - Tested in: Tasks 5, 7
    - How: `TestList` with a saved, missing and damaged file; one case removes the scanned tree first to prove the disk isn't searched
- [x] R7: In a Git project, a folder is deleted only if it holds no tracked file and Git ignores everything in it
    - Tested in: Tasks 2, 3 (verdict only; completed in v4)
    - How: `TestCheck` with a tracked file inside an ignored folder, an untracked file that isn't ignored, a committed `vendor/`, no `git` on `PATH`, a broken `.git`, and `GIT_DIR` pointing elsewhere
- [x] R8: Each skipped folder is shown with its reason, such as a missing `.gitignore` entry
    - Tested in: Tasks 3, 6
    - How: one case per reason code, checking that the message names the entry to add
- [x] R9: Types marked “Skipped” outside Git are never deleted there; other types need marker, name and confirmation
    - Tested in: Task 3 (verdict only; completed in v4)
    - How: all 20 mappings outside Git, compared with the PRD's "Outside Git" column
- [x] P1: A matched folder that contains another Git repository is skipped, and the reason names it
    - Tested in: Tasks 1, 3
    - How: `TestCheck` with a repository in `build/_deps/x`, a `vendor/` that is a repository, and a `.git` file
- [x] AC1: **Speed:** scanning 200 projects takes under 10 seconds on a laptop SSD. This is a starting target to confirm with a benchmark.
    - Tested in: Task 8
    - How: `BenchmarkScan200`, with the machine and result recorded in this file

## Decisions

1. **Sizes are decimal** (1 GB = 1,000,000,000 bytes), like Finder and most disk labels. Decided on 2026-12-24.
2. **Confirm the repository's top folder** after an empty result, and **turn off `core.fsmonitor`**. Both close holes found while building task 2. Decided on 2026-12-24.
3. **P1 covers bare repositories and `.git` in any letter case.** Build folders where a tool caches a bare clone are skipped as a result. Decided on 2026-12-24.
4. **The saved scan includes its problems**, so that `list` doesn't look complete when `scan` couldn't read everything. Decided on 2026-12-24.

## Benchmark results

Measured on 2026-12-24 with an Apple M1 Pro (10 cores, 16 GB), macOS 15.6, Go 1.27.5, Git 2.39.0 and a warm file cache, while other work was running.

| What | Result |
| --- | --- |
| `BenchmarkScan200/full`: 220 projects, 87,065 files, 24,750 folders, 290 matches | 2.3 to 3.1 s per scan, of which Git is about 1 s. AC1 is met |
| A real workspace: about 270 repositories, 1.4 million files and folders | 54 s, of which 43 s is walking the tree |

That walk used one goroutine and read each folder more than once: the matcher listed it, and `WalkDir` listed it again. It was replaced on the same day by our own walk, which lists each folder once, six at a time:

| What | Before | After |
| --- | --- | --- |
| Walk benchmark: 32,440 folders, 84,080 files | 6.7 s | 1.2 to 1.5 s |
| `BenchmarkScan200/full` | 2.3 to 3.1 s | 1.7 s |
| The real workspace | 54 to 57 s | 18 to 20 s |

Both versions gave identical folders and problems on the real workspace. The time depends mostly on the number of files and folders, not on the number of projects. A cold file cache, Linux and Windows were not measured.
