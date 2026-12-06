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
	compact     bool
	backupPath  string
	restorePath string
	includeKeys bool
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
	compact := flags.Bool("compact", false, "compact the databases offline and exit; stop the backend first")
	backupPath := flags.String("backup", "", "write an offline archive to this path and exit; stop the backend first")
	restorePath := flags.String("restore", "", "restore this archive offline and exit; stop the backend first")
	includeKeys := flags.Bool("include-keys", false, "include managed keyring volumes in an offline backup")

	_ = flags.Parse(arguments)
	if *port <= 0 || *port > 65535 {
		fmt.Fprintf(os.Stderr, "invalid port number %d\n", *port)
		os.Exit(2)
	}

	return &cmdArgs{
		port:        *port,
		logLevel:    *logLevel,
		healthcheck: *healthcheck,
		compact:     *compact,
		backupPath:  *backupPath,
		restorePath: *restorePath,
		includeKeys: *includeKeys,
	}
}
