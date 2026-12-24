// Package scanner finds build output and dependency folders.
package scanner

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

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

// Folder is one matched folder.
type Folder struct {
	// Path is the absolute path of the matched folder.
	Path string
	// Module is the absolute path of the folder holding the marker.
	Module string
	// Types lists every matching type, in mapping order.
	Types []string
	// Kind says whether the folder holds build output or dependencies.
	Kind Kind
	// RequiresGit marks a folder that may only be deleted in a Git project.
	RequiresGit bool
}

// Problem is a folder that could not be read.
type Problem struct {
	Path string
	Err  error
}

// matcher collects the folders of one module.
type matcher struct {
	// listings caches the folders read, so that each is reported only once.
	listings map[string][]fs.DirEntry
	found    map[string]*Folder
	problems []Problem
}

// match returns the folders that the mappings find for the module at dir, one
// entry per folder, sorted by path.
func match(dir string, mappings []mapping.Mapping) ([]Folder, []Problem) {
	m := matcher{listings: map[string][]fs.DirEntry{}, found: map[string]*Folder{}}
	entries := m.read(dir)

	for _, mp := range mappings {
		if !hasMarker(entries, mp.Markers) {
			continue
		}

		m.add(dir, mp, mp.Outputs, KindBuild)
		m.add(dir, mp, mp.Dependencies, KindDependency)
	}

	var folders []Folder
	for _, key := range slices.Sorted(maps.Keys(m.found)) {
		folders = append(folders, *m.found[key])
	}

	return folders, m.problems
}

func (m *matcher) read(dir string) []fs.DirEntry {
	if entries, ok := m.listings[dir]; ok {
		return entries
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		m.problems = append(m.problems, Problem{Path: dir, Err: fmt.Errorf("reading folder: %w", err)})
	}

	m.listings[dir] = entries

	return entries
}

// add records the folders of module that the mapping entries name.
func (m *matcher) add(module string, mp mapping.Mapping, entries []string, kind Kind) {
	for _, entry := range entries {
		for _, dir := range m.folders(module, strings.Split(entry, "/")) {
			m.record(module, dir, mp, kind)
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
// answer wins. Calls for one mapping must follow each other.
func (m *matcher) record(module, dir string, mp mapping.Mapping, kind Kind) {
	folder, ok := m.found[dir]
	if !ok {
		folder = &Folder{Path: dir, Module: module, Kind: kind}
		m.found[dir] = folder
	}

	if len(folder.Types) == 0 || folder.Types[len(folder.Types)-1] != mp.Name {
		folder.Types = append(folder.Types, mp.Name)
	}

	if kind == KindDependency {
		folder.Kind = KindDependency
	}

	folder.RequiresGit = folder.RequiresGit || mp.RequireGit
}

// hasMarker reports whether a regular file in entries matches one of markers.
func hasMarker(entries []fs.DirEntry, markers []string) bool {
	return slices.ContainsFunc(entries, func(entry fs.DirEntry) bool {
		return entry.Type().IsRegular() && slices.ContainsFunc(markers, func(marker string) bool {
			return matches(marker, entry.Name())
		})
	})
}

// matches reports whether name fits pattern. A bad pattern fits nothing;
// validated mappings have none.
func matches(pattern, name string) bool {
	ok, err := path.Match(pattern, name)

	return err == nil && ok
}
