package cmd

import (
	"context"
	"io"
)

// ExecuteIn is Execute with the folder config as the user's configuration
// folder, for the tests outside this package.
func ExecuteIn(ctx context.Context, config string, args []string, stdout, stderr io.Writer) int {
	configDir := func() (string, error) { return config, nil }

	return execute(ctx, newRootCmd(stdinIsTerminal, configDir), args, stdout, stderr)
}
