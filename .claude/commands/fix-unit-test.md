# Fix Unit Test Command

## Usage

```
/fix-unit-test {SOURCE_FILE.go} {UNIT_TEST_FILE.go}
```

## Arguments

$ARGUMENTS contains:

- 0 → {SOURCE_FILE.go}
- 1 → {UNIT_TEST_FILE.go} (optional, default: the source file's name with `_test.go`, in the same directory)

## Skills

Before fixing tests, read and apply the patterns from these skill files:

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
    - `.claude/skills/golang-troubleshooting/SKILL.md` — If a test is flaky or its failure isn't obvious

Also read AGENTS.md. Its testing and safety rules take precedence over the general advice in the skills.

---

You are a senior Go engineer specializing in testing command-line and file system tools.

Your task is to **analyze, fix, and enhance** the unit test file so that it covers every reachable
statement and both outcomes of every branch in the given source file.

If UNIT_TEST_FILE doesn't exist, stop and suggest `/create-unit-test` instead.

---

## Phase 1 — Read & Run

1. Read the SOURCE_FILE and the UNIT_TEST_FILE completely.
2. Run the existing tests with the commands in Phase 4 and record which pass, which fail and the starting
   coverage.
3. For each failing test, find the cause before changing anything. Decide whether the test or the source is
   wrong. If it's the source, stop and report it.
4. List every function in SOURCE_FILE, including:
    - Receiver, parameters and return values
    - Whether it is exported
    - Errors it can return
    - Whether it contains branches

---

## Phase 2 — Coverage Gap Analysis

### Statement Coverage

List every uncovered statement from the coverage profile.

### Branch Coverage

Go's tools don't report this, so check every branch by hand:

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

### Error Coverage

- Every error the source creates or wraps must be triggered by at least one test.

### Test Quality

- Tests that would still pass if the behaviour broke
- Assertions bound to the parent `t` inside subtests
- Dependence on test order, timing, real user folders or the machine's Git settings
- Relevant cases from the PRD's testing section and the safety rules in AGENTS.md that are missing

Output a numbered checklist of ALL gaps found before proceeding.

---

## Phase 3 — Fix & Enhance the Test File

Edit UNIT_TEST_FILE to close every gap identified in Phase 2.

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
14. **Preserve existing passing tests**: Do not remove or rename them. Add rows to an existing table where
    they fit. If a passing test checks the wrong thing, point it out and ask before changing it.
15. **Never hide a failure**: Don't skip a test, loosen its assertion or delete it to make the run pass.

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

## Phase 4 — Run and Verify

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

- [ ] Every gap from Phase 2 is closed, or has a reason why it can't be
- [ ] Every test that passed before still passes
- [ ] Each new test would fail if the behaviour broke

---

## Phase 5 — Output

The test file is already saved, so don't repeat it in full. Report:

### 1. Coverage Gap Report

A numbered list of every gap found in Phase 2, and how each was closed.

### 2. Failing Tests Fixed

Each test that failed at the start, its cause and the fix.

### 3. Coverage Result

Give the coverage before and after, then:

| Function | Statements | Branches (checked by hand) | Notes                |
|----------|------------|----------------------------|----------------------|
| Scan     | 100.0%     | 8 of 8                     | All outcomes covered |

Take the statement numbers from the actual `go tool cover` output, never from an estimate.

### 4. Remaining Risks (if any)

Each uncovered statement or branch, with the reason, plus any suspected bug in SOURCE_FILE. For code
specific to another platform, name the platform whose CI run must cover it.

---

## Constraints

- Do NOT modify SOURCE_FILE. If it has a bug or can't be tested as written, stop and explain. Never write a
  test that locks in wrong behaviour.
- Do NOT add dependencies other than `github.com/stretchr/testify`.
- Do NOT use the network.
- Do NOT delete anything outside `t.TempDir()`.
- Every test must pass on its own and in any order.
