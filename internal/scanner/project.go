package scanner

// This file finds the folders that declare a multi-module build. The answer only
// groups the display; it never decides what may be deleted.

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"unicode/utf8"
)

// maxBuildFile is the largest build file that is read. A larger one declares
// nothing.
const maxBuildFile = 4 << 20

// rootFiles are the files whose presence alone declares a multi-module build.
var rootFiles = []string{
	"settings.gradle", "settings.gradle.kts", // Gradle
	"pnpm-workspace.yaml", // Node.js
	"*.sln", "*.slnx",     // .NET
	"go.work", // Go
}

// rootContents are the build files that declare a multi-module build only if
// their content says so, each with the check of that content.
var rootContents = map[string]func([]byte) bool{
	"pom.xml":      declaresModules,
	"Cargo.toml":   declaresCargoWorkspace,
	"package.json": declaresNodeWorkspaces,
}

// workspaceTable matches the header of a [workspace] table in a TOML file, or of
// a table below it.
var workspaceTable = regexp.MustCompile(`(?m)^[ \t]*\[[ \t]*workspace[ \t]*(\.|\][ \t]*(#.*)?\r?$)`)

// byteOrderMark starts some files written on Windows. The tools that own them
// accept it, so it is not a fault in the file.
var byteOrderMark = []byte("\ufeff")

// group finds the root project of the folder at dir, listed as entries, and
// hands it down to the folders in it. A folder is grouped before those below it,
// so the first root found is the topmost, and nothing below it is read.
func (m *matcher) group(dir string, entries []fs.DirEntry) {
	root := m.roots[dir]
	if root == "" {
		if !isRoot(dir, entries) {
			return
		}

		root = dir
		m.roots[dir] = root
	}

	for _, entry := range entries {
		if entry.IsDir() {
			m.roots[filepath.Join(dir, entry.Name())] = root
		}
	}
}

// isRoot reports whether the folder at dir, listed as entries, declares a
// multi-module build. Only regular files count, so links are not followed. A
// file that can't be read or parsed, or is larger than maxBuildFile, declares
// nothing.
func isRoot(dir string, entries []fs.DirEntry) bool {
	if findMarker(entries, rootFiles) != "" {
		return true
	}

	return slices.ContainsFunc(entries, func(entry fs.DirEntry) bool {
		declares, ok := rootContents[entry.Name()]
		if !ok || !entry.Type().IsRegular() {
			return false
		}

		data, err := readBuildFile(filepath.Join(dir, entry.Name()))

		return err == nil && declares(data)
	})
}

// readBuildFile returns the content of the file at name, without a byte order
// mark. It fails on a file larger than maxBuildFile.
func readBuildFile(name string) (data []byte, err error) {
	file, err := os.Open(name) //nolint:gosec // a build file that the walk listed, only read
	if err != nil {
		return nil, err
	}

	defer func() {
		err = errors.Join(err, file.Close())
	}()

	// One byte more than allowed tells a larger file from one that just fits.
	data, err = io.ReadAll(io.LimitReader(file, maxBuildFile+1))

	switch {
	case err != nil:
		return nil, err
	case len(data) > maxBuildFile:
		return nil, errors.New("the file is too large")
	}

	return bytes.TrimPrefix(data, byteOrderMark), nil
}

// declaresModules reports whether a Maven pom.xml lists modules, in the project
// itself or in one of its profiles.
func declaresModules(data []byte) bool {
	// Modules are present when the element is, even with nothing inside.
	type modules struct {
		Modules     *struct{} `xml:"modules"`
		Subprojects *struct{} `xml:"subprojects"`
	}

	var pom struct {
		XMLName xml.Name `xml:"project"`
		modules
		Profiles []modules `xml:"profiles>profile"`
	}

	// As xml.Unmarshal does, but also reading a file in an older encoding.
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) {
		return asciiOnly{from: input}, nil
	}

	if err := decoder.Decode(&pom); err != nil {
		return false
	}

	return slices.ContainsFunc(append(pom.Profiles, pom.modules), func(m modules) bool {
		return m.Modules != nil || m.Subprojects != nil
	})
}

// asciiOnly reads a file written in an encoding other than UTF-8, such as
// ISO-8859-1 or windows-1252, with each byte above ASCII replaced. Element names,
// which are all that is read, are ASCII.
type asciiOnly struct{ from io.Reader }

func (a asciiOnly) Read(p []byte) (int, error) {
	n, err := a.from.Read(p)

	for i, b := range p[:n] {
		if b >= utf8.RuneSelf {
			p[i] = '?'
		}
	}

	return n, err
}

// declaresCargoWorkspace reports whether a Cargo.toml has a workspace table. It
// looks at the lines only, as the standard library has no TOML parser.
func declaresCargoWorkspace(data []byte) bool {
	return workspaceTable.Match(data)
}

// declaresNodeWorkspaces reports whether a package.json has a workspaces key.
func declaresNodeWorkspaces(data []byte) bool {
	// A map, as a struct field would also take the key in another case.
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return false
	}

	_, ok := keys["workspaces"]

	return ok
}
