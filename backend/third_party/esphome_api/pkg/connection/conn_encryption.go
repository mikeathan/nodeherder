package connection

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/flynn/noise"
	"github.com/mycontroller-org/esphome_api/pkg/api"
	types "github.com/mycontroller-org/esphome_api/pkg/types"
	"google.golang.org/protobuf/proto"
)

var (
	ErrHandshakeFailed           = errors.New("esphome_api: handshake failed")
	ErrHandshakeNotDone          = errors.New("esphome_api: handshake not done")
	ErrInvalidEncryptionPreamble = errors.New("esphome_api: invalid preamble. encrypted message should starts with 0x01")
	// ErrInvalidEncryptedFrame marks an empty, short, truncated or malformed
	// encrypted frame; every such frame fails closed rather than being skipped.
	ErrInvalidEncryptedFrame = errors.New("esphome_api: invalid encrypted frame")
)

// encryptedTagSize is the ChaCha20-Poly1305 authentication tag overhead.
const encryptedTagSize = 16

// encryption is based on noise protocol
// reference: https://noiseprotocol.org
type EncryptedConnection struct {
	conn                 net.Conn
	CommunicationTimeout time.Duration
	encryptionKey        []byte
	handshakeState       *noise.HandshakeState
	isHandshakeSucceed   bool
	encryption           *noise.CipherState
	decryption           *noise.CipherState
	writeMutex           sync.Mutex
	readMutex            sync.Mutex
}

func NewEncryptedConnection(conn net.Conn, communicationTimeout time.Duration, encryptionKey string) (ApiConnection, error) {
	// decode base64 key
	_psk, err := base64.StdEncoding.DecodeString(encryptionKey)
	if err != nil {
		return nil, err
	}

	if len(_psk) != 32 {
		return nil, fmt.Errorf("esphome_api: encryption key size should be 32 bytes. received:%d", len(_psk))
	}

	ec := &EncryptedConnection{
		conn:                 conn,
		CommunicationTimeout: communicationTimeout,
		encryptionKey:        _psk,
		isHandshakeSucceed:   false,
	}
	return ec, nil
}

// handshake implemented based on python implementation
// reference: https://github.com/esphome/aioesphomeapi/blob/main/aioesphomeapi/_frame_helper.py#L250
func (ec *EncryptedConnection) Handshake() error {
	if err := ec.conn.SetReadDeadline(time.Now().Add(ec.CommunicationTimeout)); err != nil {
		return err
	}
	defer ec.conn.SetReadDeadline(time.Time{})
	// send empty message
	err := ec.writeToTransport(nil)
	if err != nil {
		return err
	}
	// wait for a response
	serverHello, err := ec.readHandshakeFrame()
	if err != nil {
		return err
	}
	if len(serverHello) == 0 || serverHello[0] != 1 {
		return fmt.Errorf("%w: unsupported server hello", ErrHandshakeFailed)
	}

	// create handshake state
	_hs, err := noise.NewHandshakeState(
		noise.Config{
			Pattern:               noise.HandshakeNN,
			CipherSuite:           noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256),
			Initiator:             true,
			Prologue:              []byte("NoiseAPIInit" + "\x00\x00"),
			PresharedKey:          ec.encryptionKey,
			PresharedKeyPlacement: 0,
		},
	)
	if err != nil {
		return err
	}
	ec.handshakeState = _hs

	// create handshake message
	handshakeMessage, _, _, err := ec.handshakeState.WriteMessage(nil, nil)
	if err != nil {
		return err
	}

	// append 0x00 in front of handshake message
	handshakeMessage = append([]byte{0x00}, handshakeMessage...)

	// send handshake message to the transport
	err = ec.writeToTransport(handshakeMessage)
	if err != nil {
		return err
	}

	response, err := ec.readHandshakeFrame()
	if err != nil {
		return err
	}
	if len(response) == 0 || response[0] != 0 {
		return fmt.Errorf("%w: server rejected handshake", ErrHandshakeFailed)
	}
	_, encryption, decryption, err := ec.handshakeState.ReadMessage(nil, response[1:])
	if err != nil {
		return fmt.Errorf("%w: %v", ErrHandshakeFailed, err)
	}
	ec.encryption = encryption
	ec.decryption = decryption
	ec.isHandshakeSucceed = true
	return nil
}

// Handshake reads exactly one frame directly from the socket: a temporary buffered
// reader could consume and discard bytes belonging to the first application frame.
func (ec *EncryptedConnection) readHandshakeFrame() ([]byte, error) {
	var header [3]byte
	if _, err := io.ReadFull(ec.conn, header[:]); err != nil {
		return nil, err
	}
	if header[0] != 1 {
		return nil, ErrInvalidEncryptionPreamble
	}
	body := make([]byte, binary.BigEndian.Uint16(header[1:]))
	_, err := io.ReadFull(ec.conn, body)
	return body, err
}

func (ec *EncryptedConnection) writeToTransport(data []byte) error {
	ec.writeMutex.Lock()
	defer ec.writeMutex.Unlock()
	return ec.writeFrame(data)
}

