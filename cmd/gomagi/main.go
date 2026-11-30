// Command gomagi runs mutation testing on Go packages.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/nao1215/gomagi/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
