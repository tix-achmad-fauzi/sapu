# Plan, phase 6: public release

Status: approved on 2026-12-25; partly built. Open: real builds of 11 samples (Tasks 2 and 3), the README's install commands (Task 4) and the release (Task 7) all need the repository on GitHub. Needs v5. Read with [PRD.md](PRD.md) and [TECH.md](TECH.md).

## Summary

Prepare `sapu` for people who have never seen it: mappings checked against real builds, a README that states the safety rules plainly, and a repeatable release. Product behaviour doesn't change, apart from `--version`.

Nothing here contradicts the source PRD. The license and the automated tests, both listed in this delivery step, were already added in v1 and v3.

## Assumptions

- `github.com/tix-achmad-fauzi/sapu` is public by the first release.
- The first release is `v0.1.0`.
- Real builds of the samples run weekly and when mappings change, not for every change.
- Making the repository public, pushing and tagging are done by you, or by me only when you ask.

## Impact analysis

**Created:** the files listed in TECH.md, plus `cmd/version.go` and `cmd/version_test.go`.

**Modified**

| File | Reason |
| --- | --- |
| `cmd/root.go`, `main.go` | `--version` |
| `internal/mapping/builtin_test.go` | README table test |
| `internal/mapping/builtin.yaml` | Only if a real build proves an entry wrong, and only after asking you |
| `AGENTS.md` | Release commands |

**Must not be touched:** `internal/cleaner/`, `internal/scanner/`, `docs/PRD.md`, `.claude/`. A bug found by a real build gets its own task.

**New modules:** none. GoReleaser, `golangci-lint` and `govulncheck` are tools, not dependencies.

**Safety rules touched**

| Rule | How it is kept |
| --- | --- |
| No network calls and no usage tracking | A test on imports; no update check |
| Deleting only in temporary folders | The samples workflow copies each sample first and only scans |

## Implementation steps

- [x] Task 1: Version information
    - What: `sapu --version`, from build flags or build information.
    - Files: `cmd/version.go`, `cmd/version_test.go`, `cmd/root.go`, `main.go`
    - Skills: `golang-cli`, `golang-spf13-cobra`
    - Verify: `go test -race ./cmd/...` passes; `go run . --version` prints a version

- [ ] Task 2: Check mappings against real builds, first half
    - What: the workflow and samples for `maven`, `gradle`, `rust`, `dotnet`, `nextjs`, `nuxt`, `vite`, `angular`, `node` and `go`.
    - Files: `.github/workflows/samples.yml`, `testdata/samples/`
    - Skills: `golang-testing`, `golang-continuous-integration`
    - Verify: the workflow passes for these 10 types

- [ ] Task 3: Check mappings against real builds, second half
    - What: samples for `laravel`, `php`, `flutter`, `python`, `zig`, `cmake`, `meson`, `make`, `vcpkg` and `odin`.
    - Files: `.github/workflows/samples.yml`, `testdata/samples/`
    - Skills: `golang-testing`, `golang-continuous-integration`
    - Verify: the workflow passes for all 20 types

- [ ] Task 4: README
    - What: the sections in TECH.md, the three warnings in PRD.md, and the test for the mapping table.
    - Files: `README.md`, `internal/mapping/builtin_test.go`
    - Skills: `golang-documentation`
    - Verify: `go test -race -run README ./internal/mapping/...` passes; every command in the README has been run as written

- [x] Task 5: Contributing guide
    - What: setup, checks, the safety rules, and a worked example of adding a mapping with its sample and test.
    - Files: `CONTRIBUTING.md`
    - Skills: `golang-documentation`
    - Verify: follow the guide in a temporary copy to add a Swift mapping; `go test ./...` passes there

- [x] Task 6: Release configuration
    - What: GoReleaser, the release workflow and the changelog.
    - Files: `.goreleaser.yaml`, `.github/workflows/release.yml`, `CHANGELOG.md`, `AGENTS.md`
    - Skills: `golang-continuous-integration`, `golang-documentation`
    - Verify: `goreleaser check` passes; `goreleaser release --snapshot --clean` creates six archives and `checksums.txt`

- [ ] Task 7: Release rehearsal and first release
    - What: time an install and first scan using only the README, then publish after your approval.
    - Files: `CHANGELOG.md`
    - Skills: `golang-continuous-integration`
    - Verify: a downloaded archive matches its checksum, and `sapu --version` prints the released version

## Edge cases and risks

| Case | Handling |
| --- | --- |
| Nested modules and repositories in samples | A `.git` folder can't be committed inside a sample; the workflow runs `git init` in the copy |
| Git missing on a user's computer | README explains that folders in Git projects are then skipped |
| A real build disproves a mapping | Stop and ask, since the PRD's table would change too |
| A tool's new version changes its output | The weekly run reports it |
| Windows paths in `expected.json` | Relative paths with `/`, converted for comparison |
| `go install` fails for the public | Usually a module path that differs from the repository; settled in v1 |
| The name is taken on Homebrew | Doesn't affect this release |

## Test plan

- [ ] AC1: **License file** in the repository from the first commit.
    - Tested in: Task 6
    - How: every archive contains `LICENSE`; GitHub shows the license
- [ ] AC2: **README** with install steps, a short demo, the safety rules and the mapping table.
    - Tested in: Task 4
    - How: `TestBuiltIn_README` for the table; a read-through against the section list
- [ ] AC3: **Contributing guide** that shows how to add a mapping, including its sample project and test.
    - Tested in: Task 5
    - How: follow it step by step in a temporary copy
- [ ] AC4: **Automated tests** on Linux, macOS and Windows for every change.
    - Tested in: Task 7
    - How: the v3 workflow passes on the commit being released
- [ ] AC5: **Releases** with version numbers, prebuilt binaries, checksums and a changelog.
    - Tested in: Tasks 6, 7
    - How: snapshot build, then inspect the published release
- [ ] AC6: **Platforms:** Linux, macOS and Windows, on both amd64 and arm64.
    - Tested in: Task 6
    - How: the v3 CI tests three systems; six archives. State clearly which pairs are built but not tested
- [ ] AC7: **Privacy:** no network calls and no usage tracking.
    - Tested in: Task 1
    - How: `TestNoNetworkImports` from v3 still passes with `--version` added
- [ ] AC8: **Accuracy:** every built-in mapping passes against a sample project that has really been built.
    - Tested in: Tasks 2, 3
    - How: `samples.yml` passes for all 20 types
- [ ] AC9: **Ease:** a new user goes from install to first scan in under 2 minutes, using only the README.
    - Tested in: Task 7
    - How: a timed run, preferably by someone who hasn't used `sapu`

## Open questions

1. **Is `v0.1.0` right for the first release?** Decided on 2026-12-25: yes. `v1.0.0` follows once people outside the project have used it.
2. **Should macOS and Windows binaries be signed?** Decided on 2026-12-25: no. Signing needs paid certificates.
3. **Is the name free on Homebrew?** Still unchecked in the source PRD. It matters only after this release.
