// Command gomagi runs mutation testing on Go packages.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/nao1215/gomagi/internal/cli"
)

func main() {
	// Stopping on SIGTERM as well as Ctrl-C lets gomagi remove its work
	// directory and stop the test binaries it started.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
