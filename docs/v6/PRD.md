# PRD, phase 6: public release

- **Source:** [docs/PRD.md](../PRD.md)
- **Feature covered:** delivery step 4, "Public release", except the automated tests added in v3
- **Date extracted:** 2026-12-24
- **Summary:** documentation, checked mappings and a first published version.

## Overview and goals

Make `sapu` something a stranger can install, trust and contribute to.

- **Stay simple.** One Go binary, three core commands, no runtime to install.

## Requirements and acceptance criteria

The source gives these no IDs, so they are numbered here. The text is copied exactly.

| ID | Accepted when |
| --- | --- |
| AC1 | **License file** in the repository from the first commit. *(Done in v1; checked again here.)* |
| AC2 | **README** with install steps, a short demo, the safety rules and the mapping table. |
| AC3 | **Contributing guide** that shows how to add a mapping, including its sample project and test. |
| AC4 | **Automated tests** on Linux, macOS and Windows for every change. *(Done in v3; checked again here.)* |
| AC5 | **Releases** with version numbers, prebuilt binaries, checksums and a changelog. |
| AC6 | **Platforms:** Linux, macOS and Windows, on both amd64 and arm64. |
| AC7 | **Privacy:** no network calls and no usage tracking. *(Done in v3; checked again here.)* |
| AC8 | **Accuracy:** every built-in mapping passes against a sample project that has really been built. |
| AC9 | **Ease:** a new user goes from install to first scan in under 2 minutes, using only the README. |

The README must also cover these points from the source's risk table:

- Hand-made files that Git ignores, such as a local `.env` inside `build/`, can't be told apart from build output.
- Stop running builds and apps before deleting their output.
- Projects outside Git have no ignore list to check.

## Out of scope

- Homebrew. The source plans it "after the first release"
- Everything under "Should have (version 1.1)" and "Later"
- The safety and community measures, which can only be judged after release
