package utils

import "mime"

// IsJSONContentType reports whether a Content-Type header value names JSON
// (application/json), ignoring case and parameters such as charset=utf-8.
func IsJSONContentType(header string) bool {
	mediaType, _, err := mime.ParseMediaType(header)
	return err == nil && mediaType == "application/json"
}
