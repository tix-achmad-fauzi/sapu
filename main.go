// Command sapu finds build output and dependency folders.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/tix-achmad-fauzi/sapu/cmd"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	// The first Ctrl+C cancels the context; stopping then lets the next one end
	// the process. A blocked write never notices that the context is cancelled.
	context.AfterFunc(ctx, stop)

	code := cmd.Execute(ctx, os.Args[1:], os.Stdout, os.Stderr)

	stop()
	os.Exit(code)
}
