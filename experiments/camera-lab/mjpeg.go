package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxJPEGFrameBytes = 8 << 20
	// rtspReadBufferBytes holds several frames so paced reads need few syscalls.
	rtspReadBufferBytes = 128 << 10
	// defaultRTSPSessionTimeout is the RFC 2326 default when none is advertised.
	defaultRTSPSessionTimeout = 60 * time.Second
)

// rtspJPEGStream is an active RTSP JPEG session reading RTP over TCP.
// It is used by one goroutine; only Close may be called concurrently.
type rtspJPEGStream struct {
	conn       net.Conn
	reader     *bufio.Reader
	paced      *pacedReader
	frame      []byte
	frameValid bool
	stopWatch  func() bool

	session    string
	uri        string
	cseq       int
	authorize  func(method, uri string) string
	keepalive  time.Duration
	lastSignal time.Time

	health     streamHealth
	sequence   uint16
	inSequence bool // sequence holds the previous packet's number
}

// streamHealth counts what the camera delivered, to tell network or camera
// faults from detection faults.
type streamHealth struct {
	Frames      int // usable
	Incomplete  int // a fragment was missing
	Corrupt     int // all fragments arrived but the JPEG data is damaged
	LostPackets int // gaps in the RTP sequence numbers
}

func (h streamHealth) String() string {
	return fmt.Sprintf("frames=%d incomplete=%d corrupt=%d lostPackets=%d", h.Frames, h.Incomplete, h.Corrupt, h.LostPackets)
}

// pacedReader pauses before a read when the previous one drained the socket,
// trading a few milliseconds of latency for far fewer wakeups.
type pacedReader struct {
	source io.Reader
	pause  time.Duration
	full   bool
}

