package main

import (
	"context"
	"os"

	"github.com/ChrisXHLeung/secrex/cli/internal/cli"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

func main() {
	app := cli.NewApp(transport.NewCurlTransport())
	os.Exit(app.Run(context.Background(), os.Args[1:]))
}
