# TECH, phase 2: Git check, sizes and saved scan

- **Source:** [docs/PRD.md](../PRD.md), "How a scan works", "The Git check" and "Go choices"
- **Feature covered:** safety verdict, measuring, saved scan, `sapu list`
- **Date extracted:** 2026-12-24
- **Summary:** a checker decides whether each folder is eligible, a limited worker pool measures it, and the result is saved as JSON.

Items marked **(decided here)** are not in the source PRD.

## Architecture

```
internal/cleaner/    git.go (run Git), check.go (verdict)
internal/scanner/    inspect.go (size, last change, nested .git), pool.go
internal/store/      store.go
internal/output/     table.go, format.go
cmd/                 scan.go, list.go
```

`scanner` defines a small `Checker` interface where it is used; `cleaner` implements it, and `cmd` connects them. `cleaner` may import `scanner`, never the reverse.

```go
type Checker interface {
    Check(ctx context.Context, f Folder) (Verdict, error)
}
```

`Folder` gains `Size`, `LastChanged`, `Status` (`eligible` or `skipped`) and `Reason` (a code and a message).

## The verdict

Checks run in this order. The first failure decides, and any doubt means skip.

1. **Is the module in a Git project?** Look for a `.git` entry, file or folder, in the module's folder and each parent up to the filesystem root. An error other than "not found" means skip.
2. **Outside Git:** skip if the folder requires Git. Otherwise continue at step 4.
3. **Inside Git:** run, from the module's folder:

   ```
   git -c core.fsmonitor= ls-files --cached --others --exclude-standard -- <folder>
   ```

   Only a successful exit with nothing on stdout **and nothing on stderr** passes. Then `git rev-parse --show-toplevel` must name the folder found in step 1. Anything else means skip.
4. **Nested repository (P1):** skip if any entry named `.git`, file or folder and in any letter case, exists at any depth inside the matched folder. A bare repository has no `.git`, so a folder that directly holds `HEAD`, `objects/` and `refs/` counts too, including the matched folder itself.
5. **Unreadable content:** skip if any part of the folder can't be read.

### Findings from testing Git 2.39 on macOS

| Situation | Result | Consequence |
| --- | --- | --- |
| Outside any repository | Exit 128 | Can't be told apart from a broken repository by exit code, so step 1 is needed |
| Unreadable folder | **Exit 0, empty stdout**, warning on stderr | stderr must count as output |
| Ignored folder holding a repository with commits | **Exit 0, empty stdout** | P1 needs its own check |
| `GIT_DIR` set to a repository that ignores everything | **Exit 0, empty stdout** for an unignored file | Inherited variables must be removed |
| `core.worktree` set to another folder | **Exit 0, empty stdout** for an unignored file | The top folder must be confirmed. `--is-inside-work-tree` isn't enough: it says `true` when the setting names a parent |
| `core.fsmonitor` set to a program | `ls-files` runs the program | Turn it off with `-c core.fsmonitor=` |
| Broken `.git` file | Exit 128 | Skip |
| Module inside an ignored parent folder | Exit 0, empty | Passes, as the PRD's rule says |

### Running Git

- `exec.CommandContext` with separate arguments, never a shell.
- Remove inherited variables that redirect Git: everything listed by `git rev-parse --local-env-vars`, plus `GIT_CEILING_DIRECTORIES`, `GIT_DISCOVERY_ACROSS_FILESYSTEM` and the `GIT_*_PATHSPECS` settings. Keep the list as a constant.
- Set `GIT_LITERAL_PATHSPECS=1`, so special characters in a folder name are taken literally without changing the command. Set `GIT_OPTIONAL_LOCKS=0` and `LC_ALL=C`.
- 30-second limit per call **(decided here)**; reaching it means skip.
- Stop reading after the first output. An unignored `node_modules` could otherwise print a very long list.
- After a non-empty result only, a second call with `--cached` alone tells "holds tracked files" from "not ignored". It improves the message and can never turn a skip into a pass.

### Reasons

| Code | Message |
| --- | --- |
| `not-ignored` | contains files Git does not ignore; add `target/` to `.gitignore` |
| `tracked` | contains files tracked by Git |
| `git-failed` | Git check failed: first line of the error |
| `git-missing` | in a Git project, but Git is not installed |
| `requires-git` | outside Git, and `make` has no fixed output folder |
| `nested-repo` | contains another Git repository at `_deps/fmt-src` |
| `unreadable` | can't be read completely |

## Measuring

- One walk per folder collects the total size, the newest change and any nested `.git`. It stops early at a nested `.git`.
- Skipped folders aren't measured. The PRD example shows only their path and reason.
- Size is the sum of file sizes, without following links. Hard-linked files, as used by pnpm, are counted in full, so the space really freed can be lower **(decided here)**.
- Last change is the newest modification time of any entry inside, or of the folder itself when empty.
- Workers: the smaller of 8 and the CPU count **(decided here)**. Use a channel and `sync.WaitGroup`; every goroutine ends when the context is cancelled.

## Saved scan

`<os.UserCacheDir>/sapu/last-scan.json`, written to a temporary file and then renamed. Folder permission `0700`, file `0600`.

```json
{
  "version": 1,
  "scanned_at": "2026-12-24T10:00:00Z",
  "root": "/home/me/projects",
  "types": [],
  "folders": [
    {
      "path": "/home/me/projects/parser/target",
      "module": "/home/me/projects/parser",
      "types": ["rust"],
      "kind": "build",
      "requires_git": false,
      "size": 3800000000,
      "last_changed": "2026-04-20T08:00:00Z",
      "status": "eligible",
      "reason": null
    }
  ],
  "problems": [
    { "path": "/home/me/projects/locked", "message": "reading folder: permission denied" }
  ]
}
```

- Each scan replaces the previous one. `types` records the `--type` filter.
- `problems` holds the folders that couldn't be read or checked. `list` prints them as warnings on stderr, as `scan` does, whatever its `--type`.
- A cancelled scan is not saved.
- An unreadable, damaged or differently versioned file gives an error that says to run `sapu scan`.
- The file only informs. v4 never trusts it as permission to delete.
- The cache folder is passed in, so tests never touch the real one.

## Command contracts

| Command | What it does |
| --- | --- |
| `sapu scan [path]` | Searches the path (default: current folder), shows what it found, and saves the result |
| `sapu list` | Shows the last saved scan again without searching the disk |

- `list` takes `--type` and prints the scan's date and path first, and the types if that scan was limited to some.
- `scan` exits `2` if any folder was skipped or unreadable, as the PRD says (confirmed on 2026-12-24). `list` exits `0`, since it processes nothing **(decided here)**.
- If saving fails, the results are still printed, the error goes to stderr and the exit code is `1`.

## Output

```
BUILD OUTPUT
TYPE      SIZE      LAST CHANGED   PATH
rust      3.8 GB    8 months ago   ~/projects/parser/target

SKIPPED
~/projects/legacy/target   contains files Git does not ignore
```

- Largest first, then by path. Each group ends with a total.
- Decimal units (1 GB = 1,000,000,000 bytes) **(decided here)**.
- The current time is passed in, so ages can be tested.

## Platform differences

- On Windows, a running program can lock files; reading sizes usually still works.
- Permission tests don't apply on Windows or as root.

## Decisions

Listed in [PLAN.md](PLAN.md#decisions).
