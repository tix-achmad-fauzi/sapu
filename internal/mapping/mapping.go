// Package mapping describes which folders each project type generates, and how
// a project of that type is recognised.
package mapping

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"
)

// Source says where a mapping comes from.
type Source string

const (
	// SourceBuiltIn is a mapping compiled into the binary.
	SourceBuiltIn Source = "built-in"
	// SourceUser is a mapping from the user's file.
	SourceUser Source = "user"
)

// Mapping describes one project type.
type Mapping struct {
	// Name is the type name, such as "maven".
	Name string `yaml:"name"`
	// Markers are file names or patterns; any one of them proves the type.
	Markers []string `yaml:"markers"`
	// Outputs are build output folders, relative to the marker's folder and
	// separated by "/".
	Outputs []string `yaml:"outputs"`
	// Dependencies are downloaded dependency folders, written like Outputs.
	Dependencies []string `yaml:"dependencies"`
	// RequireGit skips the type outside a Git project.
	RequireGit bool `yaml:"require_git"`
	// Source says who wrote the mapping. No YAML document can set it, and Parse
	// leaves it empty.
	Source Source `yaml:"-"`
}

// Parse decodes a YAML document with a top-level "mappings" list and validates
// every entry. Unknown fields are refused, so that a misspelt "require_git"
// can't silently turn the Git requirement off.
func Parse(data []byte) ([]Mapping, error) {
	var file struct {
		Mappings []Mapping `yaml:"mappings"`
	}

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	// io.EOF means the input holds no document, so there are no mappings.
	if err := decoder.Decode(&file); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("decoding mappings: %w", err)
	}

	for i, m := range file.Mappings {
		if err := m.Validate(); err != nil {
			return nil, fmt.Errorf("checking mapping entry %d: %w", i+1, err)
		}
	}

	return file.Mappings, nil
}
