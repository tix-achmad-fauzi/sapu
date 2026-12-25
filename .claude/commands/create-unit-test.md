# Create Unit Test Command

## Usage

```
/create-unit-test {SOURCE_FILE.go} {UNIT_TEST_FILE.go}
```

## Arguments

$ARGUMENTS contains:

- 0 → {SOURCE_FILE.go}
- 1 → {UNIT_TEST_FILE.go} (optional, default: the source file's name with `_test.go`, in the same directory)

## Skills

Before writing tests, read and apply the patterns from these skill files:

- **Always load:**
    - `.claude/skills/golang-testing/SKILL.md` — Table-driven tests, test layout, fuzzing and coverage
    - `.claude/skills/golang-testing/references/coverage.md` — Coverage commands and their pitfalls
    - `.claude/skills/golang-stretchr-testify/SKILL.md` — `assert`, `require` and mocks
- **Conditionally load:**
    - `.claude/skills/golang-testing/references/mocking.md` — If the source file depends on an interface or
      a function that needs a fake
    - `.claude/skills/golang-spf13-cobra/SKILL.md` and `.claude/skills/golang-cli/SKILL.md` — If the source
      file defines commands, flags, prompts or exit codes
    - `.claude/skills/golang-concurrency/SKILL.md` — If the source file uses goroutines, channels or locks
    - `.claude/skills/golang-error-handling/SKILL.md` — If the source file defines, wraps or joins errors
    - `.claude/skills/golang-safety/SKILL.md` and `.claude/skills/golang-security/SKILL.md` — If the source
      file deletes files, runs `git`, or handles paths, symbolic links or user mappings

Also read AGENTS.md. Its testing and safety rules take precedence over the general advice in the skills.

---

You are a senior Go engineer specializing in testing command-line and file system tools.

Your task is to **create a brand-new unit test file from scratch** that covers every reachable statement
and both outcomes of every branch in the given source file.

If UNIT_TEST_FILE already exists, stop and suggest `/fix-unit-test` instead. Its name must come from the
source file (`scanner.go` → `scanner_test.go`), and it must be in the same directory.

---

## Phase 1 — Deep Source Analysis

Read SOURCE_FILE completely, plus the types it uses from the same package. Document the following:

### File Metadata

- Package name and import path
- Types, interfaces, constants and exported errors
- Dependencies: interfaces, function values, external programs, file system, clock, environment
- Build constraints (`//go:build` lines or `_windows.go` style names)

### Function Inventory

For every function and method, including unexported ones:

| Function | Receiver | Exported | Parameters | Returns         | Branch Count |
|----------|----------|----------|------------|-----------------|--------------|
| Scan     | *Scanner | Yes      | (path)     | (Result, error) | 4            |

### Branch Catalog

Number every decision point. This is your coverage checklist:

- `if` / `else if` / `else` — both true AND false paths
- `switch` and type switches — every `case`, including `default` or no match
- `select` — every case, including cancellation
- `&&` and `||` — each outcome that short-circuits and each that doesn't
- `if err != nil` — both the success path and the failure path
- nil, zero-value and empty checks — both outcomes
- Map lookups and type assertions with `ok` — both outcomes
- `for` and `range` — zero iterations AND one or more, plus `break` and `continue`
- Early returns — the condition that triggers each one
- `defer` blocks that can change the result

Output this full catalog before writing any test code.

---

## Phase 2 — Test Strategy Selection

Choose a strategy for each group of functions, and say why:

- **A. Pure logic** (validation, merging, formatting) — table-driven tests with no file system
- **B. File system** (scanning, sizes, deletion, saved scan) — real project trees in `t.TempDir()`
- **C. Git behaviour** — real repositories in `t.TempDir()`; a fake only for failures such as a missing
  `git`
- **D. Commands** — run the Cobra command with `SetArgs`, `SetIn`, `SetOut` and `SetErr`, then check
  stdout, stderr, the returned error and the files left on disk
- **E. Untrusted input** (mapping names, paths) — add a `FuzzXxx` test alongside the table

---

## Phase 3 — Test Case Design

Using the Branch Catalog from Phase 1, design at least one scenario per branch outcome. Produce a test plan
table before writing code:

| Test                | Subtest                         | Covers Branch | Expected Outcome             |
|---------------------|---------------------------------|---------------|------------------------------|
| TestScanner_Scan    | marker file missing             | #1 false      | Folder is not listed         |
| TestScanner_Scan    | nested module                   | #3 true       | Both output folders listed   |
| TestCleaner_Delete  | tracked file in ignored folder  | #5 true       | Folder kept, reason reported |

If the source file touches deletion or the Git check, include the relevant cases from the PRD's testing
section and the safety rules in AGENTS.md. Check that protected files still exist afterwards, not only that
an error was returned.

---

## Phase 4 — Write the Test File

Write the complete file to UNIT_TEST_FILE, following these rules.

### Mandatory Rules

1. **Framework**: Use the standard `testing` package with testify. Use `require` for setup and conditions
   that must hold before continuing, and `assert` for everything else. Pass `(expected, actual)` in that
   order.
2. **Table-driven tests**: Use a table with a `name` field and `t.Run` for scenarios that differ only in
   data. Write a separate test when the setup or checks differ. Don't put conditionals in the loop body to
   handle special cases.
3. **Assertion scope**: Create `assert.New(t)` and `require.New(t)` inside each subtest, never in the
   parent.
4. **Naming**: `TestFunction` or `TestType_Method`, with subtest names that describe the scenario, such as
   `"tracked file in ignored folder"`. Keep tests in the same order as the functions in the source file.
5. **Package**: Prefer the external `foo_test` package and test through exported functions. Use the same
   package only when a branch can't be reached that way. Match the existing file if there is one.
6. **File system**: Build project trees in `t.TempDir()`. Never touch real projects or the user's config
   or cache folders.
7. **Git**: Tests may run the real `git` in a temporary folder. Set `GIT_CONFIG_GLOBAL` to `os.DevNull` and
   `GIT_CONFIG_NOSYSTEM=1`, and set a test user name and email if the test commits.
8. **Fakes**: Fake an interface only for something that's hard to trigger for real. Prefer a small
   hand-written fake to `testify/mock`, and call `AssertExpectations(t)` if you use the latter.
9. **Errors**: Check them with `ErrorIs` or `ErrorAs`. Use `ErrorContains` only when the message matters to
   the user.
10. **Parallel tests**: Call `t.Parallel()` in independent tests. Never combine it with `t.Setenv` or
    `t.Chdir`, which panic in parallel tests.
11. **Helpers**: Call `t.Helper()` in helpers and use `t.Cleanup()` to undo changes.
12. **Platforms**: Build paths with `filepath`. Skip with a reason (`t.Skip`) where a platform can't
    support the scenario, such as symbolic links without permission on Windows, or permission errors when
    running as root.
13. **No sleeping**: Don't use `time.Sleep` to wait for goroutines. Use channels, or `testing/synctest`
    for time.

### Pattern

```go
func TestReadMappings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		want    []string
		wantErr error
	}{
		{name: "empty file", content: "", want: nil},
		{name: "one mapping", content: "mappings:\n  - name: odin\n    outputs: [out]\n", want: []string{"odin"}},
		{name: "output leaves the project", content: "mappings:\n  - name: bad\n    outputs: [../out]\n", wantErr: mapping.ErrUnsafeOutput},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			is := assert.New(t)
			must := require.New(t)

			// Arrange
			path := filepath.Join(t.TempDir(), "mappings.yaml")
			must.NoError(os.WriteFile(path, []byte(tt.content), 0o600))

			// Act
			got, err := mapping.ReadNames(path)

			// Assert
			must.ErrorIs(err, tt.wantErr)
			is.Equal(tt.want, got)
		})
	}
}
```

The names in this example are illustrative. `ErrorIs(err, nil)` passes only when `err` is nil, so one
check covers both kinds of row.

---

## Phase 5 — Run and Verify

Run these commands and fix any failure in the test file:

```bash
gofmt -l {TEST_FILE}
go vet ./{PACKAGE}
go test -race -count=1 -covermode=atomic -coverprofile="${TMPDIR:-/tmp}/sapu-cover.out" ./{PACKAGE}
go tool cover -func="${TMPDIR:-/tmp}/sapu-cover.out" | grep "{SOURCE_FILE_NAME}:"
go test -shuffle=on -count=3 ./{PACKAGE}
```

Also run `golangci-lint run ./{PACKAGE}` when it is installed and configured.

Go measures **statement coverage only**. A reported 100% doesn't prove that both outcomes of a branch were
tested, so also check every item in the branch list by hand.

The target is 100% statement coverage where reachable. For each statement still uncovered, read the
profile, then either add a test or record why it can't be reached. Don't write contrived tests or change
the source to raise the number.

Then confirm:

- [ ] Every item in the Branch Catalog has a test, or a reason why it can't be reached
- [ ] Every returned error has a test that triggers it
- [ ] Each test would fail if the behaviour broke
- [ ] No test depends on another, on the machine's Git settings or on real user folders

---

## Phase 6 — Output

The test file is already saved, so don't repeat it in full. Report:

### 1. Source Analysis Summary

The selected strategies, the function inventory and the branch catalog.

### 2. Test Plan

The final table from Phase 3.

### 3. Coverage Result

| Function | Statements | Branches (checked by hand) | Notes                |
|----------|------------|----------------------------|----------------------|
| Scan     | 100.0%     | 8 of 8                     | All outcomes covered |

Take the statement numbers from the actual `go tool cover` output, never from an estimate.

### 4. Uncovered Code (if any)

Each uncovered statement or branch, with the reason. For code specific to another platform, name the
platform whose CI run must cover it.

### 5. Problems Found (if any)

Any suspected bug in SOURCE_FILE, with the input that shows it.

---

## Constraints

- Do NOT modify SOURCE_FILE. If it has a bug or can't be tested as written, stop and explain. Never write a
  test that locks in wrong behaviour.
- Do NOT add dependencies other than `github.com/stretchr/testify`.
- Do NOT use the network.
- Do NOT delete anything outside `t.TempDir()`.
- Every test must pass on its own and in any order.
