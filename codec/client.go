// Package codec monitors and operates a Tieline G3 codec. Unless control is
// enabled, it originates only queries, hellos and acknowledgements.
package codec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"syscall"
	"time"

	"tieline-commander/rptp"
)

var (
	reqDeviceID = []byte{rptp.OpGet | rptp.CmdDeviceID}
	reqVersion  = []byte{rptp.OpGet | rptp.CmdProtocolVersion}
	reqHello    = []byte{rptp.OpExec | rptp.CmdDML, 0, 0, 0}
)

const (
	helloInterval = 2 * time.Second
	ackTimeout    = 2 * time.Second
	maxTries      = 3
	maxEvents     = 100

	wsaConnRefused = syscall.Errno(10061)
)

// Status is the connection state.
type Status string

const (
	Disconnected Status = "disconnected"
	Connecting   Status = "connecting"
	Connected    Status = "connected"
	Retrying     Status = "retrying"
)

// Event is a codec message that isn't part of the normal panel display.
type Event struct {
	Time string `json:"time"`
	Text string `json:"text"`
}

// Snapshot is everything the UI shows.
type Snapshot struct {
	Status   Status  `json:"status"`
	Error    string  `json:"error"`
	Control  bool    `json:"control"` // key presses allowed
	DeviceID string  `json:"deviceId"`
	Version  int     `json:"version"`
	Panel    Panel   `json:"panel"`
	Events   []Event `json:"events"`
}

// Client monitors one codec.
type Client struct {
	addr       string // host:port
	retryDelay time.Duration
	keys       chan [][]byte

	mu    sync.Mutex
	snap  Snapshot
	dirty bool
}

// New returns a client for the codec at addr (host:port).
func New(addr string) *Client {
	return &Client{addr: addr, retryDelay: 5 * time.Second, keys: make(chan [][]byte, 8),
		snap: Snapshot{Status: Disconnected, Panel: newPanel()}}
}

func (c *Client) update(f func(*Snapshot)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(&c.snap)
	c.dirty = true
}

// Changed returns the current state, and whether it changed since the last call.
func (c *Client) Changed() (Snapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := c.dirty
	c.dirty = false
	s := c.snap
	s.Events = slices.Clone(s.Events)
	return s, d
}

// SetControl allows or forbids key presses. Losing the connection forbids them again.
func (c *Client) SetControl(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if on && c.snap.Status != Connected {
		return errors.New("not connected")
	}
	c.snap.Control = on
	c.dirty = true
	return nil
}

