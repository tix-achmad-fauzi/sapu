# Vibe Coding: 4. Validate

## Usage

```
/vibe-validate {SPEC_DIRECTORY}
```

## Arguments

$ARGUMENTS contains:

- 0 → {SPEC_DIRECTORY}

## Skills

Before validating, read and apply the patterns from these skill files:

- **Always load:**
    - `.claude/skills/golang-how-to/SKILL.md` — Routes to the other Go skills a criterion needs
    - `.claude/skills/golang-testing/SKILL.md` — Test, race detection and coverage patterns for
      verification steps
- **Conditionally load:**
    - `.claude/skills/golang-cli/SKILL.md` — If acceptance criteria cover commands, flags, terminal
      detection, JSON output or exit codes
    - `.claude/skills/golang-security/SKILL.md` and `.claude/skills/golang-safety/SKILL.md` — If
      acceptance criteria cover deletion, the Git guarantee, symbolic links or mapping validation
    - `.claude/skills/golang-concurrency/SKILL.md` — If acceptance criteria cover parallel work
    - `.claude/skills/golang-benchmark/SKILL.md` — If acceptance criteria include a speed target
    - `.claude/skills/golang-lint/SKILL.md` — If lint reports issues
    - `.claude/skills/golang-continuous-integration/SKILL.md` — If acceptance criteria cover CI,
      supported platforms or releases
    - `.claude/skills/golang-documentation/SKILL.md` — If acceptance criteria cover the README or
      contributing guide
    - `.claude/skills/golang-troubleshooting/SKILL.md` — If a check fails and the cause isn't obvious

---

Read AGENTS.md, then PRD.md, TECH.md and PLAN.md from directory $ARGUMENTS[0] of this project before
starting anything.

## Baseline checks

Run these first and record each result:

- `gofmt -l .` and `go mod tidy -diff` (both must print nothing)
- `go vet ./...`
- `golangci-lint run ./...`
- `go build ./...`
- `go test -race ./...`
- Cross-compile for the other platforms: `GOOS=linux go build ./...`, `GOOS=darwin go build ./...` and
  `GOOS=windows go build ./...`

If a tool is missing, report the check as "Not run", never as passed. A successful cross-compile shows
that the code builds there, not that it works there.

## Validation steps

Go through each acceptance criterion in the Test plan section of PLAN.md
one by one and verify whether it is fully met by the current implementation.

For each criterion:

- Check the relevant files and code that were implemented
- Run the verification method described in the Test plan
- Check that the test would fail if the behaviour broke, not only that it passes
- Mark it as done if fully met: [ ] → [x]
- If partially met or not met, describe exactly what is missing or broken

If you run the built binary, use a temporary folder created for the purpose. Never run `delete` against
real projects.

## Summary report

After going through all criteria, produce a summary with four sections:

- Baseline checks: the result of each command, including any not run
- Fully met: list all passing criteria
- Partially met: list criteria with gaps and what is missing
- Not met: list failing criteria and what needs to be implemented

## Next steps

- If all criteria are fully met, confirm the feature is complete and
  suggest running `/vibe-review`
- If any criteria are partially met or not met, create a list of
  remediation tasks and ask for my confirmation before implementing them
- Update PLAN.md to reflect the final validation state of all checkboxes

Do not fix anything yet. Present the validation report and wait for
my confirmation before making any code changes.
