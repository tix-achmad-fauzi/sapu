package mapping

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// Validate reports why a mapping can't be used. The error names the mapping.
func (m Mapping) Validate() error {
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("mapping has no name")
	}

	if err := m.check(); err != nil {
		return fmt.Errorf("mapping %q: %w", m.Name, err)
	}

	return nil
}

// check is Validate for a mapping that has a name, with errors that don't name
// it.
func (m Mapping) check() error {
	// The name is what --type takes.
	if strings.ContainsFunc(m.Name, func(r rune) bool { return !isNameRune(r) }) {
		return errors.New(`name may only have a-z, 0-9, "-" and "_"`)
	}

	return m.validateEntries()
}

func isNameRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_'
}

func (m Mapping) validateEntries() error {
	if len(m.Markers) == 0 {
		return errors.New("no markers")
	}

	for _, marker := range m.Markers {
		if err := validateMarker(marker); err != nil {
			return fmt.Errorf("marker %q: %w", marker, err)
		}
	}

	if len(m.Outputs) == 0 && len(m.Dependencies) == 0 {
		return errors.New("no output or dependency folders")
	}

	for _, folder := range m.Outputs {
		if err := validateFolder(folder); err != nil {
			return fmt.Errorf("output folder %q: %w", folder, err)
		}
	}

	for _, folder := range m.Dependencies {
		if err := validateFolder(folder); err != nil {
			return fmt.Errorf("dependency folder %q: %w", folder, err)
		}
	}

	return nil
}

// validateMarker accepts a file name or a path.Match pattern for one.
func validateMarker(marker string) error {
	if marker == "" {
		return errors.New("is empty")
	}

	if strings.ContainsAny(marker, `/\`) {
		return errors.New("must be a file name, not a path")
	}

	if _, err := path.Match(marker, ""); err != nil {
		return fmt.Errorf("invalid pattern: %w", err)
	}

	if onlyWildcards(marker) {
		return errors.New("is made only of wildcards, so any file would prove the type")
	}

	return nil
}

// validateFolder accepts a relative path that always stays below the module
// folder, never names the module folder itself, can't match a ".git" folder and
// names something in each part. The explicit checks don't depend on the
// operating system, so a mapping means the same everywhere; filepath.IsLocal
// adds what only the running system knows, such as "NUL" on Windows.
func validateFolder(folder string) error {
	switch {
	case folder == "":
		return errors.New("is empty")
	case strings.HasPrefix(folder, "/") || hasDriveLetter(folder):
		return errors.New("is absolute")
	case strings.Contains(folder, `\`):
		return errors.New(`must use "/" as the separator`)
	case strings.Contains(folder, ":"):
		return errors.New(`contains ":"`)
	case strings.Contains(folder, ".."):
		return errors.New(`contains ".."`)
	case !filepath.IsLocal(filepath.FromSlash(folder)):
		return errors.New("is not a path below the module folder")
	}

	for segment := range strings.SplitSeq(folder, "/") {
		if err := validateSegment(segment); err != nil {
			return err
		}
	}

	return nil
}

// validateSegment accepts one part of a folder: a name or a path.Match pattern
// for one.
func validateSegment(segment string) error {
	if segment == "" || segment == "." {
		return errors.New(`has an empty or "." part`)
	}

	// The Git check reports nothing for ".git", so it can't protect it. As
	// written finds "[^G]", and lowercased covers file systems that ignore case.
	for _, pattern := range []string{segment, strings.ToLower(segment)} {
		matchesGit, err := path.Match(pattern, ".git")
		if err != nil {
			return fmt.Errorf("invalid pattern: %w", err)
		}

		if matchesGit {
			return errors.New(`can match ".git"`)
		}
	}

	if onlyWildcards(segment) {
		return errors.New("has a part made only of wildcards")
	}

	return nil
}

// onlyWildcards reports whether pattern, which path.Match must accept and which
// has no "\", names nothing: it has a "*", "?" or "[...]" and, outside them, no
// character but dots.
func onlyWildcards(pattern string) bool {
	inClass, wildcard := false, false

	for _, r := range pattern {
		switch {
		case inClass:
			inClass = r != ']'
		case r == '*' || r == '?' || r == '[':
			inClass, wildcard = r == '[', true
		case r != '.':
			return false
		}
	}

	return wildcard
}

func hasDriveLetter(folder string) bool {
	return len(folder) >= 2 && folder[1] == ':'
}
