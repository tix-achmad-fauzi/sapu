package mapping

import (
	"fmt"
	"slices"
)

// merge applies the user's entries, whose names differ, to the built-in
// mappings. An entry replaces the whole built-in mapping of its name, in its
// place, or is added after the built-in ones. One that isn't enabled turns the
// built-in mapping of its name off, and is an error without one: a typo would
// leave that type on.
func merge(builtIn []Mapping, entries []userEntry) ([]Mapping, error) {
	merged := slices.Clone(builtIn)
	off := map[string]bool{}

	var added []Mapping

	for _, entry := range entries {
		at := slices.IndexFunc(builtIn, func(m Mapping) bool { return m.Name == entry.mapping.Name })

		switch {
		case !entry.enabled && at < 0:
			return nil, fmt.Errorf("%s: no built-in mapping has this name, so none can be turned off", entry.label)
		case !entry.enabled:
			off[entry.mapping.Name] = true
		case at < 0:
			added = append(added, entry.mapping)
		default:
			merged[at] = entry.mapping
		}
	}

	merged = slices.DeleteFunc(merged, func(m Mapping) bool { return off[m.Name] })

	return append(merged, added...), nil
}
