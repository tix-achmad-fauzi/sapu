package scanner

// This file finds the output of a Gradle module that has no build file of its
// own, being configured from a folder above. Unlike the grouping in project.go,
// it adds folders that may be deleted, so it matches nothing when in doubt.

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

const (
	// gradleType is the name of the built-in mapping that turns this rule on,
	// and whose markers are the Gradle build files.
	gradleType = "gradle"
	// gradleOutput is the folder that a module builds into.
	gradleOutput = "build"
	// gradleSources is the folder that shows a module to have code to build.
	gradleSources = "src"
)

// gradleSettings are the files that mark the top of a Gradle build.
var gradleSettings = []string{"settings.gradle", "settings.gradle.kts"}

// coveringSettings returns the settings file nearest to the folder at dir,
// listed as entries: its own, or that of a folder above it, from the scanned one
// down. It is "" without one. The answer is handed down to the folders in dir,
// so a folder must be given before those below it.
func (m *matcher) coveringSettings(dir string, entries []fs.DirEntry) string {
	settings := m.settings[dir]
	if name := findMarker(entries, gradleSettings); name != "" {
		settings = filepath.Join(dir, name)
	}

	if settings == "" {
		return ""
	}

	for _, entry := range entries {
		if entry.IsDir() {
			m.settings[filepath.Join(dir, entry.Name())] = settings
		}
	}

	return settings
}

// addWithoutBuildFile records the build folder of the module at dir, which is
// listed as entries, has no Gradle build file and is covered by the settings
// file, if that names one. The module needs a src folder too. index is that of
// the gradle mapping. Only the built-in one has this rule: a user's own says what
// to match, and one of unknown source is given nothing either.
func (m *matcher) addWithoutBuildFile(dir, settings string, index int, entries []fs.DirEntry) {
	if m.mappings[index].Source != mapping.SourceBuiltIn {
		return
	}

	if settings == "" || !slices.ContainsFunc(entries, isSources) {
		return
	}

	// A folder that was not listed whole may hold a build file after all.
	if _, unread := m.problems[dir]; unread {
		return
	}

	for _, output := range m.folders(dir, strings.Split(gradleOutput, "/")) {
		m.record(dir, settings, output, index, KindBuild)
		// Without a build file, only Git can tell that the folder is output.
		m.found[output].folder.RequiresGit = true
	}
}

// isSources reports whether entry is a real src folder; a link is not.
func isSources(entry fs.DirEntry) bool {
	return entry.IsDir() && entry.Name() == gradleSources
}
