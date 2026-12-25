# Vibe Coding: 3. Build All

## Usage

```
/vibe-build-all {SPEC_DIRECTORY}
```

## Arguments

$ARGUMENTS contains:

- 0 → {SPEC_DIRECTORY}

## Skills

Before implementing, read and apply the patterns from these skill files:

- **Always load:**
    - `.claude/skills/golang-how-to/SKILL.md` — Routes to the other Go skills a task needs
    - `.claude/skills/golang-code-style/SKILL.md` and `.claude/skills/golang-naming/SKILL.md` — Code
      style and naming
    - `.claude/skills/golang-error-handling/SKILL.md` — Creating, wrapping and handling errors
    - `.claude/skills/golang-testing/SKILL.md` and `.claude/skills/golang-stretchr-testify/SKILL.md` —
      Tests that ship with each task
- **Conditionally load (based on each task's scope in PLAN.md, including its "Skills" field):**
    - `.claude/skills/golang-project-layout/SKILL.md` — If the task creates the module or adds packages
    - `.claude/skills/golang-design-patterns/SKILL.md` and
      `.claude/skills/golang-structs-interfaces/SKILL.md` — If the task adds components, types or
      interfaces
    - `.claude/skills/golang-cli/SKILL.md` and `.claude/skills/golang-spf13-cobra/SKILL.md` — If the
      task touches commands, flags, output or exit codes
    - `.claude/skills/golang-concurrency/SKILL.md` and `.claude/skills/golang-context/SKILL.md` — If the
      task uses goroutines, worker pools or cancellation
    - `.claude/skills/golang-security/SKILL.md` and `.claude/skills/golang-safety/SKILL.md` — If the task
      deletes files, runs `git` or handles user-supplied paths or mappings
    - `.claude/skills/golang-performance/SKILL.md` and `.claude/skills/golang-benchmark/SKILL.md` — If
      the task has a speed target
    - `.claude/skills/golang-dependency-management/SKILL.md` — If the task changes `go.mod`
    - `.claude/skills/golang-lint/SKILL.md` — If the task changes `.golangci.yml` or lint reports issues
    - `.claude/skills/golang-continuous-integration/SKILL.md` — If the task changes CI or releases
    - `.claude/skills/golang-documentation/SKILL.md` — If the task writes the README, contributing guide
      or changelog
    - `.claude/skills/golang-troubleshooting/SKILL.md` — If a build or test failure isn't obvious

---

Read AGENTS.md, then PRD.md, TECH.md and PLAN.md from directory $ARGUMENTS[0] of this project before
starting anything.
Confirm your understanding of the current state by listing:

- Which tasks are still unchecked in PLAN.md
- Which tasks are already checked as done
- Any open questions from PLAN.md that are still unanswered

Then implement **every unchecked task** in PLAN.md order, one after another, without waiting for
confirmation between tasks. Follow these rules strictly:

## Rules

- Process tasks in the order they appear in PLAN.md (do not skip ahead or reorder)
- For each task, only modify files listed under that task's "Files" field in PLAN.md
  (`go.mod` and `go.sum` may also change when the task adds an approved dependency)
- Do not refactor, rename, or reorganize anything outside the current task's scope
- Follow all conventions and safety rules described in AGENTS.md
- Follow all technical decisions described in TECH.md
- If you encounter something that contradicts PRD.md, TECH.md, or PLAN.md,
  stop and flag it to me before continuing
- If you are unsure about anything that blocks a correct implementation, ask before writing code
- Do **not** pause for confirmation after each task — continue to the next unchecked task
  automatically until all are done or a blocker stops the run

## After completing each task

- Run the verification step described in the task's "Verify" field
- Run `gofmt -l .`, `go vet ./...`, `go build ./...` and `go test -race ./...`, plus
  `golangci-lint run ./...` when it is installed and configured. Say so if lint could not run
- If you try the built binary, run `delete` only against a temporary folder created for the purpose
- Fix any errors or failures before marking the task as done. Never weaken a test or a safety rule to
  get there
- Update PLAN.md by marking the completed task checkbox as done: [ ] → [x]
- Briefly note what was implemented (keep it short; full rollup comes at the end)
- Immediately proceed to the next unchecked task

## After all tasks are complete (or the run stops)

- Show a consolidated summary: tasks completed, files changed, verifications run, and any
  remaining unchecked tasks
- If the run stopped early, list what was done and what is still pending

## If you hit a blocker

- Do not work around it silently
- Stop, describe the blocker clearly, and suggest options for how to resolve it
- Wait for my decision before continuing
- Do not mark the blocked task as done; leave later tasks unchecked
