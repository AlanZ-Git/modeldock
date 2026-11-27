package main

import (
	"fmt"
	"io"
)

const cliUsage = `ModelDock — foreground instance manager

Usage:
  modeldock                 Start the server using configuration/environment
  modeldock --help | -h     Print this help and exit without starting the server
  modeldock --version       Print version, commit and build time, then exit

Use one option at a time; combined options and positional arguments are rejected.
Configuration: LLAMACTL_CONFIG_PATH points to a YAML file; LLAMACTL_* environment
variables override configuration. No --config or subcommands are supported.
Set a private configuration/state directory before starting without arguments.
See README.md and AGENTS.md for authentication, engine setup and safe recovery.
`

// handleCLI is deliberately independent of config loading and all startup I/O.
func handleCLI(args []string, stdout, stderr io.Writer) (handled bool, code int) {
	if len(args) == 0 {
		return false, 0
	}
	if len(args) != 1 {
		fmt.Fprintln(stderr, "Error: expected one option; combined options and positional arguments are not supported.")
		fmt.Fprint(stderr, cliUsage)
		return true, 2
	}
	switch args[0] {
	case "--help", "-h":
		fmt.Fprint(stdout, cliUsage)
		return true, 0
	case "--version":
		fmt.Fprintf(stdout, "llamactl version: %s\nCommit hash: %s\nBuild time: %s\n", version, commitHash, buildTime)
		return true, 0
	default:
		fmt.Fprintf(stderr, "Error: unsupported argument %q.\n", args[0])
		fmt.Fprint(stderr, cliUsage)
		return true, 2
	}
}
