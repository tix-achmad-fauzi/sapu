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

const (
	typeFlag = "type"
	jsonFlag = "json"
)

func newScanCmd(configDir func() (string, error)) *cobra.Command {
	var (
		types  []string
		asJSON bool
	)

	scan := &cobra.Command{
		Use:   "scan [path]",
		Short: "Find the build output and dependency folders below a path, and save the result",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runScan(cmd, configDir, args, types, asJSON)
		},
	}
	addTypeFlag(scan, &types)
	addJSONFlag(scan, &asJSON)

	return scan
}

// addTypeFlag adds the flag that limits a command to some types.
func addTypeFlag(command *cobra.Command, types *[]string) {
	// Not StringSliceVar: it reads a value as one line of CSV, so it would drop
	// whatever follows a line break.
	command.Flags().StringArrayVar(types, typeFlag, nil, "only these `stacks`, such as maven,gradle")
}

// addJSONFlag adds the flag that makes a command print JSON. With it, stdout
// holds one document, or nothing after a fatal error.
func addJSONFlag(command *cobra.Command, asJSON *bool) {
	command.Flags().BoolVar(asJSON, jsonFlag, false, "print machine-readable output")
}

// typeFilter returns the active mappings, the user's applied to the built-in
// ones, and the types named by the values of the type flag once each of them is
// known to be one of the mappings.
func typeFilter(
	cmd *cobra.Command, configDir func() (string, error), values []string,
) ([]mapping.Mapping, []string, error) {
	_, mappings, err := loadMappings(configDir)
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

// loadMappings returns the folder that configDir names and the mappings read
// below it. There is no falling back to the built-in ones: they could delete
// what the user's file keeps.
func loadMappings(configDir func() (string, error)) (string, []mapping.Mapping, error) {
	dir, err := configDir()
	if err != nil {
		return "", nil, fmt.Errorf("finding the configuration folder: %w", err)
	}

	mappings, err := mapping.Load(dir)
	if err != nil {
		return "", nil, err
	}

	return dir, mappings, nil
}

func runScan(
	cmd *cobra.Command, configDir func() (string, error), args, values []string, asJSON bool,
) error {
	path := "."
	if len(args) > 0 {
		path = args[0]
	}

	mappings, types, err := typeFilter(cmd, configDir, values)
	if err != nil {
		return err
	}

	scan, err := scanAndSave(cmd, path, mappings, types, asJSON)
	if err != nil {
		return err
	}

	// Written after saving: a failure to save leaves stdout empty.
	if asJSON {
		if err := output.ListingJSON(cmd.OutOrStdout(), scan); err != nil {
			return err
		}
	}

	if hasSkipped(scan.Folders) || len(scan.Problems) > 0 {
		return errPartial
	}

	return nil
}

// scanAndSave scans path for the types, prints the folders found with a warning
// for each problem, saves the result and returns it. With asJSON it prints only
// the warnings, and leaves the folders to the caller.
func scanAndSave(
	cmd *cobra.Command, path string, mappings []mapping.Mapping, types []string, asJSON bool,
) (store.Scan, error) {
	result, err := scanner.Scan(cmd.Context(), path, scanner.Options{
		Mappings: mappings,
		Types:    types,
		Checker:  cleaner.New(),
	})
	if err != nil {
		return store.Scan{}, err
	}

	now := time.Now()
	if !asJSON {
		if err := output.Table(cmd.OutOrStdout(), result.Folders, homeDir(), now); err != nil {
			return store.Scan{}, err
		}
	}

	problems := make([]store.Problem, 0, len(result.Problems))
	for _, problem := range result.Problems {
		problems = append(problems, store.Problem{Path: problem.Path, Message: problem.Err.Error()})
	}

	printProblems(cmd, problems)

	// Saved after printing, so that a failure here costs none of the results.
	scan := store.Scan{
		ScannedAt: now,
		Root:      result.Root,
		Types:     types,
		Folders:   result.Folders,
		Problems:  problems,
	}
	if err := saveScan(scan); err != nil {
		return store.Scan{}, err
	}

	return scan, nil
}

// hasSkipped reports whether a scan skipped any of the folders.
func hasSkipped(folders []scanner.Folder) bool {
	return slices.ContainsFunc(folders, func(folder scanner.Folder) bool {
		return folder.Status != scanner.StatusEligible
	})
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
