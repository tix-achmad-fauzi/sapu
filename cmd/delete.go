package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/tix-achmad-fauzi/sapu/internal/cleaner"
	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/output"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
	"github.com/tix-achmad-fauzi/sapu/internal/store"
)

var (
	errNoTerminal = errors.New(
		"delete asks before it removes anything, so it needs a terminal; " +
			"--yes deletes without asking, and --dry-run works without one",
	)
	errInterrupted = errors.New("interrupted")
)

// deleteOptions are the options of "delete" that are either on or off.
type deleteOptions struct {
	// dryRun changes nothing, and wins over yes.
	dryRun bool
	// yes deletes the build output without asking. It never includes the
	// dependencies.
	yes bool
	// deps includes the dependencies with the build output.
	deps bool
	json bool
}

// asks reports whether the options leave a question to answer.
func (o deleteOptions) asks() bool {
	return !o.yes
}

// newDeleteCmd builds "delete". isTerminal says whether stdin is a terminal,
// where a person can answer; the answers are read from the command's input.
func newDeleteCmd(isTerminal func() bool, configDir func() (string, error)) *cobra.Command {
	var (
		types   []string
		options deleteOptions
	)

	remove := &cobra.Command{
		Use:   "delete [path]",
		Short: "Delete the folders of the last scan, or of a new scan of a path, after asking",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mappings, names, err := typeFilter(cmd, configDir, types)
			if err != nil {
				return err
			}

			return runDelete(cmd, args, mappings, names, options, isTerminal)
		},
	}
	addTypeFlag(remove, &types)
	addJSONFlag(remove, &options.json)
	remove.Flags().BoolVar(&options.dryRun, "dry-run", false, "show what would be deleted and change nothing")
	remove.Flags().BoolVar(&options.yes, "yes", false, "delete the build output without asking; keep dependencies")
	remove.Flags().BoolVar(&options.deps, "deps", false, "include the dependencies; with --yes, without asking")

	return remove
}

// runDelete deletes folders of the types. The mappings are those of every type,
// so that the second check can see what a folder holds.
func runDelete(
	cmd *cobra.Command, args []string, mappings []mapping.Mapping, types []string,
	options deleteOptions, isTerminal func() bool,
) error {
	scan, err := listScan(cmd, args, mappings, types, options.json)
	if err != nil {
		return err
	}

	// All the folders, so that one of another type protects what holds it.
	plan := cleaner.NewPlan(scan.Root, scan.Folders, types)
	// What the scan itself skipped or couldn't check is left behind too.
	partial := len(plan.Skipped) > 0 || len(scan.Problems) > 0

	// From here on, the folders of the scan are those the deletion is about.
	about := scan
	about.Folders = scanner.FilterTypes(scan.Folders, types)

	if options.dryRun {
		return previewDelete(cmd, about, plan, mappings, partial, options)
	}

	if options.asks() && !isTerminal() {
		return errNoTerminal
	}

	if len(plan.Build) == 0 && len(plan.Dependencies) == 0 {
		return reportNothing(cmd, about, partial, options.json)
	}

	confirmed, err := choose(cmd, args, about, plan, types, options)
	if err != nil {
		return err
	}

	// Saying no to everything is a success, whatever the scan skipped.
	if confirmed == (cleaner.Confirmed{}) {
		return writeDeletion(cmd, about, plan, nil, options.json)
	}

	return deleteConfirmed(cmd, about, plan, confirmed, mappings, partial, options.json)
}

// reportNothing ends a deletion that has nothing to delete, which only --json
// says anything about.
func reportNothing(cmd *cobra.Command, scan store.Scan, partial, asJSON bool) error {
	if asJSON {
		if err := output.DeletionJSON(cmd.OutOrStdout(), scan, nil, false); err != nil {
			return err
		}
	}

	return exitError(partial)
}

// choose returns the kinds to delete: what --yes and --deps say, or else what is
// answered when asked.
func choose(
	cmd *cobra.Command, args []string, scan store.Scan,
	plan cleaner.Plan, types []string, options deleteOptions,
) (cleaner.Confirmed, error) {
	// --yes takes the place of the question, and of no check.
	if !options.asks() {
		return cleaner.Confirmed{Build: true, Dependencies: options.deps}, nil
	}

	// With --json stdout is for the document, so what is asked about is listed
	// where the question is.
	if options.json {
		if err := showAsked(cmd, args, scan, types); err != nil {
			return cleaner.Confirmed{}, err
		}
	}

	return confirm(cmd, plan, options.deps)
}

// listScan returns the scan to delete from: a new one of the path in args, which
// is saved as "scan" does, or else the saved one. Its warnings are printed, and
// without asJSON its folders too, as "scan" or "list" show them.
func listScan(
	cmd *cobra.Command, args []string, mappings []mapping.Mapping, types []string, asJSON bool,
) (store.Scan, error) {
	if len(args) > 0 {
		return scanAndSave(cmd, args[0], mappings, types, asJSON)
	}

	scan, err := loadScan()
	if err != nil {
		return store.Scan{}, err
	}

	if !asJSON {
		if err := showSaved(cmd.OutOrStdout(), scan, types); err != nil {
			return store.Scan{}, err
		}
	}

	printProblems(cmd, scan.Problems)

	return scan, nil
}

