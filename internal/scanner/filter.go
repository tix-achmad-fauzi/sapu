package scanner

import "slices"

// FilterTypes returns the folders that have at least one of the given types, or
// all of them when types is empty. A folder keeps all its types and its kind, so
// the cautious answer still shows. The result is a new slice; folders is not
// modified.
func FilterTypes(folders []Folder, types []string) []Folder {
	if len(types) == 0 {
		return slices.Clone(folders)
	}

	return slices.DeleteFunc(slices.Clone(folders), func(folder Folder) bool {
		return !slices.ContainsFunc(folder.Types, func(name string) bool {
			return slices.Contains(types, name)
		})
	})
}
