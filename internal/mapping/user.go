package mapping

// This file reads the user's mappings. They decide what may be deleted, so they
// are checked as strictly as input from outside, and nothing is passed over in
// silence: an entry that was skipped could leave a type on that the user meant
// to turn off.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// maxUserFileSize is the largest user file that is read.
const maxUserFileSize = 1 << 20

// userDocument is the whole user file.
type userDocument struct {
	Mappings []yaml.Node `yaml:"mappings"`
}

// userFields is one entry as written. The pointers tell "not given" from false.
type userFields struct {
	Name         string   `yaml:"name"`
	Markers      []string `yaml:"markers"`
	Outputs      []string `yaml:"outputs"`
	Dependencies []string `yaml:"dependencies"`
	RequireGit   *bool    `yaml:"require_git"`
	Enabled      *bool    `yaml:"enabled"`
}

// userEntry is one checked entry of the user file.
type userEntry struct {
	mapping Mapping
	enabled bool
	// label names the entry and its line in errors.
	label string
}

// UserFile returns the path of the user's mappings, below the user's
// configuration folder.
func UserFile(configDir string) string {
	return filepath.Join(configDir, "sapu", "mappings.yaml")
}

// Load returns the active mappings: the built-in ones with the user's file
// applied. Without that file, or with an empty one, they are the built-in ones.
// A file that can't be used whole is an error, which names the file, the entry
// and, when known, the line.
func Load(configDir string) ([]Mapping, error) {
	builtIn, err := BuiltIn()
	if err != nil {
		return nil, err
	}

	path := UserFile(configDir)

	mappings, err := applyUserFile(builtIn, path)
	if err != nil {
		return nil, fmt.Errorf("loading user mappings from %s: %w", path, err)
	}

	return mappings, nil
}

// applyUserFile merges the file at path, if there is one, into builtIn.
func applyUserFile(builtIn []Mapping, path string) ([]Mapping, error) {
	data, err := readUserFile(path)
	if err != nil {
		return nil, err
	}

	entries, err := parseUser(data)
	if err != nil {
		return nil, err
	}

	return merge(builtIn, entries)
}

// readUserFile returns the content of the file at path, or nothing if there is
// no file. A symbolic link is followed, but one that points nowhere is an error,
// whether it is the file or its folder: the user put something there.
func readUserFile(path string) ([]byte, error) {
	if err := checkUserFolder(filepath.Dir(path)); err != nil {
		return nil, err
	}

	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) && isAbsent(path) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	// Opening a named pipe would wait for someone to write to it.
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}

	file, err := os.Open(path) //nolint:gosec // G304: the user's own mappings file.
	if err != nil {
		return nil, err
	}

	// Nothing was written, so closing can lose nothing.
	defer func() { _ = file.Close() }()

	// One byte more than allowed tells a larger file from one that just fits.
	data, err := io.ReadAll(io.LimitReader(file, maxUserFileSize+1))
	if err != nil {
		return nil, err
	}

	if len(data) > maxUserFileSize {
		return nil, errors.New("larger than 1 MiB")
	}

	return data, nil
}

// checkUserFolder refuses a folder of the user file that is there but can't hold
// it. The folder is checked for itself, since Windows reports a file below a
// regular file as not existing, which would pass for no user file.
func checkUserFolder(dir string) error {
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) && isAbsent(dir) {
		return nil
	}

	if err != nil {
		return err
	}

	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}

	return nil
}

// isAbsent reports whether there is nothing at path, not even a link.
func isAbsent(path string) bool {
	_, err := os.Lstat(path)

	return errors.Is(err, fs.ErrNotExist)
}

// parseUser decodes and checks the user file. Unknown fields are refused.
func parseUser(data []byte) ([]userEntry, error) {
	document, err := decodeUser(data)
	if err != nil {
		return nil, err
	}

	entries := make([]userEntry, 0, len(document.Mappings))
	seen := map[string]int{}

	for i := range document.Mappings {
		entry, err := parseEntry(&document.Mappings[i], i+1)
		if err != nil {
			return nil, err
		}

		if first, ok := seen[entry.mapping.Name]; ok {
			return nil, fmt.Errorf("%s: entry %d has the same name", entry.label, first)
		}

		seen[entry.mapping.Name] = i + 1

		entries = append(entries, entry)
	}

	return entries, nil
}

