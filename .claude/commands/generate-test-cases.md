# Generate Test Cases Command

## Usage

```
/generate-test-cases {SOURCE_DOCUMENT_DIRECTORY} {SOURCE}
```

Example:

```
/generate-test-cases docs/specs/read-only-core internal/scanner
```

## Arguments

`$ARGUMENTS` contains:

- 0 → `{SOURCE_DOCUMENT_DIRECTORY}` — directory containing `PRD.md` and `TECH.md`
- 1 → `{SOURCE}` — path to a Go package directory or a single `.go` file

Output: `{SOURCE_DOCUMENT_DIRECTORY}/TEST-CASES.md`

## Skills

Before generating test cases, read and apply the patterns from these skill files:

- **Always load:**
    - `.claude/skills/golang-testing/SKILL.md` — Go testing approach, so that each scenario can become a
      test
- **Conditionally load:**
    - `.claude/skills/golang-cli/SKILL.md` — If the source involves commands, flags, prompts, output or
      exit codes
    - `.claude/skills/golang-safety/SKILL.md` and `.claude/skills/golang-security/SKILL.md` — If the
      source deletes files, runs `git`, or handles paths, symbolic links or user mappings
    - `.claude/skills/golang-concurrency/SKILL.md` — If the source uses goroutines or worker pools
    - `.claude/skills/golang-error-handling/SKILL.md` — If the source collects or translates errors

---

You are a senior QA analyst who bridges product, engineering, and business teams. Your task is to
**analyze product requirements and source code, then produce a comprehensive, human-readable test
specification** as a Markdown document named `TEST-CASES.md`.

The output must be **understandable by non-developers** (QA analysts, Product Managers, business
stakeholders) while still being precise enough for developers to implement. Use plain English
throughout. Avoid raw code, technical jargon, or framework-specific terms in the main body of each
test case.

---

## Input

Parse the two arguments from `$ARGUMENTS`:

- 0 → `SOURCE_DOCUMENT_DIRECTORY` — read `PRD.md` and `TECH.md` from this directory
- 1 → `SOURCE` — the Go package or file to analyze for behavioral coverage

---

## Phase 1 — Gather Source Material

### 1.1 Read Product Documents

Read `{SOURCE_DOCUMENT_DIRECTORY}/PRD.md` completely. Extract:

- **Feature name and goal** — what the feature is and why it exists
- **User stories** — what users want to achieve
- **Functional requirements** — what the system must do
- **Acceptance criteria** — the exact conditions that define "done"
- **Non-functional requirements** — performance, reliability, security rules
- **Out of scope** — what is explicitly excluded

Read `{SOURCE_DOCUMENT_DIRECTORY}/TECH.md` completely. Extract:

- **System flow** — how data moves through the tool (mappings → scan → Git check → saved result →
  delete)
- **Edge cases and error handling** — scenarios documented by engineers
- **Configurations** — command options, `mappings.yaml` entries and limits that affect behavior
- **External programs** — such as Git, and what happens when they are missing or fail

### 1.2 Read the Source

Read `SOURCE` completely, leaving out `_test.go` files. Extract:

- All exported functions, methods and commands, and their behavioral intent
- Every decision point (if/else, switch cases, early returns, returned errors, nil and empty checks,
  loops)
- Options and configuration read at runtime
- External programs run, and files read, written or deleted

---

## Phase 2 — Requirement Traceability Map

Before designing test cases, build a traceability map linking every acceptance criterion from the
PRD to one or more test scenarios:

Use the requirement's own ID (such as `R7`) when the PRD has one, and `AC-1`, `AC-2` and so on otherwise.

| ID   | Acceptance Criteria (from PRD) | Test Scenario IDs |
|------|--------------------------------|-------------------|
| R1   | (paste exact text)             | TC-01, TC-02      |
| R2   | …                              | TC-03             |

Every acceptance criterion **must** have at least one test scenario. Flag any AC with no coverage
as `⚠️ UNCOVERED`.

---

## Phase 3 — Test Scenario Design

Design test scenarios using **plain-language BDD format** (Given / When / Then). Group scenarios
by feature area, not by method name.

Apply these categories:

### Happy Path Scenarios

Scenarios where everything works as expected — valid data, feature enabled, normal operation.

### Options & Mapping Scenarios

Scenarios testing what the user can change: command options and their combinations, user mappings,
disabled mappings, invalid mappings.

### Edge Case Scenarios

Boundary conditions: empty folders, nested modules, mixed stacks, one folder matching several types,
unusual file names, projects outside Git.

### Error & Resilience Scenarios

What happens when something goes wrong: Git missing or failing, locked or forbidden folders, a damaged
saved scan, interrupted processing.

### File Safety Scenarios

Proof that nothing is deleted by mistake: files Git tracks or doesn't ignore are kept, links are never
followed, nothing outside the chosen path is touched, dependencies are kept unless chosen, and a preview
changes nothing.

---

## Phase 4 — Write `TEST-CASES.md`

Produce the complete Markdown file and **write it to `{SOURCE_DOCUMENT_DIRECTORY}/TEST-CASES.md`**.

Use this exact document structure:

---

