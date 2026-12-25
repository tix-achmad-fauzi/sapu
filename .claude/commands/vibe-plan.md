# Vibe Coding: 2. Plan

## Usage

```
/vibe-plan {SPEC_DIRECTORY}
```

## Arguments

$ARGUMENTS contains:

- 0 → {SPEC_DIRECTORY}

## Skills

Before planning, read and apply the patterns from these skill files:

- **Always load:**
    - `.claude/skills/golang-how-to/SKILL.md` — Routes to the other Go skills the feature needs
    - `.claude/skills/golang-design-patterns/SKILL.md` — Idiomatic Go design, resource handling and
      architecture
    - `.claude/skills/golang-testing/SKILL.md` — Test strategy for the test plan
- **Conditionally load (based on the feature's scope):**
    - `.claude/skills/golang-project-layout/SKILL.md` — If the feature creates the module or adds packages
    - `.claude/skills/golang-structs-interfaces/SKILL.md` — If it adds types or interfaces shared between
      packages
    - `.claude/skills/golang-cli/SKILL.md` and `.claude/skills/golang-spf13-cobra/SKILL.md` — If it adds
      or changes commands, flags, output or exit codes
    - `.claude/skills/golang-concurrency/SKILL.md` — If it adds goroutines or worker pools
    - `.claude/skills/golang-security/SKILL.md` and `.claude/skills/golang-safety/SKILL.md` — If it
      deletes files, runs external programs or handles user-supplied paths
    - `.claude/skills/golang-popular-libraries/SKILL.md` and
      `.claude/skills/golang-dependency-management/SKILL.md` — If it needs a new dependency
    - `.claude/skills/golang-continuous-integration/SKILL.md` — If it covers CI or releases

---

Read AGENTS.md, then, based on PRD.md and TECH.md from directory $ARGUMENTS[0] of this project,
create a detailed implementation plan for this feature. Structure the plan as follows:

## Summary

A brief paragraph describing what will be built and why, in your own words.
If your understanding differs from or contradicts anything in PRD.md or TECH.md,
flag it explicitly before proceeding.

## Assumptions

List any assumptions you are making that are not explicitly stated in the
documents.
If there are ambiguities that could affect implementation, call them out here
so I can clarify before you start coding.

## Impact analysis

- Files to be created (with purpose of each)
- Files to be modified (with reason for each change)
- Files that must NOT be touched
- New Go modules required, with the reason the standard library is not enough
- Safety rules in AGENTS.md that this feature touches, and how each is kept

## Implementation steps

Break the work into small, sequential, reviewable tasks. Each task must leave the module building
with its tests passing, and must include its own tests.
Format each task as a Markdown checkbox so progress can be tracked:

- [ ] Task 1: [title]
    - What: [what will be implemented]
    - Files: [which files are affected, including `_test.go`, `go.mod` and `go.sum`]
    - Skills: [which skills under `.claude/skills/` apply]
    - Verify: [exact command, such as `go test -race ./internal/mapping/...`, and expected result]

- [ ] Task 2: [title]
    - What: [what will be implemented]
    - Files: [which files are affected, including `_test.go`, `go.mod` and `go.sum`]
    - Skills: [which skills under `.claude/skills/` apply]
    - Verify: [exact command and expected result]

(continue for all tasks)

## Edge cases and risks

List potential edge cases, failure scenarios, or technical risks identified
from TECH.md and the codebase. For each, note how it will be handled. Consider at least symbolic links,
permission errors, nested modules, nested Git repositories, missing Git and Windows paths.

## Test plan

For each acceptance criterion in PRD.md, describe exactly how it will be tested.
Map each criterion to a specific task number from the implementation steps
above. Use the requirement's own ID when it has one, and AC1, AC2 and so on otherwise.
Format each as a checkbox so validation progress can be tracked:

- [ ] R1: [acceptance criterion copied exactly from PRD.md]
    - Tested in: Task [number]
    - How: [test name or verification method]

## Open questions

List anything that needs my input or decision before or during implementation.

---

Do not write any code yet. Present the plan and wait for my approval.
I will either confirm to proceed, request changes, or answer your open
questions.
Once I approve, save the plan as PLAN.md in the directory $ARGUMENTS[0] of this project.
