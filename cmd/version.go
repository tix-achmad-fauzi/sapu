package cmd

import (
	"cmp"
	"fmt"
	"runtime/debug"
	"strings"
)

// GoReleaser sets these with -ldflags "-X …", so their names are also written
// in .goreleaser.yaml. The linker ignores a name it doesn't find.
var version, commit, date string

// unknown stands for what neither the linker nor the build information says.
const unknown = "unknown"

// build says which source a binary was made from, and when that source was
// committed.
type build struct {
	version, commit, date string
}

// describe returns what --version prints after "sapu version ". The fields of
// set come first; info, which is nil for a binary that carries none, fills in
// the empty ones. A binary from "go install" has a version there but neither a
// commit nor a date.
func describe(set build, info *debug.BuildInfo) string {
	var (
		found    build
		modified string
	)

	if info != nil {
		found.version = info.Main.Version

		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				found.commit = setting.Value
			case "vcs.time":
				found.date = setting.Value
			case "vcs.modified":
				if setting.Value == "true" {
					modified = " with uncommitted changes"
				}
			}
		}
	}

	// A module version starts with "v" and GoReleaser's doesn't; both print
	// the same.
	return fmt.Sprintf("%s (commit %s%s, date %s)",
		strings.TrimPrefix(cmp.Or(set.version, found.version, unknown), "v"),
		cmp.Or(set.commit, found.commit, unknown),
		modified,
		cmp.Or(set.date, found.date, unknown),
	)
}

// buildVersion describes this binary.
func buildVersion() string {
	// The information is nil when there is none.
	info, _ := debug.ReadBuildInfo()

	return describe(build{version: version, commit: commit, date: date}, info)
}
