package connection

import (
	"bufio"
	"bytes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/flynn/noise"
	"github.com/mycontroller-org/esphome_api/pkg/api"
	types "github.com/mycontroller-org/esphome_api/pkg/types"
	"golang.org/x/crypto/chacha20poly1305"
	"google.golang.org/protobuf/proto"
)

func TestEncryptedConcurrentWritesKeepNonceOrder(t *testing.T) {
	client, peer := net.Pipe()
	defer client.Close()
	defer peer.Close()
	key := make([]byte, 32)
	c, err := NewEncryptedConnection(client, time.Second, base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- noisePeer(peer, key, 40, false, false) }()
	if err := c.Handshake(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- c.Write(&api.PingRequest{}) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestHandshakePreservesPipelinedApplicationFrame(t *testing.T) {
	client, peer := net.Pipe()
	defer client.Close()
	defer peer.Close()
	key := make([]byte, 32)
	c, err := NewEncryptedConnection(client, time.Second, base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- noisePeer(peer, key, 0, true, false) }()
	if err := c.Handshake(); err != nil {
		t.Fatal(err)
	}
	message, err := c.Read(bufio.NewReader(client))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := message.(*api.PingResponse); !ok {
		t.Fatalf("unexpected message %T", message)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestHandshakeRejectsUnknownProtocol(t *testing.T) {
	client, peer := net.Pipe()
	defer client.Close()
	defer peer.Close()
	c, err := NewEncryptedConnection(client, time.Second, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, _ = io.ReadFull(peer, make([]byte, 3))
		_, _ = peer.Write([]byte{1, 0, 1, 2})
	}()
	if err := c.Handshake(); !errors.Is(err, ErrHandshakeFailed) {
		t.Fatalf("got %v", err)
	}
}

// noisePeer independently implements the responder side of the Noise NNpsk0 exchange.
func noisePeer(conn net.Conn, key []byte, count int, pipeline bool, unknownFirst bool) error {
	readFrame := func() ([]byte, error) {
		var header [3]byte
		if _, err := io.ReadFull(conn, header[:]); err != nil {
			return nil, err
		}
		if header[0] != 1 {
			return nil, fmt.Errorf("unexpected preamble %d", header[0])
		}
		body := make([]byte, binary.BigEndian.Uint16(header[1:]))
		_, err := io.ReadFull(conn, body)
		return body, err
	}
	writeFrame := func(body []byte) error {
		frame := []byte{1, byte(len(body) >> 8), byte(len(body))}
		_, err := conn.Write(append(frame, body...))
		return err
	}
	if _, err := readFrame(); err != nil {
		return err
	}
	if err := writeFrame([]byte{1}); err != nil {
		return err
	}
	state, err := noise.NewHandshakeState(noise.Config{Pattern: noise.HandshakeNN, CipherSuite: noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256), Prologue: []byte("NoiseAPIInit\x00\x00"), PresharedKey: key, PresharedKeyPlacement: 0})
	if err != nil {
		return err
	}
	message, err := readFrame()
	if err != nil {
		return err
	}
	if len(message) == 0 || message[0] != 0 {
		return fmt.Errorf("invalid handshake")
	}
	if _, _, _, err = state.ReadMessage(nil, message[1:]); err != nil {
		return err
	}
	response, decrypt, encrypt, err := state.WriteMessage(nil, nil)
	if err != nil {
		return err
	}
	handshake := append([]byte{0}, response...)
	if pipeline {
		plain := []byte{0, byte(api.PingResponseTypeID), 0, 0}
		ciphertext, err := encrypt.Encrypt(nil, nil, plain)
		if err != nil {
			return err
		}
		combined := append([]byte{1, byte(len(handshake) >> 8), byte(len(handshake))}, handshake...)
		combined = append(combined, 1, byte(len(ciphertext)>>8), byte(len(ciphertext)))
		combined = append(combined, ciphertext...)
		if _, err := conn.Write(combined); err != nil {
			return err
		}
	} else if err = writeFrame(handshake); err != nil {
		return err
	}
	if unknownFirst {
		// Header: unknown type 0xffff, zero payload.
		plain := []byte{0xff, 0xff, 0, 0}
		ciphertext, err := encrypt.Encrypt(nil, nil, plain)
		if err != nil {
			return err
		}
		return writeFrame(ciphertext)
	}
	for i := 0; i < count; i++ {
		frame, err := readFrame()
		if err != nil {
			return err
		}
		plain, err := decrypt.Decrypt(nil, nil, frame)
		if err != nil {
			return err
		}
		decoded, err := decodeEncryptedMessage(plain)
		if err != nil {
			return err
		}
		if _, ok := decoded.(*api.PingRequest); !ok {
			return fmt.Errorf("unexpected message %T", decoded)
		}
	}
	return nil
}

func TestDecodeEncryptedMessageValidatesHeaderAndLength(t *testing.T) {
	for _, payload := range [][]byte{nil, {0}, {0, 1, 0}, {0, 1, 0, 1}} {
		if _, err := decodeEncryptedMessage(payload); err == nil {
			t.Fatalf("accepted malformed payload %v", payload)
		}
	}
	want := &api.HelloResponse{Name: "fixture"}
	body, err := proto.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	payload := append([]byte{0, byte(api.HelloResponseTypeID), 0, byte(len(body))}, body...)
	got, err := decodeEncryptedMessage(payload)
	if err != nil || !proto.Equal(got, want) {
		t.Fatalf("valid message: got %v, error %v", got, err)
	}
}

func FuzzDecodeEncryptedMessage(f *testing.F) {
	f.Add([]byte{0, 1, 0, 0})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, frame []byte) {
		_, _ = decodeEncryptedMessage(frame)
	})
}

// independentNoiseSymmetric implements the symmetric state operations required
// by the ESPHome Noise NNpsk0 transcript using only standard primitives.
type independentNoiseSymmetric struct {
	ck     []byte
	h      []byte
	aead   cipher.AEAD
	nonce  uint64
	hasKey bool
}

func independentNoiseHKDF(ck, ikm []byte, outputs int) [][]byte {
	mac := func(key []byte, parts ...[]byte) []byte {
		h := hmac.New(sha256.New, key)
		for _, part := range parts {
			h.Write(part)
		}
		return h.Sum(nil)
	}
	tempKey := mac(ck, ikm)
	out1 := mac(tempKey, []byte{0x01})
	if outputs == 1 {
		return [][]byte{out1}
	}
	out2 := mac(tempKey, out1, []byte{0x02})
	if outputs == 2 {
		return [][]byte{out1, out2}
	}
	out3 := mac(tempKey, out2, []byte{0x03})
	return [][]byte{out1, out2, out3}
}

func newIndependentNoiseSymmetric(psk []byte) (*independentNoiseSymmetric, error) {
	initial := sha256.Sum256([]byte("Noise_NNpsk0_25519_ChaChaPoly_SHA256"))
	ck := append([]byte(nil), initial[:]...)
	prologue := sha256.Sum256(append(initial[:], []byte("NoiseAPIInit\x00\x00")...))
	s := &independentNoiseSymmetric{ck: ck, h: append([]byte(nil), prologue[:]...)}
	s.mixKeyAndHash(psk)
	return s, nil
}

func (s *independentNoiseSymmetric) mixHash(data []byte) {
	hash := sha256.New()
	hash.Write(s.h)
	hash.Write(data)
	s.h = hash.Sum(nil)
}

func (s *independentNoiseSymmetric) mixKey(ikm []byte) error {
	out := independentNoiseHKDF(s.ck, ikm, 2)
	s.ck = out[0]
	aead, err := chacha20poly1305.New(out[1])
	if err != nil {
		return err
	}
	s.aead = aead
	s.nonce = 0
	s.hasKey = true
	return nil
}

func (s *independentNoiseSymmetric) mixKeyAndHash(data []byte) {
	out := independentNoiseHKDF(s.ck, data, 3)
	s.ck = out[0]
	s.mixHash(out[1])
	aead, err := chacha20poly1305.New(out[2])
	if err != nil {
		panic(err)
	}
	s.aead = aead
	s.nonce = 0
	s.hasKey = true
}

func independentNoiseNonce(n uint64) []byte {
	var nonce [12]byte
	binary.LittleEndian.PutUint64(nonce[4:], n)
	return nonce[:]
}

func (s *independentNoiseSymmetric) encryptAndHash(plaintext []byte) ([]byte, error) {
	if !s.hasKey {
		s.mixHash(plaintext)
		return append([]byte(nil), plaintext...), nil
	}
	ciphertext := s.aead.Seal(nil, independentNoiseNonce(s.nonce), plaintext, s.h)
	s.nonce++
	s.mixHash(ciphertext)
	return ciphertext, nil
}

func (s *independentNoiseSymmetric) decryptAndHash(data []byte) ([]byte, error) {
	if !s.hasKey {
		s.mixHash(data)
		return append([]byte(nil), data...), nil
	}
	plaintext, err := s.aead.Open(nil, independentNoiseNonce(s.nonce), data, s.h)
	if err != nil {
		return nil, err
	}
	s.nonce++
	s.mixHash(data)
	return plaintext, nil
}

type independentNoiseSession struct {
	send      cipher.AEAD
	recv      cipher.AEAD
	sendNonce uint64
	recvNonce uint64
}

func independentNoiseReadFrame(conn net.Conn) ([]byte, error) {
	var header [3]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return nil, err
	}
	if header[0] != 0x01 {
		return nil, ErrInvalidEncryptionPreamble
	}
	body := make([]byte, binary.BigEndian.Uint16(header[1:]))
	_, err := io.ReadFull(conn, body)
	return body, err
}