// Press presses and releases a front-panel key.
func (c *Client) Press(key string) error {
	msgs, ok := keyMessages(key)
	if !ok {
		return fmt.Errorf("unknown key %q", key)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enqueue(msgs)
}

// enqueue queues a command's messages if control is enabled. c.mu must be held.
func (c *Client) enqueue(msgs [][]byte) error {
	if !c.snap.Control || c.snap.Status != Connected {
		return errors.New("control is not enabled")
	}
	select {
	case c.keys <- msgs:
		return nil
	default:
		return errors.New("codec is busy; command ignored")
	}
}

// Run monitors the codec, reconnecting after failures, until ctx is cancelled.
func (c *Client) Run(ctx context.Context) {
	defer c.update(func(s *Snapshot) { s.Status, s.Control = Disconnected, false })
	c.update(func(s *Snapshot) { s.Status = Connecting })
	for {
		err := c.session(ctx)
		if ctx.Err() != nil {
			return
		}
		c.update(func(s *Snapshot) {
			s.Status, s.Error, s.Control = Retrying, err.Error(), false
			s.addEvent("connection: " + err.Error())
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(c.retryDelay):
		}
	}
}

func (c *Client) session(parent context.Context) error {
	d := net.Dialer{Timeout: 5 * time.Second}
	conn, err := d.DialContext(parent, "tcp", c.addr)
	if errors.Is(err, wsaConnRefused) {
		// The codec accepts one controller at a time.
		return errors.New("codec refused the connection; another controller may be connected to it")
	}
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer func() {
		if stop() {
			conn.Close()
		}
	}()

	// Commands given before the last connection dropped must not reach this one.
	// No more can arrive, as enqueue fails until the status is Connected.
	for len(c.keys) > 0 {
		<-c.keys
	}
	c.update(func(s *Snapshot) {
		s.Panel = newPanel() // never show a previous session's panel as live
		s.DeviceID, s.Version = "", 0
	})

	msgs := make(chan rptp.Message)
	readErr := make(chan error, 1)
	go func() {
		for {
			m, err := rptp.Read(conn)
			if err != nil {
				readErr <- err
				return
			}
			select {
			case msgs <- m:
			case <-ctx.Done():
				return
			}
		}
	}()

	send := func(m rptp.Message) error {
		conn.SetWriteDeadline(time.Now().Add(ackTimeout))
		return rptp.Write(conn, m)
	}

	// The protocol allows one unacknowledged message at a time.
	queue := [][]byte{reqDeviceID, reqVersion, reqHello}
	frame, nextFrame := rptp.SyncFrame, byte(0)
	var tries int
	var sentAt, lastHello time.Time
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		// Take the next command only when idle, so they stay in order.
		var keys chan [][]byte
		if len(queue) == 0 {
			keys = c.keys
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msgs := <-keys:
			queue = append(queue, msgs...)
		case err := <-readErr:
			return fmt.Errorf("connection lost: %w", err)
		case m := <-msgs:
			switch m.Type {
			case rptp.DataR, rptp.DataU:
				if m.Type == rptp.DataR {
					if err := send(rptp.Message{Type: rptp.Ack, Frame: m.Frame, Channel: m.Channel}); err != nil {
						return err
					}
				}
				c.handle(m)
			case rptp.Ack, rptp.AckD, rptp.Nack:
				if tries == 0 || m.Frame != frame || m.Channel != rptp.LocalChannel {
					continue
				}
				if err := c.handleReply(queue[0], m); err != nil {
					return err
				}
				queue, tries = queue[1:], 0
				frame, nextFrame = nextFrame, (nextFrame+1)%15
			}
		case <-ticker.C:
			if len(queue) == 0 {
				if time.Since(lastHello) < helloInterval {
					continue
				}
				queue = append(queue, reqHello)
			}
			if tries > 0 && time.Since(sentAt) < ackTimeout {
				continue
			}
			// A command is never resent, lest the codec act on it twice.
			if tries == maxTries || tries > 0 && isCommand(queue[0]) {
				return errors.New("codec stopped responding")
			}
			if err := send(rptp.Message{Type: rptp.DataR, Frame: frame, Channel: rptp.LocalChannel, Payload: queue[0]}); err != nil {
				return err
			}
			tries++
			sentAt = time.Now()
			if bytes.Equal(queue[0], reqHello) {
				lastHello = sentAt
			}
		}
	}
}

// isCommand reports whether req operates the codec, unlike a query or hello.
func isCommand(req []byte) bool {
	return req[0]&0xC0 == rptp.OpExec && !bytes.Equal(req, reqHello)
}

func (c *Client) handleReply(req []byte, m rptp.Message) error {
	if m.Type == rptp.Nack {
		if !isCommand(req) {
			return fmt.Errorf("codec rejected request % x", req)
		}
		c.update(func(s *Snapshot) {
			s.Error = "the codec rejected that command"
			s.addEvent(fmt.Sprintf("rejected command % x, reason % x", req, m.Payload))
		})
		return nil
	}
	c.update(func(s *Snapshot) {
		switch {
		case bytes.Equal(req, reqDeviceID):
			s.DeviceID = string(m.Payload)
		case bytes.Equal(req, reqVersion):
			if len(m.Payload) > 0 {
				s.Version = int(m.Payload[0])
			}
		case bytes.Equal(req, reqHello):
			s.Status, s.Error = Connected, ""
		}
	})
	return nil
}

func (c *Client) handle(m rptp.Message) {
	if len(m.Payload) == 0 || m.Payload[0]&0x3F == rptp.CmdHeartbeat {
		return
	}
	c.update(func(s *Snapshot) {
		if d, ok := dmlData(m); ok {
			if d[0] == 10 || s.Panel.apply(d) { // 10: codec asks for our knob positions; never answered
				return
			}
		}
		s.addEvent(fmt.Sprintf("command %d: % x", m.Payload[0]&0x3F, m.Payload[1:]))
	})
}

func (s *Snapshot) addEvent(text string) {
	s.Events = append(s.Events, Event{time.Now().Format("15:04:05.000"), text})
	if n := len(s.Events) - maxEvents; n > 0 {
		s.Events = slices.Delete(s.Events, 0, n)
	}
}