```markdown
# Test Cases — {Feature Name}

> **Feature:** {Feature name from PRD}  
> **Source:** `{path of the Go package or file}`  
> **PRD:** `{SOURCE_DOCUMENT_DIRECTORY}/PRD.md`  
> **TECH:** `{SOURCE_DOCUMENT_DIRECTORY}/TECH.md`  
> **Generated:** {today's date}  
> **Status:** Draft — pending QA review

---

## 1. Feature Summary

{2–4 sentence plain-English summary of what the feature does, who benefits from it, and how it
is triggered. Written for a non-technical reader.}

---

## 2. Scope

### In Scope

{Bullet list of what is tested, drawn from PRD functional requirements.}

### Out of Scope

{Bullet list of what is explicitly excluded, drawn from PRD "Out of Scope" section.}

---

## 3. Requirement Traceability

| ID         | Acceptance Criteria  | Test Scenario IDs |
|------------|----------------------|-------------------|
| R1         | .................... | TC-01, TC-02      |

---

## 4. Test Scenarios

> **How to read a scenario**
> - **Given** — the starting condition before the action happens
> - **When** — the action or event that triggers the behavior
> - **Then** — the expected outcome that must be verified
> - **Priority** — P1 (must pass before release), P2 (important), P3 (nice to have)

---

### 4.1 Happy Path

---

#### TC-01 — {Short descriptive title}

| Field        | Value |
|--------------|-------|
| **ID**       | TC-01 |
| **Priority** | P1 |
| **Category** | Happy Path |
| **Covers**   | R1 |

**Given**  
{Describe the pre-existing state of the system in plain English. E.g. "A Maven
project has a `target` folder that Git ignores."}

**When**  
{Describe the trigger or action. E.g. "The user runs `sapu scan` in the project folder."}

**Then**

- {Expected outcome 1, written as a plain statement. E.g. "The `target` folder is listed exactly
  once."}
- {Expected outcome 2. E.g. "Its type is shown as Maven, with its size."}
- {Expected outcome 3. E.g. "Nothing on disk has changed."}

**Notes**  
{Any clarification, data example, or reference to the tech spec. Optional.}

---

(repeat a section per scenario)

---

### 4.2 Options & Mappings

---

#### TC-XX — A built-in mapping is turned off

…

---

### 4.3 Edge Cases

---

#### TC-XX — {Short descriptive title}

…

---

### 4.4 Error & Resilience

---

#### TC-XX — {Short descriptive title}

…

---

### 4.5 File Safety

---

#### TC-XX — {Short descriptive title}

…

---

## 5. Coverage Matrix

| Scenario ID | Title | Priority | Covers | Category |
|-------------|-------|----------|------------|----------|
| TC-01 | … | P1 | R1 | Happy Path |

---

## 6. Non-Functional Checks

| Check | Expectation | Source |
|-------|-------------|--------|
| Speed | Scanning 200 projects takes under 10 seconds on a laptop SSD | PRD.md |
| Platforms | Behaves the same on Linux, macOS and Windows | PRD.md |
| Privacy | Makes no network calls | PRD.md |

---

## 7. Test Execution Checklist

- [ ] All P1 scenarios pass
- [ ] All P2 scenarios pass
- [ ] All acceptance criteria are covered (no ⚠️ UNCOVERED items in traceability table)
- [ ] Edge cases verified manually or via unit test
- [ ] Non-functional checks reviewed with tech lead
- [ ] Tests use temporary folders only, never real projects

---

## 8. Technical Notes *(for developers only)*

> This section is optional. Skip if the audience is non-technical.

{List implementation-specific notes that help a developer write or review unit tests, such as
which temporary project trees to build, which dependencies to fake, or which code branches
correspond to which test scenarios. Keep this brief — the main test cases above are the primary
artifact.}
```

---

## Phase 5 — Self-Verification

Before writing the file, verify:

- [ ] Every acceptance criterion from the PRD has at least one test scenario (no ⚠️ UNCOVERED)
- [ ] Every edge case documented in TECH.md has a corresponding scenario
- [ ] Every command option and mapping setting within scope has a scenario
- [ ] Every way an external program or file operation can fail is covered by an error scenario
- [ ] Every safety rule in AGENTS.md that the source touches has a P1 File Safety scenario
- [ ] Test scenario IDs are sequential and unique (`TC-01`, `TC-02`, …)
- [ ] All language is plain English — no Go code, no testify calls, no library jargon in
  sections 1–7
- [ ] Priority P1 is used for all acceptance-criteria scenarios
- [ ] Priority P2 is used for other edge cases; P3 for nice-to-have boundary checks
- [ ] The "Technical Notes" section (section 8) is kept short and clearly separated

If any item is unchecked, resolve it before writing the file.

---

## Phase 6 — Output

1. **Write** the completed `TEST-CASES.md` to `{SOURCE_DOCUMENT_DIRECTORY}/TEST-CASES.md`.
2. **Report** to the user:
    - Full path of the written file
    - Total number of test scenarios generated
    - Count of acceptance criteria covered vs. total
    - Any AC or edge case left uncovered and why

---

## Constraints

- Do **NOT** modify `SOURCE` or any existing document under `SOURCE_DOCUMENT_DIRECTORY` other than
  `TEST-CASES.md`. If that file already exists, ask before replacing it.
- Do **NOT** write Go or testify code in sections 1–7 of the output — plain English
  only.
- Do **NOT** include real user names or project paths — use clearly fake placeholders like
  `~/projects/shop`.
- Scenario IDs must follow the pattern `TC-{two-digit sequence}` (e.g. `TC-01`, `TC-12`).
- The output file must be named exactly `TEST-CASES.md` and placed in `{SOURCE_DOCUMENT_DIRECTORY}`.
- Always read **both** `PRD.md` and `TECH.md` from the source directory — test cases derived only
  from the source code (without product context) are incomplete.
