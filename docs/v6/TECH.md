# TECH, phase 6: public release

- **Source:** [docs/PRD.md](../PRD.md), "Public release requirements", "Success measures" and "Go choices"
- **Feature covered:** mapping checks, documentation, releases
- **Date extracted:** 2026-12-24
- **Summary:** GitHub Actions really builds the sample projects, and GoReleaser publishes tagged versions.

Items marked **(decided here)** are not in the source PRD.

## Files

```
.github/workflows/samples.yml    really builds the sample projects
.github/workflows/release.yml    runs GoReleaser for a version tag
.goreleaser.yaml
testdata/samples/<type>/         smallest buildable project per type
README.md, CONTRIBUTING.md, CHANGELOG.md
```

## Version information

`sapu --version` prints the version, commit and date. GoReleaser sets them with `-ldflags`. For `go install`, they come from `debug.ReadBuildInfo`. No update check is made, since that would be a network call.

## CI for every change

Added in [v3](../v3/TECH.md#ci-for-every-change), together with the privacy test. This phase doesn't change it. The README must say which platform pairs are built but not tested.

## Checking the mappings

AC8 needs projects that have *really been built*, which differs from the unit tests that only create folders.

- Each sample is the smallest project that its own tool can build.
- `samples.yml` copies each sample to a temporary folder, runs the real build, runs `sapu scan --json`, and compares the result with the sample's `expected.json`.
- It runs weekly, on request, and when mappings or samples change. It isn't part of every change, because it downloads 20 toolchains and their packages **(decided here)**.
- Types without a fixed output folder (`go`, `cmake`, `meson`, `make`, `odin`) use the folder names in the mapping and an ignoring `.gitignore`.
- Zig needs 0.16 or newer to check `zig-pkg`.
- Network use happens in the build tools, never in `sapu`.

## README

Sections: what it does, install, demo, safety rules, mapping table, user mappings, options, JSON and exit codes, similar tools.

A test compares the README's mapping table with `builtin.yaml`, so they can't drift apart.

## Releases

- Semantic versions, starting at `v0.1.0` **(decided here)**. `v1.0.0` follows once people outside the project have used it.
- Pushing a `v*` tag runs the tests, then GoReleaser.
- Six archives (`.tar.gz`, and `.zip` for Windows), `checksums.txt`, and notes from the changelog.
- Build with `CGO_ENABLED=0` and `-trimpath`.
- Unsigned macOS and Windows binaries may trigger a security warning. The README offers `go install` as the alternative.

## Open questions

Listed in [PLAN.md](PLAN.md#open-questions).
