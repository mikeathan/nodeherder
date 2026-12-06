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

func TestParseArgsMaintenanceModes(t *testing.T) {
	backup := parseArgs(flag.NewFlagSet("nodeherder", flag.ContinueOnError), []string{"-backup", "/tmp/archive.tar.gz", "-include-keys"})
	if backup.backupPath != "/tmp/archive.tar.gz" || !backup.includeKeys ||
		backup.compact || backup.restorePath != "" {
		t.Fatalf("backup args = %+v", backup)
	}
	restore := parseArgs(flag.NewFlagSet("nodeherder", flag.ContinueOnError), []string{"-restore", "/tmp/archive.tar.gz"})
	if restore.restorePath != "/tmp/archive.tar.gz" || restore.backupPath != "" {
		t.Fatalf("restore args = %+v", restore)
	}
	compact := parseArgs(flag.NewFlagSet("nodeherder", flag.ContinueOnError), []string{"-compact"})
	if !compact.compact {
		t.Fatalf("compact args = %+v", compact)
	}
}
