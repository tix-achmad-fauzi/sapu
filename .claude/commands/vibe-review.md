# Vibe Coding: 5. Review

## Usage

```
/vibe-review {SPEC_DIRECTORY} {SCOPE}
```

## Arguments

$ARGUMENTS contains:

- 0 → {SPEC_DIRECTORY}
- 1 → {SCOPE} (optional, default: `diff`)
    - `all` — Full project review
    - `diff` — Only changed files (based on `git diff`)
    - `package:<path>` — Specific Go package (e.g., `package:internal/scanner`)
    - `file:<path>` — Single file (e.g., `file:internal/cleaner/cleaner.go`)

## Skills

Before reviewing, read and apply the patterns from these skill files:

- **Always load:**
    - `.claude/skills/golang-how-to/SKILL.md` — Routes to the other Go skills the scope needs
    - `.claude/skills/golang-code-style/SKILL.md` and `.claude/skills/golang-naming/SKILL.md` — Style and
      naming
    - `.claude/skills/golang-error-handling/SKILL.md` — Error creation, wrapping and handling
    - `.claude/skills/golang-safety/SKILL.md` and `.claude/skills/golang-security/SKILL.md` — Nil, slice
      and map pitfalls, path traversal and command execution
    - `.claude/skills/golang-testing/SKILL.md` — Test quality and coverage gaps
- **Conditionally load (based on the files in scope):**
    - `.claude/skills/golang-design-patterns/SKILL.md` and
      `.claude/skills/golang-structs-interfaces/SKILL.md` — If types, interfaces or package boundaries
      change
    - `.claude/skills/golang-project-layout/SKILL.md` — If packages are added or moved
    - `.claude/skills/golang-cli/SKILL.md` and `.claude/skills/golang-spf13-cobra/SKILL.md` — If `cmd/`
      or output code is in scope
    - `.claude/skills/golang-concurrency/SKILL.md` and `.claude/skills/golang-context/SKILL.md` — If
      goroutines, channels, locks or cancellation are in scope
    - `.claude/skills/golang-performance/SKILL.md` — If walking or measuring folders is in scope
    - `.claude/skills/golang-stretchr-testify/SKILL.md` — If test files are in scope
    - `.claude/skills/golang-lint/SKILL.md` — If `.golangci.yml` or `//nolint` comments are in scope
    - `.claude/skills/golang-dependency-management/SKILL.md` — If `go.mod` or `go.sum` is in scope
    - `.claude/skills/golang-continuous-integration/SKILL.md` — If CI or release files are in scope
    - `.claude/skills/golang-documentation/SKILL.md` — If exported APIs or documentation are in scope

---

Read PRD.md, TECH.md and PLAN.md from directory $ARGUMENTS[0] of this project before starting
anything. Also read AGENTS.md to understand the codebase conventions and constraints.

## Scope resolution

Resolve the review scope based on $ARGUMENTS[1]:

- If scope is `diff` or not provided: compare with the default branch (`main`, or `master` if there is no
  `main`) using `git diff <default-branch> --name-only`. On the default branch itself, use
  `git diff HEAD~1 --name-only`. Add untracked files from `git ls-files --others --exclude-standard`.
  If there is no earlier commit to compare with, review all files and say so
- If scope is `all`: review every `.go` file, plus `go.mod`, embedded mapping files, and CI and release
  configuration
- If scope is `package:<path>`: review all files in that directory, including tests
- If scope is `file:<path>`: review only that file

`.claude/` is never in scope.

## Automated checks

Run these and use the results as evidence. Report any tool that is missing as "Not run".

- `gofmt -l .`, `go vet ./...` and `golangci-lint run ./...`
- `go test -race -cover ./...`
- `govulncheck ./...`

## Review dimensions

For each file or change in scope, evaluate the following dimensions. Mark a dimension "N/A" when nothing
in scope relates to it.

### 1. Deletion Safety

- Every safety rule in AGENTS.md holds on every path that can delete a file
- The mapping and Git checks run again just before each deletion
- Any Git output, error or missing `git` binary leads to a skip, never to a deletion
- Deletion goes through `os.Root`; symbolic links are never followed
- `--dry-run` cannot reach the deletion code
- Dependencies are deleted only after their own confirmation or with `--deps`

### 2. Architecture & Design

- Package boundaries match AGENTS.md; no business logic in `cmd/`
- No import cycles, and no package-level mutable state
- Interfaces are small and defined where they are used, not added without a need
- Dependencies such as the Git check are passed in, so that tests can replace them
- Useful zero values and simple constructors

