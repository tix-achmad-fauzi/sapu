# sapu

`sapu` finds the build output and dependency folders of your projects, shows how much space they
take, and deletes them safely. It knows 20 project types and you can add your own. The name is
Indonesian for "broom".

A folder is only a candidate when its name matches **and** a marker file proves the project type. In a
Git project, `sapu` deletes a folder only when Git ignores everything inside it. Dependencies, such as
`node_modules`, are asked about separately. Deleting is permanent: there is no trash.

## Install

### Prebuilt binary, Linux and macOS

Each [release](https://github.com/tix-achmad-fauzi/sapu/releases) has an archive for Linux, macOS and
Windows on amd64 and arm64, and a `checksums.txt`.

```bash
version=0.1.0
os=$(uname -s | tr '[:upper:]' '[:lower:]')                   # linux or darwin
arch=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')    # amd64 or arm64
archive="sapu_${version}_${os}_${arch}.tar.gz"
url="https://github.com/tix-achmad-fauzi/sapu/releases/download/v${version}"

curl -fsSLO "$url/$archive"
curl -fsSLO "$url/checksums.txt"
shasum -a 256 -c --ignore-missing checksums.txt    # or: sha256sum -c --ignore-missing checksums.txt
```

The check prints the archive's name followed by `OK`. Don't go on if it doesn't. Then unpack it and
put `sapu` in a folder on your `PATH`:

```bash
tar -xzf "$archive" sapu
sudo mkdir -p /usr/local/bin
sudo mv sapu /usr/local/bin/
sapu --version
```

### Prebuilt binary, Windows

Download `sapu_0.1.0_windows_amd64.zip` (or `_arm64.zip`) and `checksums.txt` from the release. In
PowerShell, compare the hash with the archive's line in `checksums.txt`, then unpack:

```powershell
Get-FileHash sapu_0.1.0_windows_amd64.zip -Algorithm SHA256
Select-String windows_amd64 checksums.txt
Expand-Archive sapu_0.1.0_windows_amd64.zip -DestinationPath sapu
```

Then add the folder that holds `sapu.exe` to your `PATH`.

### With Go

With Go 1.26 or newer:

```bash
go install github.com/tix-achmad-fauzi/sapu@latest
```

The binary lands in `$(go env GOPATH)/bin`. `sapu --version` then shows the version, with `unknown`
for the commit and date.

### Unsigned binaries

The macOS and Windows binaries are not signed, so your system may warn about them or block them. If it
does, install with `go install`, which builds `sapu` on your computer.

### Git

`sapu` runs the `git` on your `PATH` to check folders in Git projects. Without Git it still scans, but
it skips every folder that is in a Git project.

### Tested platforms

The CI workflow, [ci.yml](.github/workflows/ci.yml), is set up to run the tests on Linux (amd64 and
arm64), macOS (arm64) and Windows (amd64). **macOS on amd64 and Windows on arm64 are built but not
tested.**

## Demo

From a temporary folder of sample projects. The exit code of this scan is 2, because one folder is
skipped.

```console
$ sapu scan ~/projects
BUILD OUTPUT
TYPE      SIZE      LAST CHANGED   PATH
rust      380 MB    8 months ago   ~/projects/parser/target
gradle    110 MB    12 days ago    ~/projects/gateway/build
laravel   14 MB     2 months ago   ~/projects/shop/public/build
TOTAL     504 MB

DEPENDENCIES (kept unless you choose to delete them)
TYPE      SIZE      LAST CHANGED   PATH
          74 MB                    ~/projects/shop (2 folders)
node      64 MB     2 months ago     node_modules
php       9.5 MB    2 months ago     vendor
TOTAL     74 MB

SKIPPED
~/projects/legacy/target   contains files Git does not ignore; add `target/` to `.gitignore`
```

`sapu delete` shows the saved list again, then asks:

```console
$ sapu delete
...the list above...
Delete 3 build output folders (504 MB)? [y/N] y
Also delete 2 dependency folders (74 MB)? You will need to download them again. [y/N] n
Freed 504 MB. Kept 2 dependency folders.
```

## Safety rules

Read these before the first deletion.

> [!WARNING]
>
> - **Hand-made files that Git ignores can't be told apart from build output.** A local `.env` inside
>   `build/` is deleted with the folder.
> - **Stop running builds and apps before you delete their output.**
> - **Projects outside Git have no ignore list to check.** There, only the folder's name and the marker
>   file speak for it, so read the list before you answer `y`.

- **Name and marker.** A folder matches only when its name matches a mapping and a marker file in its
  module folder proves the type: `target` beside `pom.xml` counts, `target` alone doesn't. Names are
  case-sensitive. One exception: below a folder with `settings.gradle` or `settings.gradle.kts`, a
  `build` folder next to a `src` folder also counts without a build file, but only in a Git project
  that ignores it.
- **Git guarantee.** A folder is in a Git project when its module folder, or a folder above it, holds
  `.git`. It is then deleted only if this command, run in the module folder, succeeds and prints
  nothing, not even a warning:

  ```
  git -c core.fsmonitor= ls-files --cached --others --exclude-standard -- <folder>
  ```

  In short, the folder holds no tracked file and no file that Git doesn't ignore. `git rev-parse
  --show-toplevel` must also name the folder that holds `.git`. Anything else, including any error,
  means the folder is skipped. "Ignored" includes your global ignore file and `.git/info/exclude`.
- **Outside Git.** Types without a fixed output folder (`go`, `cmake`, `meson`, `make`, `odin`) are
  skipped, and so are your own mappings unless they set `require_git: false`. A folder that matches
  several types is skipped if any of them requires Git.
- **Nested repositories.** A folder that is, or contains, another Git repository is always skipped,
  bare repositories included.
- **In doubt, keep.** A folder that can't be read completely is skipped.
- **Links.** Below the folder you scan, `sapu` never follows a symbolic link, and it never searches
  inside `.git`. A link inside a deleted folder is removed; what it points to stays.
- **Checked again.** Just before each deletion, the marker and Git checks run again. The saved scan is
  never permission to delete.
- **Held folders.** A folder that contains another matched folder is kept unless that one is deleted
  too.
- **Dependencies are separate.** They are deleted only when you say yes to their own question, or pass
  `--deps`. With `--deps`, one question covers them and the build output; with `--yes` too, nothing is
  asked. Only `y` or `yes` counts; Enter means no.
- **Grouping is display only.** Listing modules under their root project never changes what gets
  deleted.
- **No network calls and no usage tracking.**

## Mappings

| Type | Marker files (any of) | Build output | Dependencies | Outside Git |
| --- | --- | --- | --- | --- |
| `maven` | `pom.xml` | `target` | – | Allowed |
| `gradle` | `build.gradle`, `build.gradle.kts` | `build` | – | Allowed |
| `rust` | `Cargo.toml` | `target` | – | Allowed |
| `dotnet` | `*.csproj`, `*.fsproj` | `bin`, `obj` | – | Allowed |
| `zig` | `build.zig` | `zig-out`, `.zig-cache`, `zig-cache` | `zig-pkg` | Allowed |
| `nextjs` | `next.config.*` | `.next`, `out` | – | Allowed |
| `nuxt` | `nuxt.config.*` | `.nuxt`, `.output` | – | Allowed |
| `vite` | `vite.config.*` | `dist` | – | Allowed |
| `angular` | `angular.json` | `dist` | – | Allowed |
| `laravel` | `artisan` | `public/build` | – | Allowed |
| `flutter` | `pubspec.yaml` | `build` | – | Allowed |
| `python` | `pyproject.toml`, `setup.py` | `build`, `dist` | `.venv`, `venv` | Allowed |
| `node` | `package.json` | – | `node_modules` | Allowed |
| `php` | `composer.json` | – | `vendor` | Allowed |
| `go` | `go.mod` | `bin`, `dist` | `vendor` | Skipped |
| `cmake` | `CMakeLists.txt` | `build`, `cmake-build-*` | – | Skipped |
| `meson` | `meson.build` | `build`, `builddir` | – | Skipped |
| `make` | `Makefile` | `build`, `obj` | – | Skipped |
| `vcpkg` | `vcpkg.json` | – | `vcpkg_installed` | Allowed |
| `odin` | `ols.json`, `*.odin` | `build`, `bin` | – | Skipped |

`sapu` uses these default folder names. If a project writes its output somewhere else, add a mapping.
One project can match several types; each folder is listed and counted once.

## Your own mappings

Put a `mappings.yaml` in your configuration folder to add types, replace built-in ones or turn them
off. `sapu mappings` shows the active mappings and the path of this file:

| System | Path |
| --- | --- |
| Linux | `$XDG_CONFIG_HOME/sapu/mappings.yaml`, or `~/.config/sapu/mappings.yaml` |
| macOS | `~/Library/Application Support/sapu/mappings.yaml` |
| Windows | `%AppData%\sapu\mappings.yaml` |

```yaml
mappings:
  # A new type.
  - name: elixir
    markers: ["mix.exs"]
    outputs: ["_build"]
    dependencies: ["deps"]
    require_git: true

  # The same name as a built-in mapping replaces all of it.
  - name: python
    markers: ["pyproject.toml"]
    outputs: ["dist"]

  # Turns a built-in type off.
  - name: flutter
    enabled: false
```

- `name` may use `a-z`, `0-9`, `-` and `_`. It is what `--type` takes.
- `markers` are file names or patterns, such as `*.csproj`, not paths, and not only wildcards.
- `outputs` and `dependencies` are folders relative to the marker's folder, written with `/`. They
  can't be absolute, contain `..` or `:`, match `.git`, or have a part made only of wildcards. A
  mapping needs at least one of them.
- `require_git` defaults to `true`, so a mistake in a new entry can't delete files outside Git.
- A replaced `gradle` mapping loses the rule for modules without a build file.

A file with a mistake, such as an unknown field, stops `scan`, `list`, `delete` and `mappings` with an
error that names the entry. `sapu` never falls back to the built-in mappings, which could delete what your file keeps.

## Commands and options

| Command | What it does |
| --- | --- |
| `sapu scan [path]` | Searches the path (default: the current folder), shows what it found and saves the result |
| `sapu list` | Shows the last scan again without searching the disk |
| `sapu delete [path]` | Asks, then deletes folders of the last scan; with a path, scans it first |
| `sapu mappings` | Shows the active mappings and whether each is built in or yours |
| `sapu completion <shell>` | Prints a completion script for bash, zsh, fish or PowerShell |

| Option | Commands | Effect |
| --- | --- | --- |
| `--type maven,gradle` | `scan`, `list`, `delete` | Only these types |
| `--json` | `scan`, `list`, `delete`, `mappings` | Prints machine-readable output |
| `--dry-run` | `delete` | Shows what would be deleted and changes nothing; wins over `--yes` |
| `--yes` | `delete` | Deletes build output without asking; keeps dependencies |
| `--deps` | `delete` | Includes dependencies in one question; with `--yes`, deletes them without asking |
| `--version`, `-v` | `sapu` | Prints the version, commit and date |
| `--help`, `-h` | all | Shows help |

`delete` needs a terminal to ask in. Without one, use `--yes` or `--dry-run`. The last scan is kept in
your cache folder.

## JSON and exit codes

With `--json`, stdout holds one JSON document, or nothing after a fatal error. Warnings and questions
go to stderr. Every document has `schema_version`, now `1`; later versions only add fields, or raise
it.

`scan` and `list` print:

| Field | Meaning |
| --- | --- |
| `root`, `scanned_at` | The scanned folder, and the time in UTC (RFC 3339) |
| `folders[]` | `path`, `project`, `types`, `kind` (`build` or `dependency`), `size_bytes`, `last_changed` (or `null`), `status` (`eligible` or `skipped`), `reason` (or `null`) |
| `totals` | `build_bytes` and `dependency_bytes` of the eligible folders |
| `problems[]` | `path` and `message` of each folder that couldn't be read or checked |

`delete` prints the same fields, plus `freed_bytes` and `dry_run`. There, a folder's `status` is
`deleted`, `would-delete` (dry run), `skipped`, `gone`, `failed`, `not-reached` (interrupted) or
`kept` (not chosen).

`mappings` prints `user_file` and `mappings[]`, each with `name`, `source` (`built-in` or `user`),
`markers`, `outputs`, `dependencies` and `require_git`.

| Exit code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Failure, such as an unknown option, an unreadable path, a bad `mappings.yaml` or an interrupt |
| `2` | Finished, but some folders were skipped or failed |

`list` exits with `0` even when the saved scan has skipped folders. Saying no to every question is a
success too.

```bash
# The paths that a deletion would remove.
sapu delete ~/projects --dry-run --json | jq -r '.folders[] | select(.status == "would-delete") | .path'
```

## Similar tools

[Kondo](https://github.com/tbillington/kondo/) cleans 20+ project types, asks before deleting and
filters by age. [buildbroom](https://github.com/h2cone/buildbroom) covers 17 stacks and previews by
default. `sapu` differs in three ways: a mapping file you can edit, a separate question before
dependencies, and a Git check before every deletion. As of December 2026, neither README mentions
user-defined mappings.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Changes are listed in [CHANGELOG.md](CHANGELOG.md).

## License

[MIT](LICENSE)
