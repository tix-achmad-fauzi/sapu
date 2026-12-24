// Package output prints scan results.
package output

import (
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"
	"unicode/utf8"

	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

const nothingFound = "No build output or dependency folders found.\n"

// Table writes the folders to w in two groups, build output and dependencies,
// each sorted by path. A group without folders is left out. Paths below home
// start with "~"; an empty home shortens nothing.
func Table(w io.Writer, folders []scanner.Folder, home string) error {
	table := tabwriter.NewWriter(w, 10, 0, 3, ' ', 0)

	// The tab writer passes some lines on at once and holds others back until
	// Flush, so both calls can report a failed write.
	if _, err := io.WriteString(table, render(folders, home)); err != nil {
		return fmt.Errorf("writing table: %w", err)
	}

	if err := table.Flush(); err != nil {
		return fmt.Errorf("writing table: %w", err)
	}

	return nil
}

// render returns the table with its columns separated by tabs.
func render(folders []scanner.Folder, home string) string {
	if len(folders) == 0 {
		return nothingFound
	}

	groups := []struct {
		heading string
		kind    scanner.Kind
	}{
		{heading: "BUILD OUTPUT", kind: scanner.KindBuild},
		{heading: "DEPENDENCIES (kept unless you choose to delete them)", kind: scanner.KindDependency},
	}

	var parts []string

	for _, group := range groups {
		rows := slices.DeleteFunc(slices.Clone(folders), func(f scanner.Folder) bool {
			return f.Kind != group.kind
		})
		if len(rows) == 0 {
			continue
		}

		slices.SortFunc(rows, func(a, b scanner.Folder) int {
			return strings.Compare(a.Path, b.Path)
		})

		var part strings.Builder

		part.WriteString(group.heading + "\nTYPE\tPATH\n")

		for _, row := range rows {
			part.WriteString(Escape(row.Types[0]) + "\t" + Escape(shorten(row.Path, home)) + "\n")
		}

		parts = append(parts, part.String())
	}

	return strings.Join(parts, "\n")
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
