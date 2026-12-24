package mapping

import (
	"fmt"
	"slices"
	"strings"
)

// CheckNames reports whether names is a usable selection of types: it must not
// be empty, and each name must belong to one of the mappings. The error lists
// the valid names.
func CheckNames(mappings []Mapping, names []string) error {
	known := make([]string, 0, len(mappings))
	for _, m := range mappings {
		known = append(known, m.Name)
	}

	valid := strings.Join(known, ", ")

	if len(names) == 0 {
		return fmt.Errorf("no type given; valid types are %s", valid)
	}

	for _, name := range names {
		if !slices.Contains(known, name) {
			return fmt.Errorf("unknown type %q; valid types are %s", name, valid)
		}
	}

	return nil
}