// showAsked lists on stderr the folders that a question is about to be asked
// about, as listScan would have shown them.
func showAsked(cmd *cobra.Command, args []string, scan store.Scan, types []string) error {
	if len(args) > 0 {
		return output.Table(cmd.ErrOrStderr(), scan.Folders, homeDir(), time.Now())
	}

	return showSaved(cmd.ErrOrStderr(), scan, types)
}

// previewDelete checks every folder of the plan again and prints what a run with
// the same options would do, if every question were answered yes. It changes
// nothing.
func previewDelete(
	cmd *cobra.Command, scan store.Scan, plan cleaner.Plan,
	mappings []mapping.Mapping, partial bool, options deleteOptions,
) error {
	// Only --yes without --deps keeps the dependencies whatever is answered.
	confirmed := cleaner.Confirmed{Build: true, Dependencies: options.asks() || options.deps}
	results, previewErr := cleaner.New().Preview(cmd.Context(), plan, confirmed, mappings)

	var reportErr error

	switch {
	case !options.json:
		reportErr = output.Preview(cmd.OutOrStdout(), results, homeDir())
	// A preview that did not finish has nothing to tell a script.
	case previewErr == nil && cmd.Context().Err() == nil:
		reportErr = output.DeletionJSON(cmd.OutOrStdout(), scan, results, true)
	}

	return outcomeError(cmd.Context(), cmp.Or(previewErr, reportErr), partial, results)
}

// confirm asks about each kind of folder that the plan has, or with deps about
// both at once. It asks everything before anything is deleted, and an interrupt
// takes back every answer.
func confirm(cmd *cobra.Command, plan cleaner.Plan, deps bool) (cleaner.Confirmed, error) {
	var (
		confirmed cleaner.Confirmed
		err       error
	)

	ctx, out, in := cmd.Context(), cmd.ErrOrStderr(), cmd.InOrStdin()

	if deps && len(plan.Build) > 0 && len(plan.Dependencies) > 0 {
		confirmed.Build, err = ask(ctx, out, in, output.CombinedQuestion(plan))
		confirmed.Dependencies = confirmed.Build
	} else {
		if len(plan.Build) > 0 {
			confirmed.Build, err = ask(ctx, out, in, output.BuildQuestion(plan))
		}

		if err == nil && len(plan.Dependencies) > 0 {
			confirmed.Dependencies, err = ask(ctx, out, in, output.DependencyQuestion(plan))
		}
	}

	if ctx.Err() != nil {
		return cleaner.Confirmed{}, fmt.Errorf("%w: nothing was deleted", errInterrupted)
	}

	if err != nil {
		return cleaner.Confirmed{}, err
	}

	return confirmed, nil
}

// deleteConfirmed deletes what was confirmed, reports it and takes what is gone
// out of the saved scan.
func deleteConfirmed(
	cmd *cobra.Command, scan store.Scan, plan cleaner.Plan,
	confirmed cleaner.Confirmed, mappings []mapping.Mapping, partial, asJSON bool,
) error {
	results, runErr := cleaner.New().Run(cmd.Context(), plan, confirmed, mappings)

	// Saved before the report, whose write can end the process: a closed pipe does.
	saveErr := forgetFolders(scan, results)
	// Written even after an error, so that what was deleted is never left unsaid.
	// With --json, a run that failed before its first folder writes nothing, as
	// any other fatal error.
	var reportErr error
	if !asJSON || runErr == nil || len(results) > 0 {
		reportErr = writeDeletion(cmd, scan, plan, results, asJSON)
	}

	if saveErr != nil {
		cmd.PrintErrf("Warning: %s. This does not change what was deleted.\n", output.Escape(saveErr.Error()))
	}

	return outcomeError(cmd.Context(), cmp.Or(runErr, reportErr), partial, results)
}

// writeDeletion reports how a deletion ended.
func writeDeletion(
	cmd *cobra.Command, scan store.Scan, plan cleaner.Plan, results []cleaner.Result, asJSON bool,
) error {
	if asJSON {
		return output.DeletionJSON(cmd.OutOrStdout(), scan, results, false)
	}

	return output.Report(cmd.OutOrStdout(), plan, results, homeDir())
}

// forgetFolders takes the folders that were deleted or already gone out of the
// saved scan, if it is still the scan that they were taken from.
func forgetFolders(scan store.Scan, results []cleaner.Result) error {
	var paths []string

	for _, result := range results {
		if result.Outcome == cleaner.OutcomeDeleted || result.Outcome == cleaner.OutcomeGone {
			paths = append(paths, result.Folder.Path)
		}
	}

	if len(paths) == 0 {
		return nil
	}

	cacheDir, err := os.UserCacheDir()
	if err == nil {
		return store.RemoveFolders(cacheDir, scan, paths)
	}

	return fmt.Errorf("updating the saved scan: %w", err)
}

// outcomeError is what a preview or a run ends with: err if there is one, then
// an interrupt, then the folders that are left although they were to be deleted.
func outcomeError(ctx context.Context, err error, partial bool, results []cleaner.Result) error {
	if err != nil {
		return err
	}

	if ctx.Err() != nil {
		return errInterrupted
	}

	left := slices.ContainsFunc(results, func(result cleaner.Result) bool {
		return result.Outcome == cleaner.OutcomeSkipped || result.Outcome == cleaner.OutcomeFailed
	})

	return exitError(partial || left)
}

// exitError is errPartial when folders were skipped or failed.
func exitError(partial bool) error {
	if partial {
		return errPartial
	}

	return nil
}
