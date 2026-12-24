# TECH, phase 4: safe deletion

- **Source:** [docs/PRD.md](../PRD.md), "Commands", "The Git check" and "Go choices"
- **Feature covered:** `sapu delete`, preview, both questions, repeated checks
- **Date extracted:** 2026-12-24
- **Summary:** build a plan from the saved scan, ask, check each folder again, then delete through `os.Root`.

Items marked **(decided here)** are not in the source PRD.

## Architecture

```
internal/cleaner/plan.go      choose folders; can't delete
internal/cleaner/recheck.go   repeat every check for one folder
internal/cleaner/delete.go    the only file that removes anything
internal/output/report.go     preview and result
cmd/delete.go, cmd/prompt.go  flags, questions, terminal check
```

`RemoveAll` may appear in one place only, `delete.go`. `--dry-run` returns before that code is reached.

## Flow

1. Load the last scan; with a path, scan it first and save the result.
2. Apply `--type`.
3. Print the list: build output, dependencies and skipped folders.
4. With `--dry-run`, check every folder again, print the result and stop.
5. Without a terminal on stdin, refuse with exit `1`.
6. Ask about build output, if there is any. Then ask about dependencies, if there are any.
7. For each chosen folder, one at a time: check again, then delete.
8. Report freed space, kept dependencies, and anything skipped or failed.
9. Remove the deleted folders from the saved scan, so that `list` stays useful **(decided here)**.

Both questions come before any deletion, as in the PRD example:

```
$ sapu delete
Delete 3 build output folders (4.9 GB)? [y/N] y
Also delete 2 dependency folders (735 MB)? You will need to download them again. [y/N] n
Freed 4.9 GB. Kept 2 dependency folders.
```

- Only `y` or `yes` continues. Upper case and surrounding spaces are accepted **(decided here)**. Anything else, an empty line or end of input means no.
- Answering no to the first question doesn't cancel the second, since R6 says it appears whenever dependencies are found **(decided here)**.
- Questions go to stderr and results to stdout.
- An interrupt stops before the next folder. A folder already being deleted may be left incomplete, and the report says so.

## Checking again

The saved scan says what to look at. It never grants permission: a user, another program or time may have changed it. Before each deletion:

1. The folder must be inside the scan's root, compared with `filepath.Rel` and `filepath.IsLocal`.
2. Every part of the path from the root to the folder must be a real folder, not a link.
3. The evidence file must still exist, and the *current* mappings must still match the folder.
4. The kind must be unchanged. A folder now classed as a dependency isn't deleted as build output.
5. The complete v2 verdict must pass again: Git, nested repository and readability.

Matching uses the same code as the scan, so the two can't drift apart. A folder that no longer exists is reported as already gone and isn't a failure.

## Deleting through `os.Root`

Tested with Go 1.27:

| Case | Result |
| --- | --- |
| Parent link pointing outside the root | Refused: "path escapes from parent" |
| The folder itself is a link | Only the link is removed |
| **Parent link pointing elsewhere inside the root** | **Followed, and the real folder is deleted** |
| Missing folder | No error |

`os.Root` alone therefore doesn't meet R12. Instead:

1. Open the scan's root with `os.OpenRoot`.
2. For each part of the path except the last: `Lstat` it, require a real folder, open it with `Root.OpenRoot`, and confirm with `os.SameFile` that the opened folder is the one examined.
3. `Lstat` the last part, require a real folder, then call `RemoveAll` with that single name.

This leaves no path for a link to redirect. A short gap remains between the Git check and the deletion, in which a new file could appear. The gap can't be closed completely; checking folders one at a time keeps it small.

## Command contract

| Command | What it does |
| --- | --- |
| `sapu delete [path]` | Deletes all build output in the last scan after confirmation, then asks about dependencies; with a path, scans it first |

| Option | Commands | Effect |
| --- | --- | --- |
| `--type maven,gradle` | all except `mappings` | Only these stacks |
| `--dry-run` | `delete` | Shows what would be deleted and changes nothing |

| Situation | Exit code |
| --- | --- |
| Everything chosen was deleted, or the user answered no | `0` |
| No saved scan, no terminal, or bad arguments | `1` |
| Any folder skipped or failed, including those already skipped by the scan | `2` |

`--dry-run` works without a terminal, because it asks nothing **(decided here)**.

## Errors

- A failure on one folder is recorded and the next one is processed.
- A partly deleted folder is reported as failed. Its size isn't added to "Freed".
- The freed size is the one measured during the second check, not the saved one.

## Libraries

`golang.org/x/term` v0.49.0, for `term.IsTerminal`. Checking the file mode instead would treat `/dev/null` as a terminal. Approved on 2026-12-24.

The terminal check is passed into the command as a function, so tests can cover both answers.

## Platform differences

- **Windows:** an open file blocks deletion, so the folder is reported as failed. Read-only files need a test there.
- **Linux and macOS:** files in use can be deleted, and a running program may then fail. The README warns about it in v6.

## Concurrency

Deletion is sequential. That keeps the second check close to each deletion and the report simple.

## Open questions

Listed in [PLAN.md](PLAN.md#open-questions).
