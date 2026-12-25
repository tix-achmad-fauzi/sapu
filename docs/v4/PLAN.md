# Plan, phase 4: safe deletion

Status: approved on 2026-12-25; built, but not yet run on Windows. Needs v3. Read with [PRD.md](PRD.md) and [TECH.md](TECH.md).

## Summary

Add `sapu delete`. It shows what it will remove, asks once about build output and once about dependencies, checks each folder again, and deletes it. All removal code lives in one small file. During development, run it only against temporary folders. The CI added in v3 must pass on all three platforms after each task.

**Difference from the source PRD:** it says `os.Root` "blocks escapes from the scanned path", which is true. But testing showed that `os.Root` still follows links that stay *inside* the path, so R12 needs the extra step-by-step check in TECH.md.

## Assumptions

- A no to the first question still leads to the second.
- Deleted folders are removed from the saved scan.
- Folders that appeared after the scan aren't deleted; the user scans again or gives a path.
- Until v5 adds `--yes`, `delete` always refuses to run without a terminal, except with `--dry-run`.

## Impact analysis

**Created:** `internal/cleaner/{plan,recheck,delete}.go`, `internal/output/report.go`, `cmd/{delete,prompt}.go`, each with a `_test.go` file. Their purposes are in TECH.md.

**Modified**

| File | Reason |
| --- | --- |
| `internal/scanner/match.go`, `gradle.go` | Allow matching one known folder again |
| `internal/store/store.go` | Remove deleted folders from the saved scan |
| `cmd/root.go` | Register `delete` |
| `go.mod`, `go.sum`, `AGENTS.md` | `golang.org/x/term`; the link finding |

**Must not be touched:** `internal/cleaner/{git,check}.go`, so that the tested verdict stays as it is; `internal/mapping/`, `docs/PRD.md`, `.claude/`.

**New modules:** `golang.org/x/term`. The standard library has no dependable terminal check.

**Safety rules touched**

| Rule | How it is kept |
| --- | --- |
| Marker and name; Git guarantee; outside Git | The scan's own matching and verdict code runs again |
| Check again | Done for each folder, immediately before deleting it |
| Stay inside the path | `os.Root`, plus the check of every path part |
| Dependencies are separate | Their own question, with no as the default |
| Grouping is display only | `Project` isn't read |

## Implementation steps

- [x] Task 1: Check one folder again
    - What: the five checks in TECH.md for a saved folder, reusing the matching and verdict code.
    - Files: `internal/cleaner/recheck.go`, `internal/cleaner/recheck_test.go`, `internal/scanner/match.go`, `match_test.go`, `gradle.go`, `gradle_test.go` (last four in `internal/scanner/`)
    - Skills: `golang-security`, `golang-safety`, `golang-testing`
    - Verify: `go test -race -run TestRecheck ./internal/cleaner/...` passes, with a case where each check fails

- [x] Task 2: Delete one folder
    - What: open each path part through `os.Root`, refuse links, and remove the last part.
    - Files: `internal/cleaner/delete.go`, `internal/cleaner/delete_test.go`, `AGENTS.md`
    - Skills: `golang-security`, `golang-error-handling`
    - Verify: `go test -race -run TestDelete ./internal/cleaner/...` passes, including links inside and outside the root

- [x] Task 3: Plan and run
    - What: choose folders by kind and type, then check and delete one at a time, collecting results. Preview uses the same plan and stops before deletion.
    - Files: `internal/cleaner/plan.go`, `plan_test.go`, `delete.go`, `delete_test.go` (same folder)
    - Skills: `golang-design-patterns`, `golang-context`, `golang-error-handling`
    - Verify: `go test -race ./internal/cleaner/...` passes, including one failing folder between two good ones

- [x] Task 4: Update the saved scan
    - What: remove deleted folders and keep the original scan date.
    - Files: `internal/store/store.go`, `internal/store/store_test.go`
    - Skills: `golang-error-handling`
    - Verify: `go test -race ./internal/store/...` passes

- [x] Task 5: Questions and report
    - What: the yes-or-no question, the terminal check, and the preview and result text.
    - Files: `cmd/prompt.go`, `cmd/prompt_test.go`, `internal/output/report.go`, `internal/output/report_test.go`, `go.mod`, `go.sum`
    - Skills: `golang-cli`, `golang-dependency-management`
    - Verify: `go test -race ./cmd/... ./internal/output/...` passes

