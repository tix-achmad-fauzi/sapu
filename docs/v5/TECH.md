# TECH, phase 5: user mappings and scripts

- **Source:** [docs/PRD.md](../PRD.md), "User mappings" and "Commands"
- **Feature covered:** `mappings.yaml`, `sapu mappings`, `--json`, `--yes`, `--deps`
- **Date extracted:** 2026-12-24
- **Summary:** a strict loader merges user entries over the built-in ones, and one JSON format covers every command.

Items marked **(decided here)** are not in the source PRD.

## Architecture

```
internal/mapping/user.go    read and check mappings.yaml
internal/mapping/merge.go   combine with the built-in mappings
internal/output/json.go     JSON for every command
cmd/mappings.go             sapu mappings
```

## User mappings

The file is `<os.UserConfigDir>/sapu/mappings.yaml`:

| Platform | Folder |
| --- | --- |
| Linux | `$XDG_CONFIG_HOME/sapu` or `~/.config/sapu` |
| macOS | `~/Library/Application Support/sapu` |
| Windows | `%AppData%\sapu` |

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

### Loading

- No file, or an empty file, means built-in mappings only.
- Decode strictly: an unknown field such as `require_gti` is an error, because a silent default could hide a mistake.
- `require_git` and `enabled` are read as pointers, so "not given" differs from `false`. Both default to `true`.
- Any error stops the command with exit `1` before anything is scanned or deleted. It names the file, the entry and, when known, the line.

### Merging

- A same-name entry replaces the whole built-in entry in its position. Fields aren't combined, so `require_git` becomes `true` unless stated.
- New entries go after the built-in ones, in file order.
- `enabled: false` needs only a name. An unknown name is an error, since a typo would leave a type active **(decided here)**.
- The same name twice in the file is an error **(decided here)**.
- Replacing or disabling `gradle` also turns off the rule for Gradle modules without a build file (v3).

### Checks

| Refused | Source |
| --- | --- |
| Folder that is empty, absolute, `.` or contains `..` | R15 |
| Folder that is `.git`, or has it as a segment | Decided here |
| Folder or marker made only of wildcards, such as `*` | Decided here; it would match everything and defeat "marker and name" |
| Folder with `\` or `:` | Decided here; Windows would read them as paths |
| Marker with a path separator, or an invalid pattern | Decided here |
| Name outside `a-z`, `0-9`, `-` and `_` | Decided here; names are used in `--type` |
| Enabled entry without markers or without any folder | Decided here |

Use `filepath.IsLocal` in addition to explicit checks, so that every platform refuses the same entries.

## Command contracts

| Command | What it does |
| --- | --- |
| `sapu mappings` | Shows every active mapping and whether it is built in or user-defined |

| Option | Commands | Effect |
| --- | --- | --- |
| `--yes` | `delete` | Skips the build output question; dependencies are kept |
| `--deps` | `delete` | Includes dependencies; with `--yes`, deletes them without asking |
| `--json` | all | Prints machine-readable output |

`sapu mappings` also prints the path of the user file, so people know where to create it **(decided here)**.

### Questions by option

| Options | Terminal | Build output | Dependencies |
| --- | --- | --- | --- |
| none | yes | asks | asks separately |
| none | no | refuses, exit `1` | refuses |
| `--yes` | either | deletes | keeps, doesn't ask |
| `--deps` | yes | asks one question naming both counts and sizes | included in that question |
| `--deps` | no | refuses, exit `1` | refuses |
| `--yes --deps` | either | deletes | deletes |

The PRD doesn't describe `--deps` without `--yes` in detail; one combined question is **decided here**. `--yes` never skips a safety check.

`--dry-run` wins over `--yes`. Alone or with `--deps` it previews both kinds; `--yes --dry-run` without `--deps` shows dependencies as kept, as that command would leave them.

## JSON output

Separate types in `internal/output`, so the saved-scan format can change without breaking scripts. `schema_version` starts at `1`. Sizes are bytes, times are RFC 3339 in UTC, and paths are absolute.

`scan` and `list`:

```json
{
  "schema_version": 1,
  "root": "/home/me/projects",
  "scanned_at": "2026-12-24T10:00:00Z",
  "folders": [
    {
      "path": "/home/me/projects/shop/web/dist",
      "project": "/home/me/projects/shop",
      "types": ["vite"],
      "kind": "build",
      "size_bytes": 22000000,
      "last_changed": "2026-12-19T09:00:00Z",
      "status": "eligible",
      "reason": null
    }
  ],
  "totals": { "build_bytes": 22000000, "dependency_bytes": 0 },
  "problems": []
}
```

- `delete` uses the same folder objects with `status` set to `deleted`, `would-delete`, `kept`, `skipped`, `failed`, `gone` (it no longer existed) or `not-reached` (an interrupt came first), and adds `freed_bytes` and `dry_run`. With `--dry-run`, `freed_bytes` is `0`.
- `last_changed` is `null` when the scan could not find it out.
- `mappings` prints `schema_version`, `user_file` and `mappings`, each with `source` set to `built-in` or `user`.
- `totals` adds up the folders that the scan found eligible, in `delete` too.
- Empty lists are `[]`, never `null`.
- stdout holds one JSON document. Questions, warnings and errors go to stderr. After a fatal error stdout is empty, with one exception: a real `delete` that stops after deleting has started still prints its document, so that a script learns what is gone.
- Exit codes don't change with `--json`.

## Security

`mappings.yaml` belongs to the user but decides what can be deleted, so it is checked as strictly as outside input. Limit the file to 1 MiB **(decided here)**. Every folder still passes the Git and nested repository checks.

## Open questions

Listed in [PLAN.md](PLAN.md#open-questions).
