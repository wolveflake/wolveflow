// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

// Command wolveflow starts a local runtime with serve or demo. Other commands
// use the local or hosted HTTP API. Run wolveflow help for the command list.
package main

import (
	"context"
	"os"
	"runtime/debug"

	"github.com/wolveflake/wolveflow/go/local_runtime"
	"github.com/wolveflake/wolveflow/go/wolveflow_cli"
)

// devVersion is the version of a build that carries no version of its own.
const devVersion = "dev"

// version is set at link time for release builds (see release/build.sh).
var version = devVersion

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) > 0 && args[0] == "demo" {
		return local_runtime.Demo(args[1:])
	}
	if len(args) > 0 && args[0] == "serve" {
		return local_runtime.Serve(args[1:])
	}
	wolveflow_cli.Version = buildVersion(version, debug.ReadBuildInfo)
	return wolveflow_cli.Run(context.Background(), args, os.Getenv, os.Stdout, os.Stderr)
}

// buildVersion returns the version set at link time or, without one, the main
// module version the Go toolchain records, which is how a binary built by
// `go install <module>@<version>` knows its version.
func buildVersion(linked string, readBuildInfo func() (*debug.BuildInfo, bool)) string {
	if linked != devVersion {
		return linked
	}
	if info, ok := readBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return devVersion
}
