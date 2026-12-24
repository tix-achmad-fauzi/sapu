# TECH, phase 3: multi-module projects

- **Source:** [docs/PRD.md](../PRD.md), "Multi-module projects" and "Public release requirements"
- **Feature covered:** root detection, grouped output, Gradle modules without a build file, CI
- **Date extracted:** 2026-12-24
- **Summary:** one new file finds project roots for display; a separate matching rule finds the extra Gradle folders; GitHub Actions tests every change.

Items marked **(decided here)** are not in the source PRD.

## Architecture

```
internal/scanner/project.go   which folders are multi-module roots (display only)
internal/scanner/gradle.go    Gradle modules without a build file (matching)
internal/output/table.go      grouped rows
.github/workflows/ci.yml      tests for every change
```

The two scanner features stay in separate files because they carry different risk. `project.go` affects only display. `gradle.go` adds folders that v4 can delete.

`Folder` gains:

- `Project`: absolute path of the root project, for display. `cleaner` must never read it.
- `Evidence`: absolute path of the file that proved the type. It is normally the marker; for R18 it is the Gradle settings file in a parent folder. v4 checks it again before deleting.

The saved scan stores both, so its version becomes `2`. A version 1 file asks the user to scan again.

## Finding the root

| Stack | How the root is recognised | How it is detected here |
| --- | --- | --- |
| Maven | `pom.xml` with `<modules>` or `<subprojects>` | `encoding/xml`: either element under `<project>` or inside a profile |
| Gradle | `settings.gradle` or `settings.gradle.kts` | File exists |
| Rust | `Cargo.toml` with `[workspace]` | A line whose table header is `[workspace]` or starts with `[workspace.` |
| Node.js | `package.json` with `workspaces`, or `pnpm-workspace.yaml` | `encoding/json` key present, or file exists |
| .NET | `*.sln` or `*.slnx` | File exists |
| Go | `go.work` | File exists |

- Rust uses a line check because the standard library has no TOML parser. A wrong answer changes only the grouping, so a new dependency isn't justified **(decided here)**.
- Read at most 4 MiB of a file **(decided here)**. A file that is larger or can't be parsed counts as "not a root" and doesn't fail the scan.
- The root is the topmost folder, from the scanned path down to the module itself, that declares a multi-module build. Folders above the scanned path aren't examined.
- Example: if `shop/pom.xml` and `shop/payment/pom.xml` both declare modules, everything is shown under `shop/`.
- Consequence: an unrelated project stored inside a multi-module project is shown as part of it. Only the display is affected.
- With no root, the project is the module itself.
- Decide while walking, when each folder's entries are already known, and keep the answers in a map.

## Gradle modules without a build file (R18)

A `build` folder matches as `gradle` when all of these hold:

1. A folder above it, within the scanned path, has `settings.gradle` or `settings.gradle.kts`.
2. Its parent folder also has a real `src` folder.
3. Its parent has no Gradle build file, otherwise the normal rule already applies.

The folder always gets `RequiresGit`, even though the `gradle` mapping doesn't need it. The v2 verdict then does the rest: outside Git or not ignored means skipped, with a reason.

The settings file takes the marker's place, so the safety rule "marker and name" still holds. The rule is active only while the built-in `gradle` mapping is. If a user replaces or disables that mapping in v5, it is off **(decided here)**.

## Output

Projects are sorted by combined size within each group. Totals count each folder once.

```
BUILD OUTPUT
TYPE      SIZE      LAST CHANGED   PATH
          412 MB                   ~/projects/shop (4 folders)
maven     210 MB    3 days ago       target
maven     120 MB    3 days ago       order-service/target
maven     60 MB     3 days ago       payment/payment-api/target
vite      22 MB     5 days ago       web/dist
rust      96 MB     8 months ago   ~/projects/parser/target
```

- A project with two or more folders in a group gets a project line, even when they all belong to one module. The PRD's example was changed to match.
- A project with one folder stays on one line, as in the PRD's scan example. The PRD doesn't show a grouped table, so this layout is **decided here**.
- Build output and dependencies remain separate groups, so a project can appear in both. Each has its own combined size.
- Skipped folders keep their full path, because the reason matters more than the grouping.

## CI for every change

GitHub Actions is **decided here**, because the repository is on GitHub.

| Job | Runs on | Commands |
| --- | --- | --- |
| Test | Linux, macOS and Windows | `go build ./...`, `go test -race ./...` |
| Checks | Linux | `gofmt -l .`, `go mod tidy -diff`, `go vet ./...`, `golangci-lint run ./...`, `govulncheck ./...` |
| Cross-build | Linux | `go build ./...` for all six platform and processor pairs |

- Test with the oldest supported Go version (`go 1.26.0` in `go.mod`) and the newest.
- `gofmt -l` succeeds even when it finds files, so the job must fail on any output.
- Workflows get read-only permissions, and actions are pinned to a commit.
- Tests on arm64 use a runner where available. Otherwise arm64 is built but not tested.
- Link and permission tests may be skipped only when the system refuses the setup. CI must show that they ran.

### Checking privacy

A test lists the direct imports of `sapu`'s own packages and fails on `net` or any package below it. It must not check indirect imports: `pflag`, used by Cobra, imports `net` to parse IP address options, without making connections.

## Performance

Only files that can declare a root are read, once each. Run the v2 benchmark again.

## Decisions

Listed in [PLAN.md](PLAN.md#decisions).
