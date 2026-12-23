package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

const maxJPEGFrameBytes = 8 << 20

// rtspJPEGStream is an active RTSP JPEG session reading RTP over TCP.
type rtspJPEGStream struct {
	conn       net.Conn
	reader     *bufio.Reader
	frame      []byte
	frameValid bool
	stopWatch  func() bool
}

// fetchRTSPJPEG pulls one complete JPEG frame from an RTSP JPEG track
// (for example Tapo's /stream8) using RTP over RTSP interleaved TCP.
func fetchRTSPJPEG(cfg Config, streamPath string) ([]byte, error) {
	return fetchRTSPJPEGContext(context.Background(), cfg, streamPath)
}

func fetchRTSPJPEGContext(ctx context.Context, cfg Config, streamPath string) ([]byte, error) {
	stream, err := openRTSPJPEGStreamContext(ctx, cfg, streamPath)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	return stream.NextFrame()
}

func openRTSPJPEGStream(cfg Config, streamPath string) (*rtspJPEGStream, error) {
	return openRTSPJPEGStreamContext(context.Background(), cfg, streamPath)
}

func openRTSPJPEGStreamContext(ctx context.Context, cfg Config, streamPath string) (*rtspJPEGStream, error) {
	if streamPath == "" {
		return nil, errors.New("empty RTSP path")
	}
	if !strings.HasPrefix(streamPath, "/") {
		streamPath = "/" + streamPath
	}
	address := net.JoinHostPort(cfg.CameraHost, strconv.Itoa(cfg.RTSPPort))
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("connect failed: %w", err)
	}
	stopWatch := context.AfterFunc(ctx, func() { _ = conn.Close() })
	fail := func(err error) (*rtspJPEGStream, error) {
		stopWatch()
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	reader := bufio.NewReader(conn)
	uri := fmt.Sprintf("rtsp://%s:%d%s", cfg.CameraHost, cfg.RTSPPort, streamPath)
	cseq := 1

	status, headers, body, err := rtspRequest(conn, reader, &cseq, "DESCRIBE", uri, map[string]string{"Accept": "application/sdp"})
	if err != nil {
		return fail(fmt.Errorf("describe failed: %w", err))
	}
	var auth string
	if status == 401 {
		auth = authHeader(headers, "DESCRIBE", uri, cfg.User, cfg.Password)
		if auth == "" {
			return fail(errors.New("RTSP authentication required"))
		}
		status, headers, body, err = rtspRequest(conn, reader, &cseq, "DESCRIBE", uri, map[string]string{
			"Accept":        "application/sdp",
			"Authorization": auth,
		})
		if err != nil {
			return fail(fmt.Errorf("describe auth failed: %w", err))
		}
	}
	if status != 200 {
		return fail(fmt.Errorf("describe returned %d", status))
	}
	contentBase := headers.Get("Content-Base")
	if contentBase == "" {
		contentBase = uri + "/"
	}
	videoControl := parseVideoControl(body)
	if videoControl == "" {
		return fail(errors.New("no video track in SDP"))
	}
	setupURI := resolveControlURI(contentBase, videoControl)

	status, headers, _, err = rtspRequest(conn, reader, &cseq, "SETUP", setupURI, withAuth(map[string]string{
		"Transport": "RTP/AVP/TCP;unicast;interleaved=0-1",
	}, auth))
	if err == nil && status == 401 {
		auth = authHeader(headers, "SETUP", setupURI, cfg.User, cfg.Password)
		status, headers, _, err = rtspRequest(conn, reader, &cseq, "SETUP", setupURI, withAuth(map[string]string{
			"Transport": "RTP/AVP/TCP;unicast;interleaved=0-1",
		}, auth))
	}
	if err != nil {
		return fail(fmt.Errorf("setup failed: %w", err))
	}
	if status != 200 {
		return fail(fmt.Errorf("setup returned %d", status))
	}
	session := strings.Split(headers.Get("Session"), ";")[0]
	if session == "" {
		return fail(errors.New("no RTSP session in setup response"))
	}

	playURL := contentBase
	if playURL == "" {
		playURL = uri
	}
	status, headers, _, err = rtspRequest(conn, reader, &cseq, "PLAY", playURL, withAuth(map[string]string{
		"Session": session,
		"Range":   "npt=0.000-",
	}, auth))
	if err == nil && status == 401 {
		auth = authHeader(headers, "PLAY", playURL, cfg.User, cfg.Password)
		status, headers, _, err = rtspRequest(conn, reader, &cseq, "PLAY", playURL, withAuth(map[string]string{
			"Session": session,
			"Range":   "npt=0.000-",
		}, auth))
	}
	if err != nil {
		return fail(fmt.Errorf("play failed: %w", err))
	}
	if status != 200 {
		return fail(fmt.Errorf("play returned %d", status))
	}
	_ = conn.SetDeadline(time.Time{})

	return &rtspJPEGStream{conn: conn, reader: reader, frameValid: true, stopWatch: stopWatch}, nil
}

