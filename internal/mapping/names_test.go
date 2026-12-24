package mapping_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
)

func TestCheckNames(t *testing.T) {
	t.Parallel()

	mappings := []mapping.Mapping{{Name: "maven"}, {Name: "gradle"}}

	const valid = "valid types are maven, gradle"

	tests := []struct {
		name    string
		names   []string
		wantErr string
	}{
		{name: "one known name", names: []string{"gradle"}},
		{name: "every known name, repeated", names: []string{"maven", "gradle", "maven"}},
		{name: "nil selection", names: nil, wantErr: "no type given; " + valid},
		{name: "empty selection", names: []string{}, wantErr: "no type given; " + valid},
		{name: "unknown name", names: []string{"maven", "cobol"}, wantErr: `unknown type "cobol"; ` + valid},
		{name: "empty name", names: []string{""}, wantErr: `unknown type ""; ` + valid},
		{name: "names are case-sensitive", names: []string{"Maven"}, wantErr: `unknown type "Maven"; ` + valid},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := mapping.CheckNames(mappings, tt.names)

			if tt.wantErr == "" {
				require.NoError(t, err)

				return
			}

			require.EqualError(t, err, tt.wantErr)
		})
	}
}
