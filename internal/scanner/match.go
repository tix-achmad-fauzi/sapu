// Package scanner finds build output and dependency folders.
package scanner

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

// gitDir holds Git's own data. It is never searched or matched.
const gitDir = ".git"

// Kind says what a matched folder holds.
type Kind int

const (
	// KindBuild is a folder of build output.
	KindBuild Kind = iota + 1
	// KindDependency is a folder of downloaded dependencies.
	KindDependency
)

// Status says whether a matched folder may be deleted.
type Status string

const (
	// StatusEligible is a folder that passed every safety check.
	StatusEligible Status = "eligible"
	// StatusSkipped is a folder that is kept, for the reason given with it.
	StatusSkipped Status = "skipped"
)

// ReasonCode names why a folder is skipped.
type ReasonCode string

const (
	// ReasonNotIgnored is a folder holding files that Git does not ignore.
	ReasonNotIgnored ReasonCode = "not-ignored"
	// ReasonTracked is a folder holding files tracked by Git.
	ReasonTracked ReasonCode = "tracked"
	// ReasonGitFailed is a Git check that did not succeed.
	ReasonGitFailed ReasonCode = "git-failed"
	// ReasonGitMissing is a folder in a Git project when Git is not installed.
	ReasonGitMissing ReasonCode = "git-missing"
	// ReasonRequiresGit is a folder outside Git whose type requires Git.
	ReasonRequiresGit ReasonCode = "requires-git"
	// ReasonNestedRepo is a folder that contains another Git repository.
	ReasonNestedRepo ReasonCode = "nested-repo"
	// ReasonUnreadable is a folder that can't be read completely.
	ReasonUnreadable ReasonCode = "unreadable"
	// ReasonChanged is a folder that is no longer what the saved scan says.
	ReasonChanged ReasonCode = "changed"
)

// Reason explains why a folder is skipped. The zero value means no reason.
type Reason struct {
	Code    ReasonCode
	Message string
}

// Verdict is what a Checker finds out about a folder. It carries the size and
// date too, so that one walk serves both the safety check and the measuring.
type Verdict struct {
	Status      Status
	Reason      Reason
	Size        int64
	LastChanged time.Time
}

// Checker decides whether a matched folder may be deleted.
type Checker interface {
	Check(ctx context.Context, f Folder) (Verdict, error)
}

// Folder is one matched folder.
type Folder struct {
	// Path is the absolute path of the matched folder.
	Path string
	// Module is the absolute path of the folder holding the marker, or, for a
	// Gradle module without a build file, the folder holding src and build.
	Module string
	// Project is the absolute path of the root project: the topmost folder, from
	// the scanned one down to Module, that declares a multi-module build, or
	// Module without one. It is for display only and never decides what may be
	// deleted.
	Project string
	// Evidence is the absolute path of the file that proved the type. It is
	// normally the marker in Module, of the first of Types that Module matches;
	// for a Gradle module without a build file it is the settings file in Module
	// or in a folder above it.
	Evidence string
	// Types lists every matching type, in mapping order.
	Types []string
	// Kind says whether the folder holds build output or dependencies.
	Kind Kind
	// RequiresGit marks a folder that may only be deleted in a Git project.
	RequiresGit bool
	// Size is the total size of the files inside, in bytes.
	Size int64
	// LastChanged is the newest modification time of anything inside.
	LastChanged time.Time
	// Status says whether the folder may be deleted.
	Status Status
	// Reason says why a skipped folder is kept.
	Reason Reason
}

// Problem is a folder that could not be read.
type Problem struct {
	Path string
	Err  error
}

// Match says what a scan of root with the mappings finds at path. It matches as
// that scan does, but reads only the folders on the way from root to path, and
// those that the mappings look into from them. It reports false if the scan
// would not find the folder: nothing matches it, it is not there as a real
// folder under that name, or it lies where the scan doesn't go, as below a link,
// .git or another matched folder.
//
// root must be written as Result.Root is. The folder has no verdict, so its
// Status, Reason, Size and LastChanged are zero. Match fails if ctx is
// cancelled, or if a folder on the way can't be read whole.
func Match(ctx context.Context, root, path string, mappings []mapping.Mapping) (Folder, bool, error) {
	m, wanted, err := matchWay(ctx, root, path, mappings)
	if err != nil || m == nil {
		return Folder{}, false, err
	}

	folders, _ := m.result()
	at := slices.IndexFunc(folders, func(f Folder) bool { return f.Path == wanted })

	if at < 0 {
		return Folder{}, false, nil
	}

	return folders[at], true, nil
}