// decodeUser splits the file into its entries, which parseEntry decodes.
func decodeUser(data []byte) (userDocument, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	var document userDocument

	err := decoder.Decode(&document)
	if errors.Is(err, io.EOF) {
		return userDocument{}, nil
	}

	if err != nil {
		return userDocument{}, oneLine(err)
	}

	var next yaml.Node
	if err := decoder.Decode(&next); !errors.Is(err, io.EOF) {
		if err != nil {
			return userDocument{}, oneLine(err)
		}

		return userDocument{}, fmt.Errorf("line %d: more than one YAML document", next.Line)
	}

	// Entries are decoded one by one, so only a decoding of the whole file can
	// hold its aliases to the library's limit. parseEntry reports the type
	// errors, naming the entry.
	var expanded any
	if err := yaml.Unmarshal(data, &expanded); err != nil {
		if _, ok := errors.AsType[*yaml.TypeError](err); !ok {
			return userDocument{}, err
		}
	}

	return document, nil
}

// parseEntry decodes and checks the entry that is number in the file.
func parseEntry(node *yaml.Node, number int) (userEntry, error) {
	fields, name, err := decodeFields(node)
	if err != nil {
		return userEntry{}, fmt.Errorf("%s: %w", entryLabel(number, name), err)
	}

	label := fmt.Sprintf("%s, line %d", entryLabel(number, fields.Name), node.Line)
	entry := userEntry{
		mapping: Mapping{
			Name:         fields.Name,
			Markers:      fields.Markers,
			Outputs:      fields.Outputs,
			Dependencies: fields.Dependencies,
			// The default is the safe one, so that a mistake in a new entry
			// can't delete files outside Git.
			RequireGit: fields.RequireGit == nil || *fields.RequireGit,
			Source:     SourceUser,
		},
		enabled: fields.Enabled == nil || *fields.Enabled,
		label:   label,
	}

	if strings.TrimSpace(fields.Name) == "" {
		return userEntry{}, fmt.Errorf("%s: no name", entry.label)
	}

	// An entry that turns a type off needs only its name.
	if !entry.enabled {
		return entry, nil
	}

	if err := entry.mapping.check(); err != nil {
		return userEntry{}, fmt.Errorf("%s: %w", entry.label, err)
	}

	return entry, nil
}

// decodeFields decodes the entry at node. A node can't be decoded strictly, so
// the field names are checked here. An error names its line, and comes with the
// entry's name as far as it could be read, to name the entry with.
func decodeFields(node *yaml.Node) (userFields, string, error) {
	var fields userFields

	written := node
	if written.Kind == yaml.AliasNode {
		written = written.Alias
	}

	// An empty entry decodes to nothing, and is then refused for its name.
	if written.Kind != yaml.MappingNode && written.ShortTag() != "!!null" {
		return fields, "", fmt.Errorf("line %d: not a set of fields", node.Line)
	}

	var values map[string]yaml.Node
	if err := node.Decode(&values); err != nil {
		return fields, "", oneLine(err)
	}

	// Kept apart from fields, which leave a null name empty.
	var name string
	if value := values["name"]; value.Kind == yaml.ScalarNode && value.ShortTag() != "!!null" {
		name = value.Value
	}

	known := []string{"name", "markers", "outputs", "dependencies", "require_git", "enabled"}

	// Sorted, so that the same file gives the same error.
	for _, field := range slices.Sorted(maps.Keys(values)) {
		if !slices.Contains(known, field) {
			return fields, name, fmt.Errorf("line %d: unknown field %q", values[field].Line, field)
		}
	}

	if err := node.Decode(&fields); err != nil {
		return fields, name, oneLine(err)
	}

	return fields, name, nil
}

// entryLabel names an entry in errors, by its name too if it has one.
func entryLabel(number int, name string) string {
	if name == "" {
		return fmt.Sprintf("entry %d", number)
	}

	return fmt.Sprintf("entry %d, mapping %q", number, name)
}

// oneLine puts the errors that YAML lists on separate lines on one, since error
// messages are printed with their line breaks escaped.
func oneLine(err error) error {
	if typeError, ok := errors.AsType[*yaml.TypeError](err); ok {
		return errors.New(strings.Join(typeError.Errors, "; "))
	}

	return err
}
