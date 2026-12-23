package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestParseSDP(t *testing.T) {
	sdp := "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=framesize:96 1920-1080\r\nm=audio 0 RTP/AVP 97\r\na=rtpmap:97 PCMA/8000\r\n"
	var result RTSPStreamResult
	parseSDP(sdp, &result)
	if !result.Video || !result.Audio {
		t.Fatalf("expected video and audio, got %+v", result)
	}
	if result.Resolution != "1920x1080" {
		t.Fatalf("expected 1920x1080, got %q", result.Resolution)
	}
	if len(result.Codecs) != 2 || result.Codecs[0] != "H264" || result.Codecs[1] != "PCMA" {
		t.Fatalf("unexpected codecs: %+v", result.Codecs)
	}
}

func TestDigestAuthorizationSelectsQOPAuth(t *testing.T) {
	challenge := `Digest realm="camera", nonce="abc123", qop="auth,auth-int", opaque="xyz", algorithm=MD5`
	header := digestAuthorization(challenge, "DESCRIBE", "rtsp://192.168.50.169:554/stream1", "user", "pass")
	if header == "" || !stringsContains(header, "qop=auth,") || !stringsContains(header, "opaque=\"xyz\"") {
		t.Fatalf("unexpected digest header: %s", header)
	}
}

func TestSanitizeURIRemovesCredentials(t *testing.T) {
	got := sanitizeURI("rtsp://user:pass@192.168.50.169:554/stream1")
	if got != "rtsp://192.168.50.169:554/stream1" {
		t.Fatalf("unexpected sanitized URI: %s", got)
	}
}

func stringsContains(value, fragment string) bool {
	for i := 0; i+len(fragment) <= len(value); i++ {
		if value[i:i+len(fragment)] == fragment {
			return true
		}
	}
	return false
}

func TestAuthHeaderPrefersDigest(t *testing.T) {
	challenge := http.Header{"Www-Authenticate": {`Basic realm="cam"`, `Digest realm="cam", nonce="n"`}}
	if header := authHeader(challenge, "DESCRIBE", "rtsp://cam/", "user", "pass"); !strings.HasPrefix(header, "Digest ") {
		t.Fatalf("password must not be sent in clear when Digest is offered: %q", header)
	}
}