// MatchInside says which folders a scan of root with the mappings finds inside
// the folder at path, at any depth, sorted by path. A scan does not enter a
// matched folder, so only a mapping pattern of several parts, of a module above
// it, finds a folder there. For a path that the scan would enter instead, the
// answer lacks what the modules inside it would add. There is none for the root
// itself or a path outside it.
//
// root must be written as Result.Root is, and the folders have no verdict, as
// with Match. MatchInside fails if ctx is cancelled, or if a folder on the way,
// the one at path, or one that a mapping looks into inside it can't be read
// whole: the answer could then lack a folder.
func MatchInside(ctx context.Context, root, path string, mappings []mapping.Mapping) ([]Folder, error) {
	m, wanted, err := matchWay(ctx, root, path, mappings)
	if err != nil || m == nil {
		return nil, err
	}

	folders, problems := m.result()
	inside := wanted + string(filepath.Separator)

	for _, problem := range problems {
		if problem.Path == wanted || strings.HasPrefix(problem.Path, inside) {
			return nil, fmt.Errorf("matching inside %s: %w", path, problem.Err)
		}
	}

	return slices.DeleteFunc(folders, func(f Folder) bool { return !strings.HasPrefix(f.Path, inside) }), nil
}

// matchWay matches root and the folders on the way from it to path, and returns
// the matcher with path as a scan would write it, tidied. There is no matcher
// for a path that is not below root.
func matchWay(ctx context.Context, root, path string, mappings []mapping.Mapping) (*matcher, string, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return nil, "", fmt.Errorf("matching %s: %w", path, err)
	}

	if rel == "." || !filepath.IsLocal(rel) {
		return nil, "", nil
	}

	m := newMatcher(mappings)
	if err := m.follow(ctx, root, strings.Split(rel, string(filepath.Separator))); err != nil {
		return nil, "", fmt.Errorf("matching %s: %w", path, err)
	}

	return m, filepath.Join(root, rel), nil
}

// follow matches root and the folders below it on the way to the folder that
// names spells out, as far as the walk would go. A module met on the way may
// still record that folder where the walk itself stops, through a mapping
// pattern of several parts.
func (m *matcher) follow(ctx context.Context, root string, names []string) error {
	// Listed as walk lists it, so that a junction is read as its target.
	entries, err := os.ReadDir(strings.TrimSuffix(root, string(filepath.Separator)) + string(filepath.Separator))
	if err != nil {
		return err
	}

	m.listed[root] = entries
	dir := root

	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}

		entries := m.read(dir)
		// A marker may be among what was not read.
		if err := m.problems[dir]; err != nil {
			return fmt.Errorf("%s: %w", dir, err)
		}

		m.matchDir(dir)
		dir = filepath.Join(dir, name)

		// The walk goes no further, so nothing below is a module.
		if !slices.Contains(m.children(filepath.Dir(dir), entries), dir) {
			break
		}
	}

	return nil
}

// matcher collects the matches and problems of one or more modules.
type matcher struct {
	mappings []mapping.Mapping
	found    map[string]*candidate
	problems map[string]error
	// listed holds the listings of the folders that the walk has yet to pass.
	listed map[string][]fs.DirEntry
	// roots holds the root project of each folder that has one.
	roots map[string]string
	// settings holds the nearest Gradle settings file above each folder that
	// has one.
	settings map[string]string
}

// candidate is a matched folder whose types are not named yet.
type candidate struct {
	folder Folder
	// types holds indexes into the mappings, in ascending order.
	types []int
}

func newMatcher(mappings []mapping.Mapping) *matcher {
	return &matcher{
		mappings: mappings,
		found:    map[string]*candidate{},
		problems: map[string]error{},
		listed:   map[string][]fs.DirEntry{},
		roots:    map[string]string{},
		settings: map[string]string{},
	}
}

// matchDir records the folders that the mappings find for the module at dir. A
// folder must be matched before the folders below it, so that the nearest one
// is recorded as its module and the topmost root as its project.
func (m *matcher) matchDir(dir string) {
	entries := m.read(dir)
	m.group(dir, entries)
	settings := m.coveringSettings(dir, entries)

	for index, mp := range m.mappings {
		marker := findMarker(entries, mp.Markers)
		if marker == "" {
			if mp.Name == gradleType {
				m.addWithoutBuildFile(dir, settings, index, entries)
			}

			continue
		}

		m.add(dir, marker, index, mp.Outputs, KindBuild)
		m.add(dir, marker, index, mp.Dependencies, KindDependency)
	}
}

