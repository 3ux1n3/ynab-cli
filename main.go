package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/3ux1n3/ynab-cli/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Main(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
