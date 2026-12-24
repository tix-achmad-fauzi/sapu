# PRD, phase 5: user mappings and scripts

- **Source:** [docs/PRD.md](../PRD.md)
- **Feature covered:** delivery step 3, "User mappings and scripts"
- **Date extracted:** 2026-12-24
- **Summary:** users add stacks in `mappings.yaml`, and scripts use `--json`, `--yes` and `--deps`.

## Overview and goals

- **Cover new stacks without a release.** A user can add a language or framework by editing one mapping file.
- Editable mappings are one of the three ways `sapu` differs from similar tools.

## User stories

- As a developer using an uncommon framework, I want to add my own mapping, so that the tool also finds its output.
- As someone writing scripts, I want JSON output and a no-prompt option, so that I can automate cleanup.

## Requirements and acceptance criteria

| ID | Requirement | Accepted when | Covered here |
| --- | --- | --- | --- |
| R14 | User mappings | A valid `mappings.yaml` entry works on the next scan; an invalid one stops with the entry named | Fully |
| R15 | Reject unsafe mappings | Folders that are empty, absolute, `.` or contain `..` are refused | Fully. The check itself exists since v1 |
| R16 | Work in scripts | Without a terminal, `delete` refuses to run unless `--yes` is given, and keeps dependencies unless `--deps` is also given | Completes v4 |

Behaviour copied from the source:

- An entry with the same name as a built-in one replaces it, and `enabled: false` turns one off.
- `require_git` defaults to `true` for user mappings, so a mistake in a new entry can’t delete files outside Git.
- `sapu mappings` shows every active mapping and whether it is built in or user-defined.
- `--json` works with all commands and prints machine-readable output.

## Non-functional requirements

- **Extensibility:** a user adds a new stack in under 5 minutes without changing Go code.
- **Exit codes:** `0` success, `1` failure, `2` finished but some folders were skipped or failed.
- **Privacy:** no network calls and no usage tracking.

## Out of scope

- A command that edits `mappings.yaml`
- Mapping files stored inside projects
- More built-in mappings: Swift, sbt and Elixir (product version 1.1)
