// Package output prints scan results.
package output

import (
	"cmp"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

const nothingFound = "No build output or dependency folders found.\n"

// Table writes the folders to w. Those that may be deleted are in two groups,
// build output and dependencies, each with its total. The rest follow under
// "SKIPPED" with their reason. Every group lists the largest first, then by
// path, and is left out when empty. Ages are counted back from now. Paths below
// home start with "~"; an empty home shortens nothing.
func Table(w io.Writer, folders []scanner.Folder, home string, now time.Time) error {
	table := tabwriter.NewWriter(w, 10, 0, 3, ' ', 0)

	// The tab writer passes some lines on at once and holds others back until
	// Flush, so both calls can report a failed write.
	if _, err := io.WriteString(table, render(folders, home, now)); err != nil {
		return fmt.Errorf("writing table: %w", err)
	}

	if err := table.Flush(); err != nil {
		return fmt.Errorf("writing table: %w", err)
	}

	return nil
}

// render returns the table with its columns separated by tabs.
func render(folders []scanner.Folder, home string, now time.Time) string {
	if len(folders) == 0 {
		return nothingFound
	}

	sorted := slices.SortedFunc(slices.Values(folders), func(a, b scanner.Folder) int {
		return cmp.Or(cmp.Compare(b.Size, a.Size), strings.Compare(a.Path, b.Path))
	})

	// Only a folder that is marked eligible is listed as deletable.
	var eligible, skipped []scanner.Folder

	for _, folder := range sorted {
		if folder.Status == scanner.StatusEligible {
			eligible = append(eligible, folder)
		} else {
			skipped = append(skipped, folder)
		}
	}

	parts := []string{
		renderGroup("BUILD OUTPUT", ofKind(eligible, scanner.KindBuild), home, now),
		renderGroup("DEPENDENCIES (kept unless you choose to delete them)",
			ofKind(eligible, scanner.KindDependency), home, now),
		renderSkipped(skipped, home),
	}

	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), "\n")
}

// ofKind returns the folders of one kind, in the order given.
func ofKind(folders []scanner.Folder, kind scanner.Kind) []scanner.Folder {
	return slices.DeleteFunc(slices.Clone(folders), func(f scanner.Folder) bool {
		return f.Kind != kind
	})
}

// renderGroup returns the rows of one group and their total, or "" without rows.
func renderGroup(heading string, rows []scanner.Folder, home string, now time.Time) string {
	if len(rows) == 0 {
		return ""
	}

	var (
		part  strings.Builder
		total int64
	)

	part.WriteString(heading + "\nTYPE\tSIZE\tLAST CHANGED\tPATH\n")

	for _, row := range rows {
		total += row.Size
		part.WriteString(strings.Join([]string{
			Escape(row.Types[0]),
			formatSize(row.Size),
			formatAge(row.LastChanged, now),
			Escape(shorten(row.Path, home)),
		}, "\t") + "\n")
	}

	part.WriteString("TOTAL\t" + formatSize(total) + "\n")

	return part.String()
}

// renderSkipped returns the folders that are kept and why, or "" without any.
func renderSkipped(rows []scanner.Folder, home string) string {
	if len(rows) == 0 {
		return ""
	}

	var part strings.Builder

	part.WriteString("SKIPPED\n")

	for _, row := range rows {
		part.WriteString(Escape(shorten(row.Path, home)) + "\t" + Escape(row.Reason.Message) + "\n")
	}

	return part.String()
}

// shorten replaces home at the start of path with "~". It compares whole path
// parts, so the home "/home/ann" leaves "/home/anna" alone.
func shorten(path, home string) string {
	if home == "" {
		return path
	}

	rel, err := filepath.Rel(home, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}

	return filepath.Join("~", rel)
}

// Escape makes text from the file system, such as a path or an error that names
// one, safe to print. Control characters, characters that reorder or break a
// line, and bytes that aren't UTF-8 are written as Go escapes, so that a folder
// name can't alter the terminal. The result is always a single line.
func Escape(text string) string {
	var safe strings.Builder

	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)

		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&safe, `\x%02x`, text[0])
		case unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control, unicode.Zl, unicode.Zp):
			quoted := strconv.QuoteRuneToASCII(r)
			safe.WriteString(quoted[1 : len(quoted)-1])
		default:
			safe.WriteRune(r)
		}

		text = text[size:]
	}

	return safe.String()
}
