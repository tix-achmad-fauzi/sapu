# Contributing to sapu

The most useful contribution is a mapping for a project type that `sapu` doesn't know yet. This page
shows how to add one, with its sample project and tests.

## Setup

You need Go 1.26 or newer, Git, and [golangci-lint](https://golangci-lint.run/) 2.16 for the checks.

```bash
git clone https://github.com/tix-achmad-fauzi/sapu.git
cd sapu
go build ./...
go test ./...
```

## Checks

Run all of them before you open a pull request:

```bash
gofmt -l .                # must print nothing
go mod tidy -diff         # must print nothing
go vet ./...
golangci-lint run ./...
go build ./...
go test -race ./...
```

`./...` leaves out `testdata/`. If you change the sample runner, also run
`go test ./testdata/samples/runner`.

Put `foo_test.go` next to `foo.go`, use table-driven tests with named subtests, and test both outcomes
of every branch. Commands in `cmd/` only parse flags, call packages in `internal/` and print. Prefer the
standard library, and ask before adding a dependency. The other conventions are in
[AGENTS.md](AGENTS.md).

## Safety rules

`sapu` deletes people's files. These rules protect them, and no change may weaken one to make a test
pass or a task simpler. [README.md](README.md#safety-rules) explains them from the user's side.

- A folder matches only when its name matches a mapping and a marker file proves the project type.
- In a Git project, a folder is deleted only if Git ignores everything inside it. Anything else,
  including any error, means skip.
- Outside Git, types whose mapping requires Git are skipped.
- A folder that is or contains another Git repository is skipped.
- The mapping and Git checks run again just before each deletion.
- Deletion stays inside the scanned folder and never follows a symbolic link.
- Dependencies are deleted only with their own confirmation or `--deps`.
- Grouping by project is display only.
- No network calls and no usage tracking.

**Run `sapu delete` only against temporary folders made for that purpose**, never against your real
projects. Tests build their project trees in `t.TempDir()` and must never read or write your real
configuration or cache folder.

## Adding a mapping

This example adds Swift packages. Before you start, find out two things by running the real tool:

- **What proves the type?** A file that only this tool's projects have: `Package.swift`.
- **Which folder does a build write, and is its name fixed?** `swift build` writes `.build`.

`require_git` decides what happens outside Git. Set it to `true` when the folder's name could also hold
hand-written files, such as `bin` or `build` for a tool with no fixed output folder. `.build` belongs to
SwiftPM, so `false` is right here.

Look at what the folder holds, too. SwiftPM clones remote dependencies into `.build`, and `sapu` always
keeps a folder that holds a Git repository. So for packages with such dependencies, `.build` is listed
as skipped. That is the safety rule at work: don't work around it.

### 1. The mapping

Add the entry to the end of [internal/mapping/builtin.yaml](internal/mapping/builtin.yaml). The order
of the file is the order in which a folder's types are listed. Always state `require_git`.

```yaml
  - name: swift
    markers: ["Package.swift"]
    outputs: [".build"]
    dependencies: []
    require_git: false
```

### 2. The tests

Five tests list every built-in type, so that no mapping changes unnoticed. Add `swift` to each.

`internal/mapping/builtin_test.go`, at the end of `builtInTable`. The last value is `require_git`:

```go
entry("swift", list("Package.swift"), list(".build"), list(), false),
```

`internal/scanner/match_test.go`, at the end of the list in `builtInCases`. Add `requiresGit: true` if
`require_git` is `true`:

```go
{name: "swift", markers: []string{"Package.swift"}, outputs: []string{".build"}},
```

`internal/cleaner/check_test.go`, in the `column` map of `TestCheck_everyMappingOutsideGit`. Use
`skipped` if `require_git` is `true`:

```go
"swift": allowed,
```

`cmd/delete_safety_test.go`, at the end of the table in `safetyMappings`. Also raise the number in
`require.Len(t, names, 20)` by one. Set `gitOnly: true` if `require_git` is `true`.

```go
{name: "swift", marker: "Package.swift", folders: []string{".build"}},
```

`cmd/scan_test.go`, at the end of the `validTypes` text:

```go
"laravel, flutter, python, node, php, go, cmake, meson, make, vcpkg, odin, swift"
```

### 3. The documentation

Add a row to the table under "Mappings" in [README.md](README.md), in the same order as
`builtin.yaml`, and update the number of types at the top. `TestBuiltIn_README` fails while the table
and the file differ.

```markdown
| `swift` | `Package.swift` | `.build` | – | Allowed |
```

Also add the row to the table in [docs/PRD.md](docs/PRD.md), and a line to
[CHANGELOG.md](CHANGELOG.md).

### 4. The sample

A sample is the smallest project that the real tool can build. It proves that the folder names in the
mapping are the ones the tool writes. Create these files in `testdata/samples/swift/`.

`project/Package.swift`:

```swift
// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "Hello",
    targets: [.executableTarget(name: "Hello")]
)
```

`project/Sources/Hello/main.swift`:

```swift
print("Hello")
```

`project/.gitignore`, which must ignore every output folder:

```
/.build/
```

`build.sh`, which runs in a copy of `project/`:

```bash
#!/usr/bin/env bash
set -euo pipefail

swift build
```

`expected.json`, which lists every folder that the scan must find, no more and no fewer:

```json
{
  "folders": [
    {"path": ".build", "types": ["swift"], "kind": "build", "status": "eligible"}
  ]
}
```

With Swift installed, run the sample:

```bash
go run ./testdata/samples/runner swift    # prints "PASS swift"
```

The runner copies the project to a temporary folder, runs `git init` and `build.sh` there, and compares
`sapu scan --json` with `expected.json`. It only scans, never deletes. Use `-v` to see the build's
output, and `-offline` to keep the build tools off the network. If you can't run the tool, say so in an
`"unverified"` field of `expected.json`, with the reason.

[The samples workflow](.github/workflows/samples.yml) runs every sample weekly and when mappings or
samples change. If the tool isn't on GitHub's Ubuntu runners, add a setup step for it there.

### 5. Check everything

Run the [checks](#checks), then open a pull request. Say which version of the tool built the sample.