- [x] Task 6: `sapu delete`
    - What: the complete flow, with an optional path, `--type`, `--dry-run` and exit codes.
    - Files: `cmd/delete.go`, `cmd/delete_test.go`, `cmd/root.go`
    - Skills: `golang-spf13-cobra`, `golang-cli`
    - Verify: `go test -race ./cmd/...` passes

- [x] Task 7: Safety tests from end to end
    - What: run the real command on temporary trees for every case in the PRD's test list, and compare the whole tree before and after. Check that `RemoveAll` appears only in `delete.go`.
    - Files: `cmd/delete_safety_test.go`
    - Skills: `golang-testing`, `golang-security`
    - Verify: `go test -race -run TestDeleteSafety ./cmd/...` passes; `grep -rln --include='*.go' --exclude='*_test.go' 'RemoveAll' .` prints only `./internal/cleaner/delete.go`

## Edge cases and risks

| Case | Handling |
| --- | --- |
| Symbolic link replaces a folder after the scan | Refused by the second check and again while opening |
| Link inside a deleted folder | The link is removed, its target is kept |
| Permission error or locked file | Reported as failed, the rest continue, exit `2` |
| Nested modules | No built-in mapping puts one matched folder inside another, but a user's pattern can (v5). The inner folder goes first, and the outer one is kept if it holds a matched folder that isn't being deleted |
| Nested Git repository | Skipped (P1), checked again |
| Git removed since the scan | Folders in Git projects are skipped |
| Edited or outdated saved scan | Only folders that pass every check now are deleted |
| Scan root no longer exists | Clear error, exit `1` |
| Windows paths | `os.Root` gets one name at a time; reserved names are refused |
| File created between the check and the deletion | Small remaining risk, described in TECH.md |
| Build running during deletion | Second check of size and Git state doesn't detect it; warned about in the README |
| `.env` inside an ignored `build/` | Deleted. The source PRD accepts this and the README warns about it |

## Test plan

- [x] R5: After one confirmation showing count and size, every eligible folder is deleted; only `y` or `yes` continues
    - Tested in: Tasks 3, 5, 6
    - How: `TestPrompt` with `y`, `yes`, `Y`, `n`, `yep`, an empty line and end of input; `TestDelete` compares the question's text with the PRD example
- [x] R6: If any are found, a second question appears with “no” as the default; with none found, it doesn’t appear
    - Tested in: Tasks 5, 6
    - How: `TestDelete` with and without dependencies, with an empty second answer, and with only dependencies
- [x] R7: In a Git project, a folder is deleted only if it holds no tracked file and Git ignores everything in it
    - Tested in: Tasks 1, 7
    - How: `TestDeleteSafety`: a tracked file in an ignored folder, an unignored file, a committed `vendor/`; the trees must be unchanged
- [x] R9: Types marked “Skipped” outside Git are never deleted there; other types need marker, name and confirmation
    - Tested in: Tasks 1, 7
    - How: `TestDeleteSafety` runs all 20 mappings outside Git
- [x] R10: `--dry-run` prints the same list as a real run and removes nothing
    - Tested in: Tasks 3, 6
    - How: compare the list from both runs on identical trees; the tree is unchanged after the preview
- [x] R11: The mapping and Git checks run again just before each folder is deleted
    - Tested in: Tasks 1, 7
    - How: scan, then remove the marker, commit a file, or remove the ignore entry; nothing is deleted
- [ ] R12: Symbolic links are never followed during scan or delete
    - Tested in: Tasks 2, 7
    - How: links as the folder, as a parent inside the root, and as a parent leading outside; every target survives
- [ ] R13: A locked or forbidden folder is reported, and the rest still get processed
    - Tested in: Tasks 3, 7
    - How: a folder in a read-only parent between two good ones; exit `2`. On Windows, hold a file open instead
- [ ] R16: Without a terminal, `delete` refuses to run unless `--yes` is given, and keeps dependencies unless `--deps` is also given
    - Tested in: Task 6 (refusal only; completed in v5)
    - How: `TestDelete` with the terminal check returning false; exit `1` and nothing deleted
- [x] P1: A matched folder that contains another Git repository is skipped, and the reason names it
    - Tested in: Tasks 1, 7
    - How: create the repository after the scan; the folder is kept

## Open questions

1. **Should folders the scan already skipped lead to exit `2` after an otherwise successful deletion?** Default: yes, as the PRD's wording says.
