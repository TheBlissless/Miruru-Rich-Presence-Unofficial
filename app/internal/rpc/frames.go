package rpc

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
)

// Discord IPC opcodes (local RPC over \\.\pipe\discord-ipc-N).
const (
	OpHandshake uint32 = 0
	OpFrame     uint32 = 1
	OpClose     uint32 = 2
	OpPing      uint32 = 3
	OpPong      uint32 = 4
)

// maxFrameSize is a safety limit on incoming frames (matches the reference
// bridge implementations).
const maxFrameSize = 5 << 20

type frame struct {
	Op      uint32
	Payload []byte
}

// encodeFrame builds a Discord IPC frame: 4-byte little-endian opcode,
// 4-byte little-endian payload length, then the JSON payload.
func encodeFrame(op uint32, payload any) ([]byte, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 8+len(data))
	binary.LittleEndian.PutUint32(buf[0:4], op)
	binary.LittleEndian.PutUint32(buf[4:8], uint32(len(data)))
	copy(buf[8:], data)
	return buf, nil
}

// readFrame reads a single Discord IPC frame.
func readFrame(r io.Reader) (*frame, error) {
	var header [8]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	op := binary.LittleEndian.Uint32(header[0:4])
	length := binary.LittleEndian.Uint32(header[4:8])
	if length > maxFrameSize {
		return nil, fmt.Errorf("discord ipc: frame too large (%d bytes)", length)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return &frame{Op: op, Payload: payload}, nil
}
