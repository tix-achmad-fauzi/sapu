package output

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/tix-achmad-fauzi/sapu/internal/cleaner"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

// What the folders of each kind are called in questions and reports.
const (
	buildName      = "build output folder"
	dependencyName = "dependency folder"
)

// BuildQuestion asks whether to delete the plan's build output, which must not
// be empty.
func BuildQuestion(plan cleaner.Plan) string {
	return fmt.Sprintf("Delete %s (%s)? [y/N]",
		count(len(plan.Build), buildName), formatSize(scannedSize(plan.Build)))
}

// DependencyQuestion asks whether to delete the plan's dependencies, which must
// not be empty. It starts with "Also" when the plan has build output, which is
// asked about first.
func DependencyQuestion(plan cleaner.Plan) string {
	start := "Delete"
	if len(plan.Build) > 0 {
		start = "Also delete"
	}

	them := "them"
	if len(plan.Dependencies) == 1 {
		them = "it"
	}

	return fmt.Sprintf("%s %s (%s)? You will need to download %s again. [y/N]",
		start, count(len(plan.Dependencies), dependencyName),
		formatSize(scannedSize(plan.Dependencies)), them)
}

// CombinedQuestion asks in one go whether to delete the plan's build output and
// its dependencies, neither of which may be empty.
func CombinedQuestion(plan cleaner.Plan) string {
	return fmt.Sprintf("Delete %s (%s) and %s (%s)? You will need to download the dependencies again. [y/N]",
		count(len(plan.Build), buildName), formatSize(scannedSize(plan.Build)),
		count(len(plan.Dependencies), dependencyName), formatSize(scannedSize(plan.Dependencies)))
}

// scannedSize is the combined size the scan measured.
func scannedSize(folders []scanner.Folder) int64 {
	var total int64
	for _, folder := range folders {
		total += folder.Size
	}

	return total
}

// count writes a number of things, such as "1 dependency folder".
func count(n int, name string) string {
	if n != 1 {
		name += "s"
	}

	return fmt.Sprintf("%d %s", n, name)
}

// Report writes how a deletion ended: the folders that were not deleted, then
// the space freed and the folders nobody chose to delete. Paths below home start
// with "~".
func Report(w io.Writer, plan cleaner.Plan, results []cleaner.Result, home string) error {
	var freed int64

	for _, result := range results {
		if result.Outcome == cleaner.OutcomeDeleted {
			freed += result.Size
		}
	}

	summary := "Freed " + formatSize(freed) + "."

	// A folder of the plan without a result was not chosen.
	var kept []string

	if n := unchosen(plan.Build, results); n > 0 {
		kept = append(kept, count(n, buildName))
	}

	if n := unchosen(plan.Dependencies, results); n > 0 {
		kept = append(kept, count(n, dependencyName))
	}

	if len(kept) > 0 {
		summary += " Kept " + strings.Join(kept, " and ") + "."
	}

	return writeReport(w, results, home, summary)
}

// Preview writes what a deletion would do: the folders it would not delete, then
// the space it would free. Paths below home start with "~".
func Preview(w io.Writer, results []cleaner.Result, home string) error {
	var build, dependencies tally

	for _, result := range results {
		if result.Outcome != cleaner.OutcomeWouldDelete {
			continue
		}

		if result.Folder.Kind == scanner.KindDependency {
			dependencies.add(result.Size)
		} else {
			build.add(result.Size)
		}
	}

	var parts []string

	if build.folders > 0 {
		parts = append(parts, formatSize(build.size)+" from "+count(build.folders, buildName))
	}

	if dependencies.folders > 0 {
		parts = append(parts, formatSize(dependencies.size)+" from "+count(dependencies.folders, dependencyName))
	}

	freed := strings.Join(parts, " and ")
	if freed == "" {
		freed = formatSize(0)
	}

	return writeReport(w, results, home, "Would free "+freed+". Nothing was deleted.")
}

// tally is a number of folders and their combined size.
type tally struct {
	folders int
	size    int64
}

func (t *tally) add(size int64) {
	t.folders++
	t.size += size
}

// unchosen counts the folders that have no result.
func unchosen(folders []scanner.Folder, results []cleaner.Result) int {
	n := 0

	for _, folder := range folders {
		if !hasResult(results, folder.Path) {
			n++
		}
	}

	return n
}

func hasResult(results []cleaner.Result, path string) bool {
	return slices.ContainsFunc(results, func(result cleaner.Result) bool {
		return result.Folder.Path == path
	})
}

// writeReport writes a list for each way a chosen folder was not deleted, then
// the summary. What the scan skipped is left to Table.
func writeReport(w io.Writer, results []cleaner.Result, home, summary string) error {
	line := func(path, reason string) string {
		text := "  " + Escape(shorten(path, home))
		if reason != "" {
			text += ": " + Escape(reason)
		}

		return text + "\n"
	}

	listed := map[cleaner.Outcome][]string{}
	for _, result := range results {
		listed[result.Outcome] = append(listed[result.Outcome], line(result.Folder.Path, result.Reason))
	}

	var text strings.Builder

	for _, section := range []struct {
		outcome cleaner.Outcome
		heading string
	}{
		{cleaner.OutcomeSkipped, "SKIPPED"},
		{cleaner.OutcomeFailed, "FAILED (these folders may be partly deleted)"},
		{cleaner.OutcomeGone, "ALREADY GONE"},
		{cleaner.OutcomeNotReached, "NOT REACHED (interrupted first)"},
	} {
		if lines := listed[section.outcome]; len(lines) > 0 {
			text.WriteString(section.heading + "\n" + strings.Join(lines, "") + "\n")
		}
	}

	text.WriteString(summary + "\n")

	if _, err := io.WriteString(w, text.String()); err != nil {
		return fmt.Errorf("writing report: %w", err)
	}

	return nil
}
