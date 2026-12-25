package mapping

import (
	_ "embed" // for go:embed
	"fmt"
)

//go:embed builtin.yaml
var builtinYAML []byte

// BuiltIn returns the mappings compiled into the binary, in the order of the
// table in the PRD, with their Source set to SourceBuiltIn. Every call decodes them again, so the caller owns the result
// and can't change what another caller sees.
func BuiltIn() ([]Mapping, error) {
	mappings, err := Parse(builtinYAML)
	if err != nil {
		return nil, fmt.Errorf("loading built-in mappings: %w", err)
	}

	for i := range mappings {
		mappings[i].Source = SourceBuiltIn
	}

	return mappings, nil
}
