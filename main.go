// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

// Command wolveflow is the single Wolveflow binary. `wolveflow serve` runs the
// local runtime; every other command is a client of the /v1 API, of that
// runtime or of the hosted service. Run `wolveflow help` for the commands.
package main

import (
	"context"
	"os"

	"github.com/wolveflake/wolveflow/go/local_runtime"
	"github.com/wolveflake/wolveflow/go/wolveflow_cli"
)

// version is set at link time for release builds (see release/build.sh).
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) > 0 && args[0] == "serve" {
		return local_runtime.Serve(args[1:])
	}
	wolveflow_cli.Version = version
	return wolveflow_cli.Run(context.Background(), args, os.Getenv, os.Stdout, os.Stderr)
}
