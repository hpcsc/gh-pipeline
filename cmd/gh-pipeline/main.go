package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/hpcsc/gh-pipeline/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	os.Exit(cli.Run(ctx, os.Args, os.Stdout, os.Stderr))
}
