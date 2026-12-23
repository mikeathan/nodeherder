package main

import "testing"

func TestParseVideoControl(t *testing.T) {
	sdp := "v=0\r\nm=video 0 RTP/AVP 26\r\na=rtpmap:26 JPEG/90000\r\na=control:track1\r\nm=audio 0 RTP/AVP 8\r\na=control:track2\r\n"
	if got := parseVideoControl(sdp); got != "track1" {
		t.Fatalf("expected track1, got %q", got)
	}
}

func TestResolveControlURI(t *testing.T) {
	if got := resolveControlURI("rtsp://192.168.50.169:554/stream8/", "track1"); got != "rtsp://192.168.50.169:554/stream8/track1" {
		t.Fatalf("unexpected relative control URI: %s", got)
	}
	if got := resolveControlURI("rtsp://192.168.50.169:554/stream8/", "rtsp://192.168.50.169:554/stream8/track1"); got != "rtsp://192.168.50.169:554/stream8/track1" {
		t.Fatalf("unexpected absolute control URI: %s", got)
	}
}
