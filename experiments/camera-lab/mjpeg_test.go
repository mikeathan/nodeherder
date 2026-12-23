package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"image/color"
	"net"
	"testing"
	"time"
)

// rtpFragment builds one interleaved RTP/JPEG packet.
func rtpFragment(offset int, data []byte, last bool) []byte {
	packet := make([]byte, 24, 24+len(data))
	packet[0] = '$'
	binary.BigEndian.PutUint16(packet[2:], uint16(20+len(data)))
	packet[4], packet[5] = 0x80, 26
	if last {
		packet[5] |= 0x80
	}
	packet[17], packet[18], packet[19] = byte(offset>>16), byte(offset>>8), byte(offset)
	return append(packet, data...)
}

func TestNextFrameSkipsRepliesAndDamagedFrames(t *testing.T) {
	client, camera := net.Pipe()
	defer client.Close()
	defer camera.Close()
	var wire bytes.Buffer
	wire.Write(rtpFragment(3, []byte{9, 9}, true)) // tail of a frame whose start was missed
	image := []byte{0xff, 0xd8, 0xff, 0xda, 0, 2, 7, 0xff, 0x00, 8, 0xff, 0xd9}
	wire.Write(rtpFragment(0, image[:4], false))
	wire.Write(rtpFragment(6, image[6:], true)) // lost fragment
	damaged := bytes.Clone(image)
	damaged[8] = 0x33
	wire.Write(rtpFragment(0, damaged, true))
	wire.WriteString("RTSP/1.0 200 OK\r\nCSeq: 7\r\nContent-Length: 2\r\n\r\nok")
	wire.Write(rtpFragment(0, image[:3], false))
	wire.Write([]byte{'$', 1, 0, 2, 0, 0}) // RTCP on the control channel
	wire.Write(rtpFragment(3, image[3:], true))
	go func() { _, _ = camera.Write(wire.Bytes()) }()

	paced := &pacedReader{source: client}
	stream := &rtspJPEGStream{conn: client, paced: paced, reader: bufio.NewReader(paced), lastSignal: time.Now()}
	frame, err := stream.NextFrame()
	if err != nil {
		t.Fatalf("next frame: %v", err)
	}
	if !bytes.Equal(frame, image) {
		t.Fatalf("unexpected frame: %v", frame)
	}
	if h := stream.health; h.Frames != 1 || h.Incomplete != 1 || h.Corrupt != 1 {
		t.Fatalf("unexpected health: %s", h)
	}
}

func TestIntactJPEG(t *testing.T) {
	real := encodeTestJPEG(t, func(x, y int) color.RGBA { return color.RGBA{uint8(x), uint8(y), uint8(x * y), 255} })
	if !intactJPEG(real) || !intactJPEG(append(bytes.Clone(real), 0, 0)) {
		t.Fatal("a complete image was rejected")
	}
	for _, size := range []int{0, 3, 30, len(real) / 2, len(real) - 2} {
		if intactJPEG(real[:size]) {
			t.Errorf("accepted an image cut to %d of %d bytes", size, len(real))
		}
	}
}

func TestParseRTSPSession(t *testing.T) {
	if id, timeout := parseRTSPSession("abc;timeout=20"); id != "abc" || timeout != 20*time.Second {
		t.Fatalf("unexpected session %q %s", id, timeout)
	}
	if id, timeout := parseRTSPSession("abc"); id != "abc" || timeout != defaultRTSPSessionTimeout {
		t.Fatalf("unexpected default session %q %s", id, timeout)
	}
}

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
