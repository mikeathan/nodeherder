package utils

import "testing"

func TestIsJSONContentType(t *testing.T) {
	for header, want := range map[string]bool{
		"application/json":                true,
		"application/json; charset=utf-8": true,
		"Application/JSON;charset=UTF-8":  true,
		"":                                false,
		"text/plain":                      false,
		"application/jsonx":               false,
		"application/json;":               true, // a trailing separator is tolerated by RFC 2045 parsers
		"multipart/form-data; boundary=x": false,
	} {
		if got := IsJSONContentType(header); got != want {
			t.Errorf("IsJSONContentType(%q) = %v, want %v", header, got, want)
		}
	}
}
