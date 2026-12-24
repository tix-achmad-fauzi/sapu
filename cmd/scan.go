package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/tix-achmad-fauzi/sapu/internal/cleaner"
	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/output"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
	"github.com/tix-achmad-fauzi/sapu/internal/store"
)

const typeFlag = "type"

func newScanCmd() *cobra.Command {
	var types []string

	scan := &cobra.Command{
		Use:   "scan [path]",
		Short: "Find the build output and dependency folders below a path, and save the result",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runScan(cmd, args, types)
		},
	}
	addTypeFlag(scan, &types)

	return scan
}

// addTypeFlag adds the flag that limits a command to some types.
func addTypeFlag(command *cobra.Command, types *[]string) {
	// Not StringSliceVar: it reads a value as one line of CSV, so it would drop
	// whatever follows a line break.
	command.Flags().StringArrayVar(types, typeFlag, nil, "only these `stacks`, such as maven,gradle")
}

// typeFilter returns the mappings, and the types named by the values of the
// type flag once each of them is known to be one of the mappings.
func typeFilter(cmd *cobra.Command, values []string) ([]mapping.Mapping, []string, error) {
	mappings, err := mapping.BuiltIn()
	if err != nil {
		return nil, nil, err
	}

	types := splitList(values)
	if cmd.Flags().Changed(typeFlag) {
		if err := mapping.CheckNames(mappings, types); err != nil {
			return nil, nil, err
		}
	}

	return mappings, types, nil
}

func runScan(cmd *cobra.Command, args, values []string) error {
	path := "."
	if len(args) > 0 {
		path = args[0]
	}

	mappings, types, err := typeFilter(cmd, values)
	if err != nil {
		return err
	}

	result, err := scanner.Scan(cmd.Context(), path, scanner.Options{
		Mappings: mappings,
		Types:    types,
		Checker:  cleaner.New(),
	})
	if err != nil {
		return err
	}

	now := time.Now()
	if err := output.Table(cmd.OutOrStdout(), result.Folders, homeDir(), now); err != nil {
		return err
	}

	problems := make([]store.Problem, 0, len(result.Problems))
	for _, problem := range result.Problems {
		problems = append(problems, store.Problem{Path: problem.Path, Message: problem.Err.Error()})
	}

	printProblems(cmd, problems)

	// Saved after printing, so that a failure here costs none of the results.
	err = saveScan(store.Scan{
		ScannedAt: now,
		Root:      result.Root,
		Types:     types,
		Folders:   result.Folders,
		Problems:  problems,
	})
	if err != nil {
		return err
	}

	skipped := slices.ContainsFunc(result.Folders, func(folder scanner.Folder) bool {
		return folder.Status != scanner.StatusEligible
	})
	if skipped || len(problems) > 0 {
		return errPartial
	}

	return nil
}

// printProblems warns of each folder that a scan could not read or check.
func printProblems(cmd *cobra.Command, problems []store.Problem) {
	for _, problem := range problems {
		cmd.PrintErrf("Warning: %s: %s\n", output.Escape(problem.Path), output.Escape(problem.Message))
	}
}

// saveScan keeps the scan in the user's cache folder, for "list".
func saveScan(scan store.Scan) error {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return fmt.Errorf("saving the scan: %w", err)
	}

	return store.Save(cacheDir, scan)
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
