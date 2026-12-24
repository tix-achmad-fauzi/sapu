# Plan, phase 5: user mappings and scripts

Status: draft, waiting for approval. Needs v4. Read with [PRD.md](PRD.md) and [TECH.md](TECH.md).

## Summary

Let users add, replace and turn off mappings in one YAML file, show the active ones with `sapu mappings`, and make every command usable from scripts with `--json`, `--yes` and `--deps`. This completes the version 1 features; only release work remains.

Nothing here contradicts the source PRD. TECH.md adds stricter mapping checks than R15 asks for, such as refusing `*` as a marker.

## Assumptions

- A replacement entry replaces everything, including `require_git`, which then defaults to `true`.
- `--deps` without `--yes` asks one question covering both groups.
- The JSON format is public once v6 is released. Later changes only add fields, or raise `schema_version`.

## Impact analysis

**Created:** `internal/mapping/{user,merge}.go`, `internal/output/json.go`, `cmd/mappings.go`, each with a `_test.go` file.

**Modified**

| File | Reason |
| --- | --- |
| `internal/mapping/mapping.go`, `validate.go` | Source of an entry; stricter checks |
| `internal/scanner/gradle.go` | Rule depends on the built-in `gradle` entry |
| `internal/output/table.go` | Table for `mappings` |
| `cmd/root.go`, `scan.go`, `list.go`, `delete.go` | Load user mappings; new options |

**Must not be touched:** `internal/cleaner/`, `docs/PRD.md`, `.claude/`. The options only decide which question is asked.

**New modules:** none.

**Safety rules touched**

| Rule | How it is kept |
| --- | --- |
| Marker and name | A marker is required, and wildcard-only patterns are refused |
| Outside Git | `require_git` defaults to `true` for user entries |
| Dependencies are separate | `--yes` alone keeps them; `--deps` is needed as well |
| Check again | `--yes` skips questions, never checks |

## Implementation steps

- [ ] Task 1: Read and check `mappings.yaml`
    - What: strict decoding, defaults, and the complete table of refusals in TECH.md. Add a fuzz test for folder names.
    - Files: `internal/mapping/user.go`, `user_test.go`, `mapping.go`, `mapping_test.go`, `validate.go`, `validate_test.go` (same folder)
    - Skills: `golang-security`, `golang-error-handling`, `golang-testing`
    - Verify: `go test -race ./internal/mapping/...` passes; `go test -run '^$' -fuzz FuzzValidateFolder -fuzztime 30s ./internal/mapping` finds nothing

- [ ] Task 2: Merge with the built-in mappings
    - What: replace, append and turn off entries, and record each entry's source. The Gradle rule follows the built-in entry.
    - Files: `internal/mapping/merge.go`, `internal/mapping/merge_test.go`, `internal/scanner/gradle.go`, `internal/scanner/gradle_test.go`
    - Skills: `golang-safety`, `golang-testing`
    - Verify: `go test -race ./internal/mapping/... ./internal/scanner/...` passes

- [ ] Task 3: Use them, and add `sapu mappings`
    - What: `scan`, `delete` and `--type` use the merged mappings; the new command shows them. The config folder is passed in for tests.
    - Files: `cmd/mappings.go`, `cmd/mappings_test.go`, `cmd/root.go`, `cmd/scan.go`, `cmd/scan_test.go`, `cmd/list.go`, `cmd/list_test.go`, `cmd/delete.go`, `cmd/delete_test.go`, `internal/output/table.go`, `internal/output/table_test.go`
    - Skills: `golang-spf13-cobra`, `golang-cli`
    - Verify: `go test -race ./cmd/... ./internal/output/...` passes

- [ ] Task 4: `--json` for `scan`, `list` and `mappings`
    - What: the documented format, with only JSON on stdout.
    - Files: `internal/output/json.go`, `internal/output/json_test.go`, `cmd/root.go`, `cmd/scan.go`, `cmd/scan_test.go`, `cmd/list.go`, `cmd/list_test.go`, `cmd/mappings.go`, `cmd/mappings_test.go`
    - Skills: `golang-cli`, `golang-structs-interfaces`
    - Verify: `go test -race ./...` passes; each command's stdout decodes as exactly one JSON document

- [ ] Task 5: `--yes`, `--deps` and `--json` for `delete`
    - What: every row of the options table, and the JSON result.
    - Files: `cmd/delete.go`, `cmd/delete_test.go`, `internal/output/json.go`, `internal/output/json_test.go`, `internal/output/report.go`, `internal/output/report_test.go`
    - Skills: `golang-cli`, `golang-security`
    - Verify: `go test -race ./...` passes, with one test case per row

## Edge cases and risks

| Case | Handling |
| --- | --- |
| Symbolic link as `mappings.yaml` | Allowed; many people link their configuration files |
| `mappings.yaml` can't be read | Error, exit `1`; never fall back to built-in mappings silently |
| Mappings changed between `scan` and `delete` | The v4 second check uses the current ones |
| Saved scan holds a type that is now off | The folder is skipped with a reason |
| User entry overlapping a built-in one | One row, with the more cautious rules from v1 |
| Nested modules and repositories | Same checks as built-in types |
| Git missing | User entries are skipped, unless outside Git with `require_git: false` |
| Windows paths in a mapping | Only `/` is accepted; `\` gives an error that says so |
| `require_git: false` with a broad folder name | Allowed outside Git, after marker, name and confirmation. The README explains the risk |
| `--yes` in a scheduled job | Intended; every check still runs, and dependencies are kept |

## Test plan

- [ ] R14: A valid `mappings.yaml` entry works on the next scan; an invalid one stops with the entry named
    - Tested in: Tasks 1, 2, 3
    - How: `TestScan_UserMapping` with a new, a replacing and a disabled entry; `TestLoadUser` checks that each error names the entry
- [ ] R15: Folders that are empty, absolute, `.` or contain `..` are refused
    - Tested in: Task 1
    - How: `TestValidate` with `""`, `/tmp`, `C:\x`, `.`, `./`, `..`, `a/../b` and `../a`, on every platform; plus the fuzz test
- [ ] R16: Without a terminal, `delete` refuses to run unless `--yes` is given, and keeps dependencies unless `--deps` is also given
    - Tested in: Task 5
    - How: `TestDelete_Options`, one case per row of the table in TECH.md, comparing the tree afterwards
- [ ] AC1: Shows every active mapping and whether it is built in or user-defined
    - Tested in: Task 3
    - How: `TestMappings` with one replaced, one added and one disabled entry
- [ ] AC2: Prints machine-readable output
    - Tested in: Tasks 4, 5
    - How: decode stdout of all four commands, including empty results, skipped folders and failures

## Open questions

1. **Should `--yes` with `--dry-run` be allowed?** Default: yes. The preview wins and nothing is deleted.
2. **Is one combined question right for `--deps` without `--yes`?** Default: yes. The alternative is to keep both questions, which would give `--deps` no effect on its own.
3. **What should happen when one matched folder lies inside another?** A user mapping with the output `public`, next to Laravel's `public/build`, would list both folders. The built-in mappings can't cause this. Settle it before v5 starts, because it affects what gets deleted. Default: show only the outer folder, and let it take the more cautious rules of both (dependency over build output, Git required over allowed). The alternative is to refuse such a mapping when it is loaded.
