# PRD: sapu, a build output cleaner

Dec 23, 2026 · @Achmad Fauzi

`sapu` is a public, open-source command-line tool written in Go. It finds the build output folders of many languages and frameworks, lists them with their sizes, and deletes them safely. The name is Indonesian for “broom” or “sweep”.

## Problem

Every build leaves generated files behind: Maven writes `target/`, Gradle writes `build/`, .NET writes `bin/` and `obj/`. Across dozens of projects these folders take up disk space long after the last build.

Cleaning them by hand is slow, because each stack has its own folder name and clean command. It is also risky: a folder called `build` can be generated output in one project and hand-written scripts in another.

### Existing tools

This is a crowded space, so the tool needs a clear reason to exist.

| Tool | What it does | Gap this product fills |
| --- | --- | --- |
| [Kondo](https://github.com/tbillington/kondo/) | Cleans 20+ project types, asks before deleting, filters by age | Its README mentions no user-defined mapping |
| [buildbroom](https://github.com/h2cone/buildbroom) | Go tool covering 17 stacks, previews by default | Its README mentions no user-defined mapping |

`sapu` differs in three ways: **a mapping file users can edit**, **a separate question before touching dependencies**, and **a Git check before every deletion**.

## Goals and scope

### Goals

- **Recover space quickly.** One command shows how much space build output uses under a folder, and a second command frees it.
- **Never delete work that Git doesn’t ignore.** In a Git project, a folder is deleted only when Git ignores everything inside it.
- **Cover new stacks without a release.** A user can add a language or framework by editing one mapping file.
- **Stay simple.** One Go binary, three core commands, no runtime to install.

### Not in version 1

- **Global caches** such as `~/.m2`, `~/.gradle` and the Go build cache. They sit outside projects and are shared between them.
- **Loose files** such as a single compiled binary in the project root. The tool deletes folders only.
- **Docker images, IDE files and logs.** Each needs its own safety rules.
- **Graphical or full-screen terminal interface.** Plain commands come first.
- **Background or scheduled cleaning.** Deletion always starts with a person or their own script.

### User stories

- As a backend developer with many Maven and Gradle projects, I want to see every output folder with its size, so that I know what is worth deleting.
- As a developer who switches between stacks, I want one command to clean all of them, so that I don’t run each tool’s own clean command.
- As a cautious user, I want to preview and confirm a deletion, so that I don’t lose anything by mistake.
- As a developer using an uncommon framework, I want to add my own mapping, so that the tool also finds its output.
- As someone writing scripts, I want JSON output and a no-prompt option, so that I can automate cleanup.

* As a web or PHP developer, I want to be asked separately about `node_modules` and `vendor`, so that I choose when to download them again.

- As a developer on a multi-module project, I want one scan from the root to find the output of every nested module, so that I don’t have to clean each one.

## Commands

| Command | What it does |
| --- | --- |
| `sapu scan [path]` | Searches the path (default: current folder), shows what it found, and saves the result |
| `sapu list` | Shows the last saved scan again without searching the disk |
| `sapu delete [path]` | Deletes all build output in the last scan after confirmation, then asks about dependencies; with a path, scans it first |
| `sapu mappings` | Shows every active mapping and whether it is built in or user-defined |

Example:

```
$ sapu scan ~/projects
BUILD OUTPUT
TYPE      SIZE      LAST CHANGED   PATH
rust      3.8 GB    8 months ago   ~/projects/parser/target
gradle    1.1 GB    12 days ago    ~/projects/gateway/build
laravel   14 MB     2 months ago   ~/projects/shop/public/build

DEPENDENCIES (kept unless you choose to delete them)
TYPE      SIZE      LAST CHANGED   PATH
          735 MB                   ~/projects/shop (2 folders)
node      640 MB    2 months ago     node_modules
php       95 MB     2 months ago     vendor

SKIPPED
~/projects/legacy/target   contains files Git does not ignore

$ sapu delete
Delete 3 build output folders (4.9 GB)? [y/N] y
Also delete 2 dependency folders (735 MB)? You will need to download them again. [y/N] n
Freed 4.9 GB. Kept 2 dependency folders.
```

| Option | Commands | Effect |
| --- | --- | --- |
| `--type maven,gradle` | all except `mappings` | Only these stacks |
| `--dry-run` | `delete` | Shows what would be deleted and changes nothing |
| `--yes` | `delete` | Skips the build output question; dependencies are kept |
| `--deps` | `delete` | Includes dependencies; with `--yes`, deletes them without asking |
| `--json` | all | Prints machine-readable output |

## Directory mapping

A folder counts as build output only when its name matches **and** a marker file proves the project type. `target/` next to a `pom.xml` is a match; `target/` on its own is ignored.

### Built-in mappings

| Type | Marker file (any of) | Build output | Dependencies | Outside Git |
| --- | --- | --- | --- | --- |
| Maven | `pom.xml` | `target` | – | Allowed |
| Gradle | `build.gradle`, `build.gradle.kts` | `build` | – | Allowed |
| Rust | `Cargo.toml` | `target` | – | Allowed |
| .NET | `*.csproj`, `*.fsproj` | `bin`, `obj` | – | Allowed |
| Zig | `build.zig` | `zig-out`, `.zig-cache`, `zig-cache` | `zig-pkg` | Allowed |
| Next.js | `next.config.*` | `.next`, `out` | – | Allowed |
| Nuxt | `nuxt.config.*` | `.nuxt`, `.output` | – | Allowed |
| Vite | `vite.config.*` | `dist` | – | Allowed |
| Angular | `angular.json` | `dist` | – | Allowed |
| Laravel | `artisan` | `public/build` | – | Allowed |
| Flutter | `pubspec.yaml` | `build` | – | Allowed |
| Python | `pyproject.toml`, `setup.py` | `build`, `dist` | `.venv`, `venv` | Allowed |
| Node.js | `package.json` | – | `node_modules` | Allowed |
| PHP | `composer.json` | – | `vendor` | Allowed |
| Go | `go.mod` | `bin`, `dist` | `vendor` | Skipped |
| C and C++ with CMake | `CMakeLists.txt` | `build`, `cmake-build-*` | – | Skipped |
| C and C++ with Meson | `meson.build` | `build`, `builddir` | – | Skipped |
| C and C++ with Make | `Makefile` | `build`, `obj` | – | Skipped |
| C and C++ with vcpkg | `vcpkg.json` | – | `vcpkg_installed` | Allowed |
| Odin | `ols.json`, `*.odin` | `build`, `bin` | – | Skipped |

**Go, C, C++ and Odin have no fixed output folder.** Their entries use common folder names, which could also hold hand-written files. These folders are deleted only in a Git project that ignores them, and skipped anywhere else.

- **Go and Odin** write a binary into the current folder by default. A binary left there is a loose file, so the tool doesn’t remove it.
- **PHP** has no build step. Laravel does, because its front-end assets are built into `public/build`.
- **Zig** 0.16 and newer download packages into `zig-pkg` inside the project ([Zig change](https://codeberg.org/ziglang/zig/issues/31121)).

One project can match several types: a Laravel project also matches PHP, Node.js and Vite. Each folder is listed and counted once.

The tool uses default folder names. If a project changes its output path in its build settings, the user adds a mapping for it.

### Multi-module projects

Finding a project never stops the search. The scan keeps going through its subfolders at any depth, so every nested module is checked, including modules of a different stack.

```
shop/                      412 MB in 4 folders
  pom.xml                  root, declares modules
  target/                  found: Maven
  order-service/
    pom.xml
    target/                found: Maven
  payment/
    pom.xml
    payment-api/
      pom.xml
      target/              found: Maven, two levels down
  web/
    vite.config.ts
    dist/                  found: Vite, different stack
```

Modules are shown under their root project with a combined size. The root is the topmost folder, within the scanned path, that declares a multi-module build, so that nested builds stay together:

| Stack | How the root is recognised | Where output is found |
| --- | --- | --- |
| Maven | `pom.xml` with `<modules>` or `<subprojects>` | `target` in the root and each module |
| Gradle | `settings.gradle` or `settings.gradle.kts` | `build` in the root and each module |
| Rust | `Cargo.toml` with `[workspace]` | One shared `target` in the root by default |
| Node.js | `package.json` with `workspaces`, or `pnpm-workspace.yaml` | Each package’s own output, such as `dist` |
| .NET | `*.sln` or `*.slnx` | `bin` and `obj` in each project |
| Go | `go.work` | `bin` and `dist` in each module |

A module from another stack joins the topmost root above it, as `web/` does here. A module with no root above it is listed as its own project.

- **Grouping is only for display.** It never decides what gets deleted; every folder passes the mapping and Git checks on its own.
- **Gradle modules without a build file** can be configured entirely from the root. Below a Gradle root, a `build` folder next to a `src` folder also counts, but only in a Git project that ignores it.
- **The search starts at the given path.** Scanning from inside one module checks that module and its subfolders, not its siblings.

### User mappings

Users add or replace entries in `mappings.yaml` in their config folder. An entry with the same name as a built-in one replaces it, and `enabled: false` turns one off.

```yaml
mappings:
  - name: odin
    markers: ["ols.json", "*.odin"]
    outputs: ["out"]
    dependencies: []
    require_git: true    # skip this type outside a Git project

  - name: python
    enabled: false
```

`require_git` defaults to `true` for user mappings, so a mistake in a new entry can’t delete files outside Git.

## Requirements

### Must have (version 1)

| ID | Requirement | Accepted when |
| --- | --- | --- |
| R1 | Scan a folder tree | Every folder matching a mapping is found at any depth, including nested modules and modules of a different stack |
| R2 | Match on marker and name | A `build/` or `target/` folder without its marker file is never listed |
| R3 | Show results | Each row has type, size, last change and path, sorted by largest first, with totals; build output and dependencies are separate groups |
| R4 | List the last scan | `list` shows the saved result and its date; with no saved scan, it says to run `scan` |
| R5 | Delete all build output | After one confirmation showing count and size, every eligible folder is deleted; only `y` or `yes` continues |
| R6 | Ask about dependencies | If any are found, a second question appears with “no” as the default; with none found, it doesn’t appear |
| R7 | Git guarantee | In a Git project, a folder is deleted only if it holds no tracked file and Git ignores everything in it |
| R8 | Explain skipped folders | Each skipped folder is shown with its reason, such as a missing `.gitignore` entry |
| R9 | Protect projects outside Git | Types marked “Skipped” outside Git are never deleted there; other types need marker, name and confirmation |
| R10 | Preview | `--dry-run` prints the same list as a real run and removes nothing |
| R11 | Check again at deletion | The mapping and Git checks run again just before each folder is deleted |
| R12 | Stay inside the scanned path | Symbolic links are never followed during scan or delete |
| R13 | Survive errors | A locked or forbidden folder is reported, and the rest still get processed |
| R14 | User mappings | A valid `mappings.yaml` entry works on the next scan; an invalid one stops with the entry named |
| R15 | Reject unsafe mappings | Folders that are empty, absolute, `.` or contain `..` are refused |
| R16 | Work in scripts | Without a terminal, `delete` refuses to run unless `--yes` is given, and keeps dependencies unless `--deps` is also given |
| R17 | Group modules by project | Modules appear under their root project with a combined size, and each folder is counted once |
| R18 | Find Gradle modules without a build file | Below a Gradle root, a build folder next to a src folder is found if Git ignores it, and skipped otherwise |

The Git guarantee applies to dependency folders too, so a `vendor/` folder committed to Git is always kept. If the Git check can’t run inside a Git project, for example because Git isn’t installed, the folder is skipped.

### Should have (version 1.1)

- `--older-than 30d` and `--min-size 100MB` filters.
- `--exclude <pattern>` to protect chosen paths.
- Picking individual folders from a numbered list before deletion.
- `--trash` to move folders to the system trash instead of deleting them.
- More mappings: Swift, sbt and Elixir.

### Later

- A full-screen interactive mode.

### Quality requirements

- **Platforms:** Linux, macOS and Windows, on both amd64 and arm64.
- **Speed:** scanning 200 projects takes under 10 seconds on a laptop SSD. This is a starting target to confirm with a benchmark.
- **Privacy:** no network calls and no usage tracking.
- **Exit codes:** `0` success, `1` failure, `2` finished but some folders were skipped or failed.

### Public release requirements

- **License file** in the repository from the first commit.
- **README** with install steps, a short demo, the safety rules and the mapping table.
- **Contributing guide** that shows how to add a mapping, including its sample project and test.
- **Automated tests** on Linux, macOS and Windows for every change.
- **Releases** with version numbers, prebuilt binaries, checksums and a changelog.

## Technical approach

One Go binary with the built-in mappings compiled in, so there is nothing else to install.

### How a scan works

1. Load the built-in mappings, then apply the user’s `mappings.yaml`.
2. Walk the folder tree, skipping `.git` and symbolic links.
3. In each folder, look for marker files and collect the matching output and dependency folders.
4. Keep searching the project’s other subfolders for nested modules, but not inside a matched folder.
5. Run the Git check, and mark folders that must be skipped.
6. Measure folder sizes in parallel with a limited number of workers.
7. Save the result as JSON for `list` and `delete`.

### The Git check

One command covers both halves of the guarantee, because it lists tracked files and any untracked files that Git doesn’t ignore:

```
git -c core.fsmonitor= ls-files --cached --others --exclude-standard -- <folder>
```

It runs from the module’s own folder, so a nested Git repository uses its own ignore rules. Empty output with a successful exit means the folder is safe to delete. Any output, or any error, means it is skipped.

Output on stderr counts as output, because Git also exits successfully, with only a warning, when it can’t read a folder.

A folder that is or contains another Git repository, bare ones included, is always skipped. Git lists nothing for an ignored folder that holds a repository, so its commits and uncommitted files would otherwise be lost.

Two more protections were added on 2026-12-24, after tests showed the need. `-c core.fsmonitor=` stops a repository’s own configuration from running a program during the check. After an empty result, `git rev-parse --show-toplevel` must name the folder that holds the project’s `.git`; otherwise the folder is skipped, because a repository whose `core.worktree` points elsewhere lists nothing here.

### Go choices

| Need | Choice |
| --- | --- |
| Commands and options | `spf13/cobra` |
| Built-in mappings | YAML file included with `embed` |
| Walking folders | Our own parallel walk for the search, because `filepath.WalkDir` lists every folder itself and visits one at a time; `filepath.WalkDir` for measuring. Neither follows symbolic links |
| Safe deletion | `os.Root` with `RemoveAll` (Go 1.25 or newer), which blocks escapes from the scanned path |
| Git check | `git ls-files` run on each matched folder |
| Config and saved scan | `os.UserConfigDir` and `os.UserCacheDir` |
| Releases | GoReleaser |

### Project layout

```
cmd/                 commands: scan, list, delete, mappings
internal/mapping/    load, validate and merge mappings
internal/scanner/    walk folders, match, measure size
internal/cleaner/    safety checks and deletion
internal/store/      save and load the last scan
internal/output/     table and JSON output
```

Tests build temporary project trees for each mapping. They must also cover:

- a tracked file inside an ignored folder
- an untracked file that Git doesn’t ignore
- a project outside Git
- a symbolic link pointing outside the path
- a missing marker file

* a module nested two or more levels below its root
* a module of a different stack inside another project
* a Gradle module without its own build file
* a module that is a separate Git repository inside the project

## Success measures

The tool sends no usage data, so these are checked by testing and by feedback.

- **Safety:** zero reports of a deleted file that Git tracked or didn’t ignore.
- **Accuracy:** every built-in mapping passes against a sample project that has really been built.
- **Ease:** a new user goes from install to first scan in under 2 minutes, using only the README.
- **Extensibility:** a user adds a new stack in under 5 minutes without changing Go code.
- **Community:** at least three mappings contributed by other people within 6 months of release. This is a starting target.

## Delivery order

1. **Read-only core:** mappings, `scan`, `list`, the Git check, table output and automated tests on all platforms. Nothing can be deleted yet, so matching can be tested on real projects safely.
2. **Safe deletion:** `delete`, preview, both confirmation questions and error handling.
3. **User mappings and scripts:** `mappings.yaml`, `mappings` command, `--json`, `--yes` and `--deps`.
4. **Public release:** license, README, contributing guide and builds for all platforms.

## Risks

| Risk | Response |
| --- | --- |
| Deleting hand-written files in a folder named `build` or `dist` | Marker file check, Git guarantee, preview and confirmation |
| Hand-made files that Git ignores, such as a local `.env` inside `build/` | Git can’t tell these apart from build output; the README warns about it, and `--trash` follows in 1.1 |
| Projects outside Git have no ignore list to check | Types without a fixed output folder are skipped there; the rest need confirmation |
| Safe folders skipped because `.gitignore` is incomplete | The skip message names the entry to add |
| Deleting output while a build or app is running | Report locked files; the README advises stopping builds first |
| Little interest because similar tools exist | Lead with editable mappings and the Git guarantee |

## Open questions

None of these block the start of development. Each has a default that applies until it is changed.

| Question | Default |
| --- | --- |
| Which open-source license? | MIT |
| Where will the repository live? This sets the Go module path. | The author’s personal GitHub account |
| How will people install it? | GitHub Releases and `go install`, with Homebrew after the first release |
| Is the name free on Homebrew? | Not checked yet; it was unused on npm, crates.io and PyPI on 23 December 2026 |
