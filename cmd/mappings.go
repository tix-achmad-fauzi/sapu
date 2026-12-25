package cmd

import (
	"github.com/spf13/cobra"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/output"
)

// newMappingsCmd returns "mappings", which finds the user's mappings below the
// folder that configDir names.
func newMappingsCmd(configDir func() (string, error)) *cobra.Command {
	var asJSON bool

	command := &cobra.Command{
		Use:   "mappings",
		Short: "Show the active mappings and whether each is built in or yours",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMappings(cmd, configDir, asJSON)
		},
	}
	addJSONFlag(command, &asJSON)

	return command
}

func runMappings(cmd *cobra.Command, configDir func() (string, error), asJSON bool) error {
	dir, mappings, err := loadMappings(configDir)
	if err != nil {
		return err
	}

	if asJSON {
		return output.MappingsJSON(cmd.OutOrStdout(), mappings, mapping.UserFile(dir))
	}

	return output.Mappings(cmd.OutOrStdout(), mappings, mapping.UserFile(dir))
}