func (s *rtspJPEGStream) Close() error {
	if s.stopWatch != nil {
		s.stopWatch()
	}
	return s.conn.Close()
}

// NextFrame reads RTP packets until a complete JPEG frame has been reassembled.
func (s *rtspJPEGStream) NextFrame() ([]byte, error) {
	_ = s.conn.SetReadDeadline(time.Now().Add(12 * time.Second))
	for {
		channel, packet, err := readInterleaved(s.reader)
		if err != nil {
			return nil, fmt.Errorf("read RTP: %w", err)
		}
		if channel != 0 || len(packet) < 20 {
			continue
		}
		if packet[0]>>6 != 2 {
			continue
		}
		marker := packet[1]&0x80 != 0
		// RTP/JPEG: 12-byte RTP header, 8-byte JPEG header, then JPEG bytes
		// at the fragment offset carried in JPEG header bytes 1..3.
		offset := int(packet[13])<<16 | int(packet[14])<<8 | int(packet[15])
		data := packet[20:]
		if offset == 0 {
			s.frame = s.frame[:0]
			s.frameValid = true
		}
		if s.frameValid {
			if offset != len(s.frame) || len(s.frame)+len(data) > maxJPEGFrameBytes {
				s.frameValid = false
			} else {
				s.frame = append(s.frame, data...)
			}
		}
		if marker && s.frameValid && len(s.frame) >= 4 {
			if s.frame[0] == 0xff && s.frame[1] == 0xd8 {
				frame := append([]byte(nil), s.frame...)
				s.frame = s.frame[:0]
				s.frameValid = true
				return frame, nil
			}
			s.frameValid = false
		}
	}
}

func readInterleaved(reader *bufio.Reader) (byte, []byte, error) {
	b, err := reader.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	if b != '$' {
		return 0, nil, fmt.Errorf("unexpected RTSP interleaved marker 0x%02x", b)
	}
	channel, err := reader.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	var lengthBytes [2]byte
	if _, err := io.ReadFull(reader, lengthBytes[:]); err != nil {
		return 0, nil, err
	}
	length := int(binary.BigEndian.Uint16(lengthBytes[:]))
	packet := make([]byte, length)
	if _, err := io.ReadFull(reader, packet); err != nil {
		return 0, nil, err
	}
	return channel, packet, nil
}

func parseVideoControl(sdp string) string {
	inVideo := false
	for _, rawLine := range strings.Split(sdp, "\n") {
		line := strings.TrimSpace(rawLine)
		switch {
		case strings.HasPrefix(line, "m="):
			inVideo = strings.HasPrefix(line, "m=video")
		case inVideo && strings.HasPrefix(line, "a=control:"):
			return strings.TrimSpace(strings.TrimPrefix(line, "a=control:"))
		}
	}
	return ""
}

func resolveControlURI(base, control string) string {
	if strings.HasPrefix(control, "rtsp://") {
		return control
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base + strings.TrimPrefix(control, "/")
}

func withAuth(headers map[string]string, auth string) map[string]string {
	if auth == "" {
		return headers
	}
	headers["Authorization"] = auth
	return headers
}
