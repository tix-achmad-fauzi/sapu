package mapping_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

func TestLoad_merge(t *testing.T) {
	t.Parallel()

	// builtInAt returns the place of a built-in mapping in the table.
	builtInAt := func(name string) int {
		return slices.IndexFunc(builtInTable, func(m mapping.Mapping) bool { return m.Name == name })
	}
	// without is the table with some mappings left out.
	without := func(names ...string) []mapping.Mapping {
		return slices.DeleteFunc(slices.Clone(builtInTable), func(m mapping.Mapping) bool {
			return slices.Contains(names, m.Name)
		})
	}
	replaced := func(with mapping.Mapping) []mapping.Mapping {
		table := slices.Clone(builtInTable)
		table[builtInAt(with.Name)] = with

		return table
	}
	added := func(name string) mapping.Mapping {
		return userMapping(name, []string{"m"}, []string{"o"}, nil, true)
	}

	var everyName strings.Builder

	everyName.WriteString("mappings:\n")

	for _, m := range builtInTable {
		everyName.WriteString("  - {name: " + m.Name + ", enabled: false}\n")
	}

	tests := []struct {
		name string
		data string
		want []mapping.Mapping
	}{
		{
			// Fields aren't combined: node had dependencies and no require_git.
			name: "replaced whole, in its place",
			data: "mappings:\n  - {name: node, markers: [m], outputs: [o]}\n",
			want: replaced(added("node")),
		},
		{
			name: "new ones follow in file order",
			data: `
mappings:
  - {name: zz, markers: [m], outputs: [o]}
  - {name: maven, markers: [m], outputs: [o]}
  - {name: aa, markers: [m], outputs: [o]}
`,
			want: append(replaced(added("maven")), added("zz"), added("aa")),
		},
		{
			name: "turned off with only a name",
			data: "mappings:\n  - {name: maven, enabled: false}\n  - {name: odin, enabled: false}\n",
			want: without("maven", "odin"),
		},
		{
			// What else it says is not used, so it is not checked either.
			name: "the other fields of a disabled entry are not used",
			data: "mappings:\n  - {name: go, enabled: false, markers: ['*'], outputs: ['..']}\n",
			want: without("go"),
		},
		{name: "everything turned off", data: everyName.String(), want: []mapping.Mapping{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := mapping.Load(configWith(t, tt.data))

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
