package main

import "testing"

func TestParseMemUsage(t *testing.T) {
	used, limit := parseMemUsage("123.5MiB / 512MiB")
	if used != 123.5 || limit != 512 {
		t.Fatalf("unexpected memory parse: %v / %v", used, limit)
	}
	used, limit = parseMemUsage("1.5GiB / 2GiB")
	if used != 1536 || limit != 2048 {
		t.Fatalf("unexpected GiB parse: %v / %v", used, limit)
	}
}

func TestParsePercent(t *testing.T) {
	if got := parsePercent("12.34%"); got != 12.34 {
		t.Fatalf("unexpected percent: %v", got)
	}
}
