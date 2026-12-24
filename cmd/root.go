// Package cmd defines the sapu command line.
package cmd

import (
	"context"
	"errors"
	"io"

	"github.com/spf13/cobra"

	"github.com/tix-achmad-fauzi/sapu/internal/output"
)

// Exit codes of the sapu command.
const (
	exitOK      = 0
	exitFailure = 1
	// exitPartial means the command finished, but some folders were skipped or
	// failed.
	exitPartial = 2
)

// errPartial ends a command that has already reported the folders it skipped or
// couldn't handle.
var errPartial = errors.New("some folders could not be processed")

// Execute runs sapu with args, which exclude the program name, writes to stdout
// and stderr, and returns the process exit code.
func Execute(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	root := newRootCmd()
	// The slice must not be nil: cobra reads os.Args when it is.
	root.SetArgs(append([]string{}, args...))
	root.SetOut(stdout)
	root.SetErr(stderr)

	err := root.ExecuteContext(ctx)

	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, errPartial):
		return exitPartial
	default:
		// The message can name folders found on disk.
		root.PrintErrln("Error:", output.Escape(err.Error()))

		return exitFailure
	}
}

// newRootCmd builds a fresh command tree, so that no flag state survives a run.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "sapu",
		Short:         "Find build output and dependency folders",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.AddCommand(newScanCmd(), newListCmd())

	return root
}
