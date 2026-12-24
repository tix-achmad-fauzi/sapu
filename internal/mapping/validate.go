package mapping

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// Validate reports why a mapping can't be used. The error names the mapping.
func (m Mapping) Validate() error {
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("mapping has no name")
	}

	if err := m.validateEntries(); err != nil {
		return fmt.Errorf("mapping %q: %w", m.Name, err)
	}

	return nil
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

	return nil
}

// validateFolder accepts a relative path that always stays below the module
// folder, never names the module folder itself and can't match a ".git" folder.
// The checks don't depend on the operating system, so a mapping means the same
// everywhere.
func validateFolder(folder string) error {
	switch {
	case folder == "":
		return errors.New("is empty")
	case strings.HasPrefix(folder, "/") || hasDriveLetter(folder):
		return errors.New("is absolute")
	case strings.Contains(folder, `\`):
		return errors.New(`must use "/" as the separator`)
	case strings.Contains(folder, ".."):
		return errors.New(`contains ".."`)
	}

	for segment := range strings.SplitSeq(folder, "/") {
		if segment == "" || segment == "." {
			return errors.New(`has an empty or "." part`)
		}

		// The Git check reports nothing for ".git", so it can't protect it.
		// Lowercasing covers file systems that ignore case.
		matchesGit, err := path.Match(strings.ToLower(segment), ".git")
		if err != nil {
			return fmt.Errorf("invalid pattern: %w", err)
		}

		if matchesGit {
			return errors.New(`can match ".git"`)
		}
	}

	return nil
}

func hasDriveLetter(folder string) bool {
	return len(folder) >= 2 && folder[1] == ':'
}
