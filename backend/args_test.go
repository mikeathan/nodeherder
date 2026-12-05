package main

import (
	"flag"
	"testing"
)

func TestParseArgsAcceptsDeprecatedBuildType(t *testing.T) {
	args := parseArgs(flag.NewFlagSet("nodeherder", flag.ContinueOnError), []string{"-port", "4120", "-buildType", "production", "-logLevel", "debug"})
	if args.port != 4120 || args.logLevel != "debug" {
		t.Fatalf("args = %+v", args)
	}
}

func TestParseArgsDefaults(t *testing.T) {
	args := parseArgs(flag.NewFlagSet("nodeherder", flag.ContinueOnError), nil)
	if args.port != 4110 || args.logLevel != "info" || args.healthcheck {
		t.Fatalf("args = %+v", args)
	}
}

func TestParseArgsHealthcheck(t *testing.T) {
	args := parseArgs(flag.NewFlagSet("nodeherder", flag.ContinueOnError), []string{"-healthcheck", "-port", "4120"})
	if !args.healthcheck || args.port != 4120 {
		t.Fatalf("args = %+v", args)
	}
}