// writeFrame requires writeMutex, so cipher nonces and frames remain in the same order.
func (ec *EncryptedConnection) writeFrame(data []byte) error {
	if data == nil {
		data = []byte{}
	}
	if len(data) > 65535 {
		return errors.New("esphome_api: encrypted frame exceeds size limit")
	}

	// preamble + data length (2 bytes fixed)
	header := make([]byte, 3)

	// preamble
	header[0] = 0x01

	// message length
	header[1] = byte(len(data) >> 8 & 0xff)
	header[2] = byte(len(data) & 0xff)

	// append header + data
	packed := append(header, data...)

	err := ec.conn.SetWriteDeadline(time.Now().Add(ec.CommunicationTimeout))
	if err != nil {
		return err
	}
	n, err := ec.conn.Write(packed)
	if err == nil && n != len(packed) {
		return io.ErrShortWrite
	}
	return err
}

func (ec *EncryptedConnection) Write(message proto.Message) error {
	messageBytes, err := proto.Marshal(message)
	if err != nil {
		return err
	}
	// Four header bytes and the Noise authentication tag must fit in the frame.
	if len(messageBytes) > 65535-4-16 {
		return errors.New("esphome_api: encrypted message exceeds size limit")
	}

	// type id (2 bytes) + message length (2 bytes)
	header := make([]byte, 4)

	typeID := api.TypeID(message)
	header[0] = byte(typeID >> 8 & 0xff)
	header[1] = byte(typeID & 0xff)

	header[2] = byte(len(messageBytes) >> 8 & 0xff)
	header[3] = byte(len(messageBytes) & 0xff)

	packed := append(header, messageBytes...)

	// Encryption advances a nonce; serialize it together with the socket write.
	ec.writeMutex.Lock()
	defer ec.writeMutex.Unlock()
	encryptedData, err := ec.encrypt(packed)
	if err != nil {
		return err
	}
	return ec.writeFrame(encryptedData)
}

func (ec *EncryptedConnection) Read(reader *bufio.Reader) (proto.Message, error) {
	// set read lock
	ec.readMutex.Lock()
	defer ec.readMutex.Unlock()

	header := make([]byte, 3) // limit to 3 bytes of header
	_, err := io.ReadFull(reader, header)
	if err != nil {
		return nil, err
	}

	preamble := header[0]
	if preamble != 0x01 {
		return nil, ErrInvalidEncryptionPreamble
	}

	encryptedMessageSize := binary.BigEndian.Uint16(header[1:3])
	if encryptedMessageSize == 0 {
		return nil, fmt.Errorf("%w: empty frame", ErrInvalidEncryptedFrame)
	}
	if int(encryptedMessageSize) < encryptedTagSize {
		return nil, fmt.Errorf("%w: encrypted payload too short", ErrInvalidEncryptedFrame)
	}

	// get encrypted message bytes
	encryptedMessageBytes := make([]byte, encryptedMessageSize)
	_, err = io.ReadFull(reader, encryptedMessageBytes)
	if err != nil {
		return nil, err
	}

	// decrypt the message
	decryptedMessageBytes, err := ec.decrypt(encryptedMessageBytes)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidEncryptedFrame, err)
	}
	return decodeEncryptedMessage(decryptedMessageBytes)
}

// decodeEncryptedMessage validates the authenticated frame header before inspecting its fields.
func decodeEncryptedMessage(decryptedMessageBytes []byte) (proto.Message, error) {
	if len(decryptedMessageBytes) < 4 {
		return nil, fmt.Errorf("%w: encrypted message header is incomplete", ErrInvalidEncryptedFrame)
	}
	messageTypeID := uint64(binary.BigEndian.Uint16(decryptedMessageBytes[0:2]))
	messageSize := int(binary.BigEndian.Uint16(decryptedMessageBytes[2:4]))

	messageBytes := decryptedMessageBytes[4:]

	if len(messageBytes) != messageSize {
		return nil, fmt.Errorf("%w: message length mismatched. expected:%d, actual:%d", ErrInvalidEncryptedFrame, messageSize, len(messageBytes))
	}

	message := api.NewMessageByTypeID(messageTypeID)
	if message == nil {
		return nil, fmt.Errorf("%w: %#x", types.ErrUnknownMessageType, messageTypeID)
	}

	err := proto.Unmarshal(messageBytes, message)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidEncryptedFrame, err)
	}

	return message, nil
}

func (ec *EncryptedConnection) encrypt(data []byte) ([]byte, error) {
	if ec.isHandshakeSucceed {
		return ec.encryption.Encrypt(nil, nil, data)
	}
	return nil, ErrHandshakeNotDone
}

func (ec *EncryptedConnection) decrypt(data []byte) ([]byte, error) {
	if ec.isHandshakeSucceed {
		return ec.decryption.Decrypt(nil, nil, data)
	}
	return nil, ErrHandshakeNotDone
}