### 3. CLI Behaviour

- Commands, flags and defaults match PRD.md
- Cobra commands use `RunE` and argument validators
- Results go to stdout and diagnostics to stderr
- `--json` prints only valid JSON
- Exit codes follow PRD.md
- Without a terminal, `delete` refuses to run unless `--yes` is given
- Only `y` or `yes` confirms

### 4. Mapping & Scanning

- A folder without its marker file is never listed
- Nested modules and mixed stacks are found at any depth; each folder is counted once
- The scan does not descend into matched folders or `.git`
- User mappings are validated, and unsafe folder names are refused

### 5. Error Handling & Resilience

- No ignored errors; errors are wrapped with `%w` and useful context
- Errors are handled or returned, never both
- One unreadable or locked folder does not stop the rest
- `errors.Is` or `errors.As` is used instead of comparing messages
- No `panic` for expected conditions
- Messages tell the user what to do next, such as the missing `.gitignore` entry

### 6. Security

- External commands use `exec.Command` with separate arguments, with `--` before paths
- User-supplied paths and YAML are validated
- Terminal output can't be corrupted by control characters in file names
- Saved files have suitable permissions
- No network calls or usage tracking
- No reachable known vulnerabilities

### 7. Concurrency & Performance

- Worker counts are limited, and every goroutine ends
- No data races; shared results are protected or passed through channels
- Cancellation reaches the scan and any running `git` process
- No repeated walks of the same folder
- Performance claims are backed by a benchmark

### 8. Code Quality

- Idiomatic names, without stuttering such as `scanner.ScannerConfig`
- Early returns and short functions with one purpose
- No dead code, commented-out blocks or leftover TODO items
- Doc comments on exported identifiers
- Magic numbers and strings extracted into constants
- Each `//nolint` names its linter and gives a reason

### 9. Testing Coverage

- Table-driven tests with named subtests, using testify consistently
- Both outcomes of each branch and all error paths are covered
- The test cases required by the PRD are present, such as tracked files in ignored folders, links that
  leave the path and nested Git repositories
- Tests use `t.TempDir()` and never touch real user folders or Git settings
- Tests check behaviour, and would fail if it broke

### 10. Portability, Dependencies & Configuration

- Paths use `filepath`; no assumptions about separators, case or permissions
- Code works on Linux, macOS and Windows
- `go.mod` is tidy, and each dependency is justified
- The `go` directive supports every API used
- `.golangci.yml`, CI and release configuration match AGENTS.md

## Output format

Generate the review report as a structured markdown document saved to
`$ARGUMENTS[0]/REVIEW.md` with the following structure:

### Header

- **Project:** [infer from context or directory name]
- **Review Scope:** [resolved scope]
- **Reviewed By:** Claude (AI Code Reviewer)
- **Date:** [today's date]
- **PRD Alignment:** [Yes / Partial / No — based on loaded context]

### Executive Summary

2-4 sentence summary of overall code health, major risks, and readiness.

- **Overall Score:** [score]/10
- **Verdict:** Approved / Approved with Changes / Requires Rework

### Findings by Severity

Organize findings into four severity tables, each with columns:
`#`, `File`, `Line`, `Issue`, `Recommendation`

- Critical (Must Fix Before Merge) — any broken safety rule from AGENTS.md belongs here
- Major (Should Fix)
- Minor (Nice to Fix)
- Suggestion (Optional Improvements)

### Automated Checks

Table with columns: `Command`, `Result` — including any check that was not run.

### Dimension Scores

Table with columns: `Dimension`, `Score (/10)`, `Notes` — one row per review dimension.

### PRD & Tech Spec Alignment

List any features or behaviors in PRD/TECH that are missing, incorrectly implemented, or at risk.

### Positive Highlights

Call out 3-5 things done well to reinforce good patterns.

### Action Items

Checkbox list of actionable items derived from findings, with priority (P0/P1/P2).

### Appendix: Files Reviewed

List all files included in the review scope.

---

After generating and saving the report:

- Print a summary of Critical and Major findings to the console
- If any Critical findings exist, output: "MERGE BLOCKED — resolve Critical issues first."
- If there are Major but no Critical findings, output: "CHANGES REQUESTED — address Major issues."
- If only Minor/Suggestions, output: "LGTM with minor suggestions."

Do not fix anything yet. Present the review report and wait for
my confirmation before making any changes.