func (p *pacedReader) Read(buf []byte) (int, error) {
	if p.pause > 0 && !p.full {
		time.Sleep(p.pause)
	}
	n, err := p.source.Read(buf)
	p.full = n == len(buf)
	return n, err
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
	paced := &pacedReader{source: conn}
	reader := bufio.NewReaderSize(paced, rtspReadBufferBytes)
	uri := fmt.Sprintf("rtsp://%s:%d%s", cfg.CameraHost, cfg.RTSPPort, streamPath)
	cseq := 1

	// Digest responses are bound to a method and URI, so keep the challenge and
	// sign each request instead of replaying the DESCRIBE authorization.
	var challenge textproto.MIMEHeader
	authorize := func(method, target string) string {
		if challenge == nil {
			return ""
		}
		return authHeader(challenge, method, target, cfg.User, cfg.Password)
	}
	request := func(method, target string, extra map[string]string) (int, textproto.MIMEHeader, string, error) {
		send := func() (int, textproto.MIMEHeader, string, error) {
			fields := map[string]string{}
			for key, value := range extra {
				fields[key] = value
			}
			return rtspRequest(conn, reader, &cseq, method, target, withAuth(fields, authorize(method, target)))
		}
		status, headers, body, err := send()
		if err != nil || status != 401 {
			return status, headers, body, err
		}
		challenge = headers
		if authorize(method, target) == "" {
			return status, headers, body, errors.New("RTSP authentication required")
		}
		return send()
	}

	status, headers, body, err := request("DESCRIBE", uri, map[string]string{"Accept": "application/sdp"})
	if err != nil {
		return fail(fmt.Errorf("describe failed: %w", err))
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

	status, headers, _, err = request("SETUP", setupURI, map[string]string{
		"Transport": "RTP/AVP/TCP;unicast;interleaved=0-1",
	})
	if err != nil {
		return fail(fmt.Errorf("setup failed: %w", err))
	}
	if status != 200 {
		return fail(fmt.Errorf("setup returned %d", status))
	}
	session, sessionTimeout := parseRTSPSession(headers.Get("Session"))
	if session == "" {
		return fail(errors.New("no RTSP session in setup response"))
	}

	playURL := contentBase
	if playURL == "" {
		playURL = uri
	}
	status, _, _, err = request("PLAY", playURL, map[string]string{
		"Session": session,
		"Range":   "npt=0.000-",
	})
	if err != nil {
		return fail(fmt.Errorf("play failed: %w", err))
	}
	if status != 200 {
		return fail(fmt.Errorf("play returned %d", status))
	}
	_ = conn.SetDeadline(time.Time{})

	return &rtspJPEGStream{
		conn: conn, reader: reader, paced: paced, frameValid: true, stopWatch: stopWatch,
		session: session, uri: playURL, cseq: cseq, authorize: authorize,
		keepalive: sessionTimeout / 2, lastSignal: time.Now(),
	}, nil
}

// parseRTSPSession splits "id;timeout=60" into the session ID and its timeout.
func parseRTSPSession(value string) (string, time.Duration) {
	id, params, _ := strings.Cut(value, ";")
	timeout := defaultRTSPSessionTimeout
	for _, param := range strings.Split(params, ";") {
		key, raw, _ := strings.Cut(strings.TrimSpace(param), "=")
		if !strings.EqualFold(key, "timeout") {
			continue
		}
		if seconds, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && seconds > 0 {
			timeout = time.Duration(seconds) * time.Second
		}
	}
	return strings.TrimSpace(id), timeout
}

// SetPause trades up to this much latency for fewer wakeups; zero disables it.
func (s *rtspJPEGStream) SetPause(pause time.Duration) { s.paced.pause = pause }

// sendKeepalive refreshes the RTSP session on long-lived streams. The reply is
// interleaved with RTP data and skipped by readInterleavedHeader.
func (s *rtspJPEGStream) sendKeepalive(now time.Time) error {
	if s.keepalive <= 0 || now.Sub(s.lastSignal) < s.keepalive {
		return nil
	}
	s.lastSignal = now
	message := fmt.Sprintf("OPTIONS %s RTSP/1.0\r\nCSeq: %d\r\nSession: %s\r\n", s.uri, s.cseq, s.session)
	s.cseq++
	if auth := s.authorize("OPTIONS", s.uri); auth != "" {
		message += "Authorization: " + auth + "\r\n"
	}
	_ = s.conn.SetWriteDeadline(now.Add(5 * time.Second))
	_, err := io.WriteString(s.conn, message+"\r\n")
	return err
}

func (s *rtspJPEGStream) Close() error {
	if s.stopWatch != nil {
		s.stopWatch()
	}
	return s.conn.Close()
}

// NextFrame reads RTP packets until a complete JPEG frame has been reassembled.
// The returned slice is reused by the next call; copy it to retain it.
func (s *rtspJPEGStream) NextFrame() ([]byte, error) {
	now := time.Now()
	if err := s.sendKeepalive(now); err != nil {
		return nil, fmt.Errorf("RTSP keepalive: %w", err)
	}
	_ = s.conn.SetReadDeadline(now.Add(12 * time.Second))
	for {
		channel, length, err := readInterleavedHeader(s.reader)
		if err != nil {
			return nil, fmt.Errorf("read RTP: %w", err)
		}
		// RTP/JPEG: 12-byte RTP header, 8-byte JPEG header, then JPEG bytes
		// at the fragment offset carried in JPEG header bytes 1..3.
		if channel != 0 || length < 20 {
			if _, err := s.reader.Discard(length); err != nil {
				return nil, fmt.Errorf("read RTP: %w", err)
			}
			continue
		}
		var header [20]byte
		if _, err := io.ReadFull(s.reader, header[:]); err != nil {
			return nil, fmt.Errorf("read RTP: %w", err)
		}
		sequence := binary.BigEndian.Uint16(header[2:4])
		if s.inSequence {
			// Counted only: fragment offsets already reveal damaged frames.
			// A huge gap is a restarted or unused counter, not loss.
			if gap := sequence - s.sequence - 1; gap < 1000 {
				s.health.LostPackets += int(gap)
			}
		}
		s.sequence, s.inSequence = sequence, true
		payload := length - len(header)
		marker := header[1]&0x80 != 0
		offset := int(header[13])<<16 | int(header[14])<<8 | int(header[15])
		if offset == 0 {
			s.frame = s.frame[:0]
			s.frameValid = true
		}
		if header[0]>>6 != 2 || offset != len(s.frame) || offset+payload > maxJPEGFrameBytes {
			if s.frameValid {
				s.health.Incomplete++
			}
			s.frameValid = false
		}
		if !s.frameValid {
			if _, err := s.reader.Discard(payload); err != nil {
				return nil, fmt.Errorf("read RTP: %w", err)
			}
			continue
		}
		s.frame = slices.Grow(s.frame, payload)[:offset+payload]
		if _, err := io.ReadFull(s.reader, s.frame[offset:]); err != nil {
			return nil, fmt.Errorf("read RTP: %w", err)
		}
		if !marker {
			continue
		}
		// The next frame must start at offset zero whether or not this one was usable.
		s.frameValid = false
		if intactJPEG(s.frame) {
			s.health.Frames++
			return s.frame, nil
		}
		s.health.Corrupt++
	}
}

// intactJPEG cheaply finds damage without decoding: the image must end with its
// end marker, and image data must not contain any other marker. Damage inside
// the compressed data can still go unnoticed.
func intactJPEG(frame []byte) bool {
	if len(frame) < 4 || frame[0] != 0xff || frame[1] != 0xd8 {
		return false
	}
	// Walk the header segments up to the start of the image data.
	i := 2
	for {
		if i+4 > len(frame) || frame[i] != 0xff {
			return false
		}
		marker := frame[i+1]
		if marker == 0xff { // padding
			i++
			continue
		}
		i += 2 + int(binary.BigEndian.Uint16(frame[i+2:]))
		if marker == 0xda {
			break
		}
	}
	for i < len(frame) {
		next := bytes.IndexByte(frame[i:], 0xff)
		if next < 0 || i+next+1 >= len(frame) {
			return false
		}
		i += next + 1
		switch marker := frame[i]; {
		case marker == 0xd9:
			return true
		case marker == 0xff: // padding; look at this byte again
		case marker == 0x00 || marker >= 0xd0 && marker <= 0xd7:
			i++
		default:
			return false
		}
	}
	return false
}

// readInterleavedHeader returns the channel and payload length of the next RTP
// packet, skipping RTSP responses (keepalive replies) interleaved with it.
func readInterleavedHeader(reader *bufio.Reader) (byte, int, error) {
	for {
		b, err := reader.ReadByte()
		if err != nil {
			return 0, 0, err
		}
		if b == '$' {
			var header [3]byte
			if _, err := io.ReadFull(reader, header[:]); err != nil {
				return 0, 0, err
			}
			return header[0], int(binary.BigEndian.Uint16(header[1:])), nil
		}
		if b != 'R' {
			return 0, 0, fmt.Errorf("unexpected RTSP interleaved marker 0x%02x", b)
		}
		if err := reader.UnreadByte(); err != nil {
			return 0, 0, err
		}
		if _, _, _, err := readRTSPResponse(reader); err != nil {
			return 0, 0, fmt.Errorf("read RTSP response: %w", err)
		}
	}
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
