package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/tix-achmad-fauzi/sapu/internal/cleaner"
	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/output"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

const typeFlag = "type"

func newScanCmd() *cobra.Command {
	var types []string

	scan := &cobra.Command{
		Use:   "scan [path]",
		Short: "List the build output and dependency folders below a path",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runScan(cmd, args, types)
		},
	}
	// Not StringSliceVar: it reads a value as one line of CSV, so it would drop
	// whatever follows a line break.
	scan.Flags().StringArrayVar(&types, typeFlag, nil, "only these `stacks`, such as maven,gradle")

	return scan
}

func runScan(cmd *cobra.Command, args, values []string) error {
	path := "."
	if len(args) > 0 {
		path = args[0]
	}

	mappings, err := mapping.BuiltIn()
	if err != nil {
		return err
	}

	types := splitList(values)
	if cmd.Flags().Changed(typeFlag) {
		if err := mapping.CheckNames(mappings, types); err != nil {
			return err
		}
	}

	result, err := scanner.Scan(cmd.Context(), path, scanner.Options{
		Mappings: mappings,
		Types:    types,
		Checker:  cleaner.New(),
	})
	if err != nil {
		return err
	}

	if err := output.Table(cmd.OutOrStdout(), result.Folders, homeDir(), time.Now()); err != nil {
		return err
	}

	for _, problem := range result.Problems {
		cmd.PrintErrf("Warning: %s: %s\n", output.Escape(problem.Path), output.Escape(problem.Err.Error()))
	}

	if len(result.Problems) > 0 {
		return errPartial
	}

	return nil
}

// splitList splits every value of a repeatable flag at its commas. No part is
// left out, not even an empty one.
func splitList(values []string) []string {
	var parts []string
	for _, value := range values {
		parts = append(parts, strings.Split(value, ",")...)
	}

	return parts
}

// homeDir returns the home folder with its links resolved, as the scan resolves
// the scanned path. It returns "" when the home folder is unknown, which only
// means that no path is shortened.
func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	resolved, err := filepath.EvalSymlinks(home)
	if err != nil {
		return ""
	}

	return resolved
}