func independentNoiseWriteRawFrame(conn net.Conn, body []byte) error {
	if len(body) > 65535 {
		return errors.New("frame too large")
	}
	frame := append([]byte{0x01, byte(len(body) >> 8), byte(len(body))}, body...)
	_, err := conn.Write(frame)
	return err
}

// independentNoiseResponder performs the responder side of Noise NNpsk0 directly
// from stdlib X25519/SHA-256/HMAC plus ChaCha20-Poly1305, independently of
// github.com/flynn/noise.
func independentNoiseResponder(conn net.Conn, key []byte) (*independentNoiseSession, error) {
	if _, err := independentNoiseReadFrame(conn); err != nil {
		return nil, err
	}
	if err := independentNoiseWriteRawFrame(conn, []byte{0x01}); err != nil {
		return nil, err
	}
	frame, err := independentNoiseReadFrame(conn)
	if err != nil {
		return nil, err
	}
	if len(frame) < 1 || frame[0] != 0x00 {
		return nil, errors.New("invalid handshake selector")
	}
	message := frame[1:]
	if len(message) < 32+encryptedTagSize {
		return nil, errors.New("short handshake message")
	}
	sym, err := newIndependentNoiseSymmetric(key)
	if err != nil {
		return nil, err
	}
	peerEphemeral := append([]byte(nil), message[:32]...)
	sym.mixHash(peerEphemeral)
	if err := sym.mixKey(peerEphemeral); err != nil {
		return nil, err
	}
	payload, err := sym.decryptAndHash(message[32:])
	if err != nil {
		return nil, err
	}
	if len(payload) != 0 {
		return nil, errors.New("unexpected handshake payload")
	}

	ephemeral, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	ephemeralPublic := ephemeral.PublicKey().Bytes()
	sym.mixHash(ephemeralPublic)
	if err := sym.mixKey(ephemeralPublic); err != nil {
		return nil, err
	}
	peerKey, err := ecdh.X25519().NewPublicKey(peerEphemeral)
	if err != nil {
		return nil, err
	}
	shared, err := ephemeral.ECDH(peerKey)
	if err != nil {
		return nil, err
	}
	if err := sym.mixKey(shared); err != nil {
		return nil, err
	}
	tag, err := sym.encryptAndHash(nil)
	if err != nil {
		return nil, err
	}
	response := append([]byte{0x00}, ephemeralPublic...)
	response = append(response, tag...)
	if err := independentNoiseWriteRawFrame(conn, response); err != nil {
		return nil, err
	}

	keys := independentNoiseHKDF(sym.ck, nil, 2)
	decrypt, err := chacha20poly1305.New(keys[0])
	if err != nil {
		return nil, err
	}
	encrypt, err := chacha20poly1305.New(keys[1])
	if err != nil {
		return nil, err
	}
	return &independentNoiseSession{send: encrypt, recv: decrypt}, nil
}

