// Package rptp implements the framing of Tieline's RPTP control protocol over TCP and UDP.
package rptp

import (
	"fmt"
	"io"
)

// DefaultPort is the TCP and UDP port a G3 codec listens on.
const DefaultPort = "5550"

// Packet types.
const (
	DataR byte = iota // data, must be acknowledged
	DataU             // data, unacknowledged
	Ack
	AckD // acknowledgement carrying reply data
	Nack
)

// SyncFrame is the frame number of the first reliable message on a connection.
const SyncFrame byte = 15

// LocalChannel addresses the codec we are connected to, not its remote peer.
const LocalChannel byte = 1

// Operation bits and command IDs found in the first payload byte.
const (
	OpGet  byte = 0x40
	OpExec byte = 0xC0

	CmdDeviceID        byte = 0
	CmdProtocolVersion byte = 1
	CmdHeartbeat       byte = 35
	CmdDML             byte = 37
)

// Message is one RPTP packet. Over TCP it is
// preceded by a zero byte and a length byte; over UDP it is a datagram.
type Message struct {
	Type    byte
	Frame   byte
	Channel byte
	Payload []byte
}

// Write sends m as a single TCP write.
func Write(w io.Writer, m Message) error {
	if len(m.Payload) > 253 {
		return fmt.Errorf("rptp: payload too long: %d bytes", len(m.Payload))
	}
	_, err := w.Write(append([]byte{0, byte(len(m.Payload) + 2)}, m.bytes()...))
	return err
}

func (m Message) bytes() []byte {
	return append([]byte{m.Type<<4 | m.Frame&0x0F, m.Channel}, m.Payload...)
}

func parse(b []byte) Message {
	return Message{Type: b[0] >> 4, Frame: b[0] & 0x0F, Channel: b[1], Payload: b[2:]}
}

// WriteDatagram sends m over UDP.
func WriteDatagram(w io.Writer, m Message) error {
	if len(m.Payload) > 253 {
		return fmt.Errorf("rptp: payload too long: %d bytes", len(m.Payload))
	}
	_, err := w.Write(m.bytes())
	return err
}

// ReadDatagram reads one message over UDP, skipping datagrams too short to be one.
func ReadDatagram(r io.Reader) (Message, error) {
	b := make([]byte, 2048)
	for {
		n, err := r.Read(b)
		if err != nil {
			return Message{}, err
		}
		if n >= 2 {
			return parse(b[:n]), nil
		}
	}
}

// Read reads one complete message.
func Read(r io.Reader) (Message, error) {
	var h [2]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return Message{}, err
	}
	if h[0] != 0 || h[1] < 2 {
		return Message{}, fmt.Errorf("rptp: bad frame header % x", h)
	}
	b := make([]byte, h[1])
	if _, err := io.ReadFull(r, b); err != nil {
		return Message{}, err
	}
	return parse(b), nil
}
