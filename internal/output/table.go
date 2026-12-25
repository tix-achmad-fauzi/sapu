// Package output prints scan results and mappings.
package output

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

const nothingFound = "No build output or dependency folders found.\n"

// Table writes the folders to w. Those that may be deleted are in two groups,
// build output and dependencies, each with its total. Within a group, the
// folders of one root project follow a row with their combined size, with paths
// relative to the project; a project with one folder there takes one line. The
// rest follow under "SKIPPED" with their reason. Every list has the largest
// first, then by path, and a group is left out when empty. Ages are counted back
// from now. Paths below home start with "~"; an empty home shortens nothing.
func Table(w io.Writer, folders []scanner.Folder, home string, now time.Time) error {
	return writeAligned(w, 10, render(folders, home, now))
}

// Mappings writes the mappings to w, one row each in the order given, followed
// by the path of the user's file, whether or not it is there. Everything that the
// user's file can set is escaped.
func Mappings(w io.Writer, mappings []mapping.Mapping, userFile string) error {
	var text strings.Builder

	if len(mappings) == 0 {
		text.WriteString("No active mappings.\n")
	} else {
		text.WriteString("TYPE\tSOURCE\tMARKERS\tOUTPUTS\tDEPENDENCIES\tREQUIRES GIT\n")
	}

	for _, m := range mappings {
		requiresGit := "no"
		if m.RequireGit {
			requiresGit = "yes"
		}

		text.WriteString(strings.Join([]string{
			Escape(m.Name),
			Escape(string(m.Source)),
			list(m.Markers),
			list(m.Outputs),
			list(m.Dependencies),
			requiresGit,
		}, "\t") + "\n")
	}

	text.WriteString("\nUser mappings file: " + Escape(userFile) + "\n")

	return writeAligned(w, 0, text.String())
}

// list returns the items on one line, escaped, or "-" without any.
func list(items []string) string {
	if len(items) == 0 {
		return "-"
	}

	return Escape(strings.Join(items, ", "))
}

// writeAligned writes text to w, lining up its tab-separated columns, each at
// least minWidth wide.
func writeAligned(w io.Writer, minWidth int, text string) error {
	table := tabwriter.NewWriter(w, minWidth, 0, 3, ' ', 0)

	// The tab writer passes some lines on at once and holds others back until
	// Flush, so both calls can report a failed write.
	if _, err := io.WriteString(table, text); err != nil {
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

	for _, p := range byProject(rows) {
		total += p.size

		if len(p.folders) == 1 {
			only := p.folders[0]
			part.WriteString(renderRow(only, Escape(shorten(only.Path, home)), now))

			continue
		}

		fmt.Fprintf(&part, "\t%s\t\t%s (%d folders)\n",
			formatSize(p.size), Escape(shorten(p.path, home)), len(p.folders))

		for _, folder := range p.folders {
			part.WriteString(renderRow(folder, "  "+Escape(within(p.path, folder.Path, home)), now))
		}
	}

	part.WriteString("TOTAL\t" + formatSize(total) + "\n")

	return part.String()
}

// project is the folders of one root project in a group.
type project struct {
	path    string
	size    int64
	folders []scanner.Folder
}

// byProject gathers the folders of each project, keeping their order. The
// projects come with the largest combined size first, then by path.
func byProject(folders []scanner.Folder) []*project {
	found := map[string]*project{}

	for _, folder := range folders {
		// Without a root project, the module is the project.
		path := cmp.Or(folder.Project, folder.Module, folder.Path)

		p, ok := found[path]
		if !ok {
			p = &project{path: path}
			found[path] = p
		}

		p.size += folder.Size
		p.folders = append(p.folders, folder)
	}

	return slices.SortedFunc(maps.Values(found), func(a, b *project) int {
		return cmp.Or(cmp.Compare(b.size, a.size), strings.Compare(a.path, b.path))
	})
}

// renderRow returns the row of one folder. The path is printed as given.
func renderRow(folder scanner.Folder, path string, now time.Time) string {
	return strings.Join([]string{
		Escape(folder.Types[0]),
		formatSize(folder.Size),
		formatAge(folder.LastChanged, now),
		path,
	}, "\t") + "\n"
}

// within returns path relative to the project, or shortened as any other path if
// it can't be made relative.
func within(project, path, home string) string {
	rel, err := filepath.Rel(project, path)
	if err != nil {
		return shorten(path, home)
	}

	return rel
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
