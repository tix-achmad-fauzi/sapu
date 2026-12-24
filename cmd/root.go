// Package cmd defines the sapu command line.
package cmd

import (
	"context"
	"io"

	"github.com/spf13/cobra"
)

// Exit codes of the sapu command.
const (
	exitOK      = 0
	exitFailure = 1
)

// Execute runs sapu with args, which exclude the program name, writes to stdout
// and stderr, and returns the process exit code.
func Execute(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	root := newRootCmd()
	// The slice must not be nil: cobra reads os.Args when it is.
	root.SetArgs(append([]string{}, args...))
	root.SetOut(stdout)
	root.SetErr(stderr)

	if err := root.ExecuteContext(ctx); err != nil {
		root.PrintErrln("Error:", err)

		return exitFailure
	}

	return exitOK
}

// newRootCmd builds a fresh command tree, so that no flag state survives a run.
func newRootCmd() *cobra.Command {
	return &cobra.Command{
		Use:           "sapu",
		Short:         "Find build output and dependency folders",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
}
