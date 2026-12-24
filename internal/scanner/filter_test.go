package scanner

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFilterTypes(t *testing.T) {
	t.Parallel()

	target := Folder{Path: "target", Types: []string{"maven"}, Kind: KindBuild}
	vendor := Folder{Path: "vendor", Types: []string{"php", "go"}, Kind: KindDependency, RequiresGit: true}
	dist := Folder{Path: "dist", Types: []string{"vite"}, Kind: KindBuild}

	tests := []struct {
		name  string
		types []string
		want  []Folder
	}{
		{name: "no selection keeps everything", types: nil, want: []Folder{target, vendor, dist}},
		{name: "empty selection keeps everything", types: []string{}, want: []Folder{target, vendor, dist}},
		{name: "one type", types: []string{"vite"}, want: []Folder{dist}},
		{name: "several types keep their order", types: []string{"vite", "maven"}, want: []Folder{target, dist}},
		{name: "first type of a shared folder", types: []string{"php"}, want: []Folder{vendor}},
		{name: "later type of a shared folder", types: []string{"go"}, want: []Folder{vendor}},
		{name: "nothing selected is present", types: []string{"rust"}, want: []Folder{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			is := assert.New(t)

			folders := []Folder{target, vendor, dist}
			original := slices.Clone(folders)

			got := FilterTypes(folders, tt.types)

			is.Equal(tt.want, got)
			is.Equal(original, folders, "the caller's slice is unchanged")

			// Writing to the result must not reach the caller's slice either.
			if len(got) > 0 {
				got[0] = Folder{}

				is.Equal(original, folders)
			}
		})
	}
}
