# PRD, phase 3: multi-module projects

- **Source:** [docs/PRD.md](../PRD.md)
- **Feature covered:** last part of delivery step 1, "Multi-module projects", plus automated tests from step 4
- **Date extracted:** 2026-12-24
- **Summary:** modules appear under their root project with a combined size, Gradle modules without a build file are found, and every change is tested on three platforms.

## Overview and goals

A project with many modules should read as one project, not as a dozen unrelated rows. Grouping changes only the display.

## User stories

- As a developer on a multi-module project, I want one scan from the root to find the output of every nested module, so that I don’t have to clean each one.

## Requirements and acceptance criteria

| ID | Requirement | Accepted when |
| --- | --- | --- |
| R17 | Group modules by project | Modules appear under their root project with a combined size, and each folder is counted once |
| R18 | Find Gradle modules without a build file | Below a Gradle root, a build folder next to a src folder is found if Git ignores it, and skipped otherwise |

R18 also completes R1, which v1 covered for every other case.

Moved here from the last delivery step on 2026-12-24, so that tests run on all platforms before v4 can delete anything:

| ID | Accepted when |
| --- | --- |
| AC2 | **Automated tests** on Linux, macOS and Windows for every change. |
| AC3 | **Privacy:** no network calls and no usage tracking. |

**Changed from the source:** the root is the *topmost* folder in the scanned path that declares a multi-module build. The source says *nearest*. Decided on 2026-12-24, to keep nested builds together as in the source's `shop/` example.

Rules from the source, with that change applied:

- A module from another stack joins the topmost root above it. A module with no root above it is listed as its own project.
- **Grouping is only for display.** It never decides what gets deleted; every folder passes the mapping and Git checks on its own.
- **Gradle modules without a build file** can be configured entirely from the root. Below a Gradle root, a `build` folder next to a `src` folder also counts, but only in a Git project that ignores it.
- **The search starts at the given path.** Scanning from inside one module checks that module and its subfolders, not its siblings.

## Non-functional requirements

Platforms, privacy and exit codes are unchanged. The v2 speed target still applies.

## Out of scope

- Deleting one project or module at a time. `delete` works on the whole scan (v4).
- Reading custom output paths from build files. Users add a mapping instead (v5).
- Checking that a module is really listed in its root's build file.