// matched reports whether the folder at dir has been matched.
func (m *matcher) matched(dir string) bool {
	_, ok := m.found[dir]

	return ok
}

// result returns the folders and the problems, each sorted by path.
func (m *matcher) result() ([]Folder, []Problem) {
	var folders []Folder

	for _, dir := range slices.Sorted(maps.Keys(m.found)) {
		match := m.found[dir]
		for _, index := range match.types {
			match.folder.Types = append(match.folder.Types, m.mappings[index].Name)
		}

		folders = append(folders, match.folder)
	}

	var problems []Problem
	for _, dir := range slices.Sorted(maps.Keys(m.problems)) {
		problems = append(problems, Problem{Path: dir, Err: m.problems[dir]})
	}

	return folders, problems
}

// report records a folder that could not be read, once.
func (m *matcher) report(dir string, err error) {
	if _, ok := m.problems[dir]; !ok {
		m.problems[dir] = fmt.Errorf("reading folder: %w", err)
	}
}

// read lists dir, once however often it is asked for. On an error it reports the
// folder and returns what was read.
func (m *matcher) read(dir string) []fs.DirEntry {
	if entries, ok := m.listed[dir]; ok {
		return entries
	}

	entries, err := os.ReadDir(dir)
	m.keep(dir, entries, err)

	return entries
}

// keep stores the listing of dir, reporting the folder if it was not read whole.
func (m *matcher) keep(dir string, entries []fs.DirEntry, err error) {
	if err != nil {
		m.report(dir, err)
	}

	m.listed[dir] = entries
}

// add records the folders that the mapping entries name, of the module proved by
// the file marker.
func (m *matcher) add(module, marker string, index int, entries []string, kind Kind) {
	evidence := filepath.Join(module, marker)

	for _, entry := range entries {
		for _, dir := range m.folders(module, strings.Split(entry, "/")) {
			m.record(module, evidence, dir, index, kind)
		}
	}
}

// folders returns the real folders below base that match the segments. Names
// are compared with the folder's listing, so that case counts on every platform.
func (m *matcher) folders(base string, segments []string) []string {
	var found []string

	for _, entry := range m.read(base) {
		// A symbolic link or a Windows junction is not a directory here, so
		// neither is matched or entered.
		if !entry.IsDir() || entry.Name() == gitDir || !matches(segments[0], entry.Name()) {
			continue
		}

		child := filepath.Join(base, entry.Name())
		if len(segments) == 1 {
			found = append(found, child)
		} else {
			found = append(found, m.folders(child, segments[1:])...)
		}
	}

	return found
}

// record adds a match. Where types disagree about a folder, the more cautious
// answer wins. The module is the one given last, and the evidence the file
// given first for that module.
func (m *matcher) record(module, evidence, dir string, index int, kind Kind) {
	match, ok := m.found[dir]
	if !ok {
		match = &candidate{folder: Folder{Path: dir, Kind: kind}}
		m.found[dir] = match
	}

	if match.folder.Module != module {
		match.folder.Module = module
		match.folder.Project = cmp.Or(m.roots[module], module)
		match.folder.Evidence = evidence
	}

	if at, ok := slices.BinarySearch(match.types, index); !ok {
		match.types = slices.Insert(match.types, at, index)
	}

	if kind == KindDependency {
		match.folder.Kind = KindDependency
	}

	match.folder.RequiresGit = match.folder.RequiresGit || m.mappings[index].RequireGit
}

// findMarker returns the name of the first regular file in entries that matches
// one of markers, or "" without one. A folder's listing is sorted by name.
func findMarker(entries []fs.DirEntry, markers []string) string {
	at := slices.IndexFunc(entries, func(entry fs.DirEntry) bool {
		return entry.Type().IsRegular() && slices.ContainsFunc(markers, func(marker string) bool {
			return matches(marker, entry.Name())
		})
	})
	if at < 0 {
		return ""
	}

	return entries[at].Name()
}

// matches reports whether name fits pattern. A bad pattern fits nothing;
// validated mappings have none.
func matches(pattern, name string) bool {
	ok, err := path.Match(pattern, name)

	return err == nil && ok
}