func (s *independentNoiseSession) frame(plaintext []byte) ([]byte, error) {
	ciphertext := s.send.Seal(nil, independentNoiseNonce(s.sendNonce), plaintext, nil)
	s.sendNonce++
	outer := append([]byte{0x01, byte(len(ciphertext) >> 8), byte(len(ciphertext))}, ciphertext...)
	return outer, nil
}

func (s *independentNoiseSession) read(conn net.Conn) ([]byte, error) {
	frame, err := independentNoiseReadFrame(conn)
	if err != nil {
		return nil, err
	}
	plaintext, err := s.recv.Open(nil, independentNoiseNonce(s.recvNonce), frame, nil)
	if err != nil {
		return nil, err
	}
	s.recvNonce++
	return plaintext, nil
}

func independentHandshakePair(t *testing.T, key []byte) (*EncryptedConnection, net.Conn, *independentNoiseSession) {
	t.Helper()
	clientConn, peerConn := net.Pipe()
	wrapped, err := NewEncryptedConnection(clientConn, time.Second, base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	conn := wrapped.(*EncryptedConnection)
	sessionCh := make(chan *independentNoiseSession, 1)
	errCh := make(chan error, 1)
	go func() {
		session, err := independentNoiseResponder(peerConn, key)
		if err != nil {
			errCh <- err
			return
		}
		sessionCh <- session
	}()
	if err := conn.Handshake(); err != nil {
		t.Fatalf("handshake: %v", err)
	}
	var session *independentNoiseSession
	select {
	case err := <-errCh:
		t.Fatalf("independent responder: %v", err)
	case session = <-sessionCh:
	}
	t.Cleanup(func() {
		_ = peerConn.Close()
		_ = clientConn.Close()
	})
	return conn, peerConn, session
}

func TestHandshakeWithIndependentNoiseResponder(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	client, peer := net.Pipe()
	wrapped, err := NewEncryptedConnection(client, 2*time.Second, base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	conn := wrapped.(*EncryptedConnection)
	peerResult := make(chan error, 1)
	go func() {
		session, err := independentNoiseResponder(peer, key)
		if err != nil {
			peerResult <- err
			return
		}
		plain, err := session.read(peer)
		if err != nil {
			peerResult <- err
			return
		}
		if len(plain) < 4 || binary.BigEndian.Uint16(plain[0:2]) != uint16(api.PingRequestTypeID) {
			peerResult <- fmt.Errorf("unexpected client frame %x", plain)
			return
		}
		body, err := proto.Marshal(&api.PingResponse{})
		if err != nil {
			peerResult <- err
			return
		}
		response := []byte{0, 0, 0, 0}
		binary.BigEndian.PutUint16(response[0:2], uint16(api.PingResponseTypeID))
		binary.BigEndian.PutUint16(response[2:4], uint16(len(body)))
		response = append(response, body...)
		frame, err := session.frame(response)
		if err != nil {
			peerResult <- err
			return
		}
		_, err = peer.Write(frame)
		peerResult <- err
	}()
	if err := conn.Handshake(); err != nil {
		t.Fatalf("handshake: %v", err)
	}
	if err := conn.Write(&api.PingRequest{}); err != nil {
		t.Fatal(err)
	}
	reply, err := conn.Read(bufio.NewReader(client))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reply.(*api.PingResponse); !ok {
		t.Fatalf("unexpected reply %T", reply)
	}
	if err := <-peerResult; err != nil {
		t.Fatalf("independent peer: %v", err)
	}
}

func TestEncryptedReadRejectsMalformedFrames(t *testing.T) {
	key := make([]byte, 32)
	cases := []struct {
		name string
		raw  func(*independentNoiseSession) []byte
		want error
	}{
		{"wrong preamble", func(*independentNoiseSession) []byte { return []byte{0x00, 0, 0} }, ErrInvalidEncryptionPreamble},
		{"empty frame", func(*independentNoiseSession) []byte { return []byte{0x01, 0, 0} }, ErrInvalidEncryptedFrame},
		{"short auth tag", func(*independentNoiseSession) []byte { return []byte{0x01, 0, 4, 1, 2, 3, 4} }, ErrInvalidEncryptedFrame},
		{"truncated body", func(*independentNoiseSession) []byte { return []byte{0x01, 0, 32, 1, 2} }, io.ErrUnexpectedEOF},
		{"tampered ciphertext", func(s *independentNoiseSession) []byte {
			frame, _ := s.frame([]byte{0, 1, 0, 0})
			frame[len(frame)-1] ^= 0xff
			return frame
		}, ErrInvalidEncryptedFrame},
		{"decrypted length mismatch", func(s *independentNoiseSession) []byte {
			frame, _ := s.frame([]byte{0, 1, 0, 1})
			return frame
		}, ErrInvalidEncryptedFrame},
		{"decrypted header incomplete", func(s *independentNoiseSession) []byte {
			frame, _ := s.frame([]byte{0})
			return frame
		}, ErrInvalidEncryptedFrame},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conn, _, session := independentHandshakePair(t, key)
			raw := tc.raw(session)
			_, err := conn.Read(bufio.NewReader(bytes.NewReader(raw)))
			if err == nil {
				t.Fatal("malformed frame accepted")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if errors.Is(err, types.ErrUnknownMessageType) {
				t.Fatalf("malformed frame treated as skippable: %v", err)
			}
		})
	}
}

func TestDecodeEncryptedMessageUnknownTypeIsSkippable(t *testing.T) {
	// Header: big-endian type ID 0xffff and payload size 0.
	payload := []byte{0xff, 0xff, 0, 0}
	if _, err := decodeEncryptedMessage(payload); !errors.Is(err, types.ErrUnknownMessageType) {
		t.Fatalf("unknown message type was not reported as skippable: %v", err)
	}
}

func TestDecodeEncryptedMessageTruncatedUnknownIsFatal(t *testing.T) {
	// Header declares one payload byte; none follows.
	payload := []byte{0xff, 0xff, 0, 1}
	if _, err := decodeEncryptedMessage(payload); err == nil || errors.Is(err, types.ErrUnknownMessageType) {
		t.Fatalf("truncated unknown frame was treated as skippable: %v", err)
	}
}

func TestEncryptedReadUnknownMessageTypeIsSkippable(t *testing.T) {
	client, peer := net.Pipe()
	defer client.Close()
	defer peer.Close()
	key := make([]byte, 32)
	c, err := NewEncryptedConnection(client, time.Second, base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- noisePeer(peer, key, 0, false, true) }()
	if err := c.Handshake(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(bufio.NewReader(client)); !errors.Is(err, types.ErrUnknownMessageType) {
		t.Fatalf("unknown message type was not reported as skippable: %v", err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}
