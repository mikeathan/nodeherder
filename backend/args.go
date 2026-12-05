package main

import (
	"flag"
	"fmt"
	"os"
)

type cmdArgs struct {
	port        int
	logLevel    string
	healthcheck bool
}

func readArgs() *cmdArgs {
	return parseArgs(flag.CommandLine, os.Args[1:])
}

// parseArgs parses command-line flags. -buildType is still accepted for existing service
// definitions but ignored; it never had an effect. An invalid port exits with status 2 and a
// message on stderr, matching the flag package's own usage errors.
func parseArgs(flags *flag.FlagSet, arguments []string) *cmdArgs {
	port := flags.Int("port", 4110, "port number")
	_ = flags.String("buildType", "", "deprecated and ignored")
	logLevel := flags.String("logLevel", "info", "logging level")
	healthcheck := flags.Bool("healthcheck", false, "probe the local readiness endpoint and exit")

	_ = flags.Parse(arguments)
	if *port <= 0 || *port > 65535 {
		fmt.Fprintf(os.Stderr, "invalid port number %d\n", *port)
		os.Exit(2)
	}

	return &cmdArgs{port: *port, logLevel: *logLevel, healthcheck: *healthcheck}
}
