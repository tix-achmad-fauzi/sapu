# Command: Commit

This command helps you create well-formatted commits with conventional commit
messages and emoji.

## Usage

To create a commit, just type:

```
/commit
```

Or with options:

```
/commit --no-verify
```

## Skills

Load only when a check fails or the diff calls for it:

- `.claude/skills/golang-lint/SKILL.md` — If `golangci-lint` reports issues or a `//nolint` is considered
- `.claude/skills/golang-troubleshooting/SKILL.md` — If the build, tests or race detector fail
- `.claude/skills/golang-dependency-management/SKILL.md` — If `go.mod` or `go.sum` changed

## What This Command Does

1. Unless specified with `--no-verify`, automatically runs the pre-commit checks below, in order:
    - `gofmt -l .` — must print nothing
    - `go mod tidy -diff` — `go.mod` and `go.sum` must already be tidy
    - `go vet ./...`
    - `golangci-lint run ./...`
    - `go build ./...`
    - `go test -race ./...`

   If there is no `go.mod` yet, or the commit holds no Go-related changes (`*.go`, `go.mod`, `go.sum`,
   `.golangci.yml`, embedded or `testdata/` files), skip these checks and say so. If `golangci-lint` is
   not installed or `.golangci.yml` is missing, report that lint was not run; never count it as passed.
2. Checks which files are staged with `git status`
3. If 0 files are staged, automatically adds all modified and new files with
   `git add`
4. Performs a `git diff` to understand what changes are being committed
5. Analyzes the diff to determine if multiple distinct logical changes are
   present
6. If multiple distinct changes are detected, suggests breaking the commit into
   multiple smaller commits
7. For each commit (or the single commit if not split), creates a commit message
   using emoji conventional commit format

## Best Practices for Commits

- **Verify before committing**: Ensure code is linted, builds correctly, and
  documentation is updated
- **Atomic commits**: Each commit should contain related changes that serve a
  single purpose
- **Split large changes**: If changes touch multiple concerns, split them into
  separate commits
- **Conventional commit format**: Use the format `<type>: <description>` where
  type is one of:
    - `feat`: A new feature
    - `fix`: A bug fix
    - `docs`: Documentation changes
    - `style`: Code style changes (formatting, etc)
    - `refactor`: Code changes that neither fix bugs nor add features
    - `perf`: Performance improvements
    - `test`: Adding or fixing tests
    - `chore`: Changes to the build process, tools, etc.
