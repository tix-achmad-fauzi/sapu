# Vibe Coding: 1. Fetch Context

## Usage

```
/vibe-fetch-context {SPEC_DIRECTORY} {PRD_FILE} {FEATURE}
```

Example:

```
/vibe-fetch-context docs/specs/read-only-core docs/PRD.md "Read-only core"
```

## Arguments

$ARGUMENTS contains:

- 0 → {SPEC_DIRECTORY} — where the feature's `PRD.md` and `TECH.md` are written
- 1 → {PRD_FILE} (optional, default: `docs/PRD.md`) — the source product requirements
- 2 → {FEATURE} (optional) — the part of the PRD to cover, such as a step from "Delivery order" or a
  list of requirement IDs

---

## Before reading

- If {SPEC_DIRECTORY} is missing, stop and ask for it.
- If {SPEC_DIRECTORY} is the folder that holds {PRD_FILE}, stop and ask for another one. Writing there
  would overwrite the source PRD.
- If {SPEC_DIRECTORY} already holds a `PRD.md` or `TECH.md`, show what would change and ask before
  overwriting.
- If {FEATURE} is not given, list the steps in the PRD's "Delivery order" section and ask which one to
  cover.

Read {PRD_FILE} completely, along with any local files it links to that matter for the feature. Never
modify it.

## Extract the product requirements

Keep only what applies to {FEATURE}, and structure it as:

- Feature overview and goals
- User stories or use cases
- Functional requirements, keeping their original IDs (such as R7)
- Non-functional requirements (platforms, speed, privacy, exit codes)
- Acceptance criteria (copy these exactly as written, do not paraphrase)
- Technical constraints or dependencies
- Out of scope items, including requirements left for a later delivery step

## Extract the technical knowledge

Take this from the PRD's technical sections, such as "Technical approach", "Directory mapping" and
"Commands", and structure it as:

- Architecture overview and the packages involved
- Data formats (mapping YAML, saved scan, JSON output)
- Command contracts: arguments, flags, output and exit codes (copy these exactly as written)
- External programs and libraries, such as `git` and Cobra
- Safety and security considerations
- Error handling and edge cases
- Performance and concurrency considerations
- Platform differences between Linux, macOS and Windows

Do not invent technical decisions. If a section is missing from the source, note it as "Not specified".
If the feature needs a decision the PRD doesn't make, list it under "Open questions" in TECH.md.

## Output

Save two separate files in {SPEC_DIRECTORY}, creating the directory if needed:

- PRD.md for the product requirements
- TECH.md for the technical knowledge

Both files should use clear Markdown headings for each section, and include
at the top:

- Source file path
- Feature covered
- Date extracted
- One-line summary of the document

Once both files are saved, read AGENTS.md to understand the existing codebase
conventions, architecture, and constraints. Report any conflict between it and the two files, and
confirm your understanding before we proceed to `/vibe-plan`.