- **Present tense, imperative mood**: Write commit messages as commands (e.g., "
  add feature" not "added feature")
- **Concise first line**: Keep the first line under 72 characters
- **Emoji**: Each commit type is paired with an appropriate emoji:
    - ✨ `feat`: New feature
    - 🐛 `fix`: Bug fix
    - 📝 `docs`: Documentation
    - 💄 `style`: Formatting/style
    - ♻️ `refactor`: Code refactoring
    - ⚡️ `perf`: Performance improvements
    - ✅ `test`: Tests
    - 🔧 `chore`: Tooling, configuration
    - 🚀 `ci`: CI/CD improvements
    - 🗑️ `revert`: Reverting changes
    - 🧪 `test`: Add a failing test
    - 🚨 `fix`: Fix compiler/linter warnings
    - 🔒️ `fix`: Fix security issues
    - 👥 `chore`: Add or update contributors
    - 🚚 `refactor`: Move or rename resources
    - 🏗️ `refactor`: Make architectural changes
    - 🔀 `chore`: Merge branches
    - 📦️ `chore`: Add or update compiled files or packages
    - ➕ `chore`: Add a dependency
    - ➖ `chore`: Remove a dependency
    - 🌱 `chore`: Add or update seed files
    - 🧑‍💻 `chore`: Improve developer experience
    - 🧵 `feat`: Add or update code related to multithreading or concurrency
    - 🔍️ `feat`: Improve SEO
    - 🏷️ `feat`: Add or update types
    - 💬 `feat`: Add or update text and literals
    - 🌐 `feat`: Internationalization and localization
    - 👔 `feat`: Add or update business logic
    - 📱 `feat`: Work on responsive design
    - 🚸 `feat`: Improve user experience / usability
    - 🩹 `fix`: Simple fix for a non-critical issue
    - 🥅 `fix`: Catch errors
    - 👽️ `fix`: Update code due to external API changes
    - 🔥 `fix`: Remove code or files
    - 🎨 `style`: Improve structure/format of the code
    - 🚑️ `fix`: Critical hotfix
    - 🎉 `chore`: Begin a project
    - 🔖 `chore`: Release/Version tags
    - 🚧 `wip`: Work in progress
    - 💚 `fix`: Fix CI build
    - 📌 `chore`: Pin dependencies to specific versions
    - 👷 `ci`: Add or update CI build system
    - 📈 `feat`: Add or update analytics or tracking code
    - ✏️ `fix`: Fix typos
    - ⏪️ `revert`: Revert changes
    - 📄 `chore`: Add or update license
    - 💥 `feat`: Introduce breaking changes
    - 🍱 `assets`: Add or update assets
    - ♿️ `feat`: Improve accessibility
    - 💡 `docs`: Add or update comments in source code
    - 🗃️ `db`: Perform database related changes
    - 🔊 `feat`: Add or update logs
    - 🔇 `fix`: Remove logs
    - 🤡 `test`: Mock things
    - 🥚 `feat`: Add or update an easter egg
    - 🙈 `chore`: Add or update .gitignore file
    - 📸 `test`: Add or update snapshots
    - ⚗️ `experiment`: Perform experiments
    - 🚩 `feat`: Add, update, or remove feature flags
    - 💫 `ui`: Add or update animations and transitions
    - ⚰️ `refactor`: Remove dead code
    - 🦺 `feat`: Add or update code related to validation
    - ✈️ `feat`: Improve offline support

## Guidelines for Splitting Commits

When analyzing the diff, consider splitting commits based on these criteria:

1. **Different concerns**: Changes to unrelated parts of the codebase
2. **Different types of changes**: Mixing features, fixes, refactoring, etc.
3. **File patterns**: Changes to different types of files (e.g., source code vs
   documentation)
4. **Logical grouping**: Changes that would be easier to understand or review
   separately
5. **Size**: Very large changes that would be clearer if broken down

## Examples

Good commit messages:

- ✨ feat: add scan command with table output
- 🐛 fix: keep scanning when a folder is unreadable
- 📝 docs: add the built-in mapping table to the README
- ♻️ refactor: extract marker matching from the scanner
- 🚨 fix: resolve golangci-lint warnings in the cleaner package
- 🧑‍💻 chore: add make targets for lint and test
- 🩹 fix: align the size column in list output
- 🚑️ fix: re-run the Git check just before deletion
- 🔥 fix: remove unused mapping fields
- 🦺 feat: reject mapping outputs that contain ".."
- 💚 fix: resolve failing Windows tests in CI
- 🔒️ fix: confine deletion to the scanned path with os.Root
- 🧵 feat: measure folder sizes with a bounded worker pool

Example of splitting commits:

- First commit: ➕ chore: add cobra dependency
- Second commit: ✨ feat: add built-in Zig mapping
- Third commit: ✅ test: cover nested Zig modules
- Fourth commit: 📝 docs: document the Zig mapping in the README
- Fifth commit: 🚨 fix: resolve linting issues in the mapping package

## Command Options

- `--no-verify`: Skip running the pre-commit checks (format, tidy, vet, lint, build, test)

## Important Notes

- By default, the pre-commit checks listed above will run to ensure code quality
- Never stage compiled binaries, `dist/`, or coverage profiles; suggest a
  `.gitignore` entry instead
- If these checks fail, you'll be asked if you want to proceed with the commit
  anyway or fix the issues first
- If specific files are already staged, the command will only commit those files
- If no files are staged, it will automatically stage all modified and new files
- The commit message will be constructed based on the changes detected
- Before committing, the command will review the diff to identify if multiple
  commits would be more appropriate
- If suggesting multiple commits, it will help you stage and commit the changes
  separately
- Always reviews the commit diff to ensure the message matches the changes
