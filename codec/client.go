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
	"strings"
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
	pollInterval  = 400 * time.Millisecond // between line status queries
	maxEvents     = 100
	maxEventRate  = 50 // a second, lest a faulty codec fill the log
	maxQueued     = 8  // commands waiting to be sent; releases may exceed it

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
	Lines    []Line  `json:"lines"`
	Events   []Event `json:"events"`

	Drops         []Drop `json:"drops"`
	Calls         []Call `json:"calls"` // the history, oldest first
	Buzz          Buzz   `json:"buzz"`
	pending       []Drop // waiting for the codec's reason before being alerted
	onEvent       func(text string)
	up            map[[2]byte]bool // lines last seen connected, by type and instance
	trying        map[[2]byte]bool // lines setting up calls; true if incoming
	lastReason    reason           // for a call ending, if it came before the state did
	lastConnected connectReport    // for a call connecting, likewise
	hungUp        time.Time        // when Hang Up was last pressed here
	lastUp        time.Time        // when a call last connected
	buzzed        time.Time        // when the buzzer sounded, until its reason is known

	rateStart time.Time // of the second that rateCount counts the events of
	rateCount int
}

// Client monitors one codec.
type Client struct {
	network    string // "tcp" or "udp"
	addr       string // host:port
	retryDelay time.Duration
	keys       chan [][]byte

	mu    sync.Mutex
	snap  Snapshot
	dirty bool
	held  map[string]bool // keys held down by the user
	down  map[byte]bool   // keys whose press has been sent, until their release is answered; true once that's sent
}

// New returns a client for the codec at addr (host:port), over "tcp" or "udp".
func New(network, addr string) *Client {
	return &Client{network: network, addr: addr, retryDelay: 5 * time.Second, keys: make(chan [][]byte, maxQueued+32), held: map[string]bool{}, down: map[byte]bool{},
		snap: Snapshot{Status: Disconnected, Panel: newPanel()}}
}

// OnEvent sets a function to call with each event. It must be called before Run,
// and f must not call the client.
func (c *Client) OnEvent(f func(text string)) { c.snap.onEvent = f }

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
	s.Lines = slices.Clone(s.Lines)
	s.Drops = slices.Clone(s.Drops)
	s.Calls = slices.Clone(s.Calls)
	return s, d
}

// SetControl allows or forbids commands. Forbidding them drops those not yet sent and
// releases any held keys. Losing the connection forbids them again.
func (c *Client) SetControl(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if on && c.snap.Status != Connected {
		return errors.New("not connected")
	}
	if !on {
		c.dropCommands()
		for key := range c.held {
			c.release(key)
		}
	}
	if on != c.snap.Control {
		c.snap.Control = on
		c.snap.addEvent(map[bool]string{true: "control on", false: "control off"}[on])
		c.dirty = true
	}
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
	if err := c.enqueue(msgs); err != nil {
		return err
	}
	if key == "hangup" {
		c.snap.hungUp = time.Now()
	}
	c.snap.addEvent("pressed " + key)
	c.dirty = true
	return nil
}

// Hold presses a front-panel button until Release.
func (c *Client) Hold(key string) error {
	b, ok := buttons[key]
	if !ok {
		return fmt.Errorf("unknown key %q", key)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.held[key] {
		return nil
	}
	if err := c.enqueue([][]byte{b.message(dmlPress)}); err != nil {
		return err
	}
	c.held[key] = true
	c.snap.addEvent("holding " + key)
	c.dirty = true
	return nil
}

// Release releases a button, if held.
func (c *Client) Release(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.release(key)
}

func (c *Client) release(key string) {
	if !c.held[key] {
		return
	}
	delete(c.held, key)
	c.snap.addEvent("released " + key)
	c.dirty = true
	b := buttons[key]
	select {
	case c.keys <- [][]byte{b.message(dmlRelease)}:
	default: // unreachable: there's room for every button
	}
}

// dropCommands empties the queue of all but releases. c.mu must be held.
func (c *Client) dropCommands() {
	for range len(c.keys) {
		select {
		case msgs := <-c.keys:
			if isRelease(msgs[0]) {
				c.keys <- msgs
			}
		default: // the session took it
		}
	}
}

// Finish forbids commands and waits for keys that are down to be released, up to limit.
func (c *Client) Finish(limit time.Duration) {
	c.SetControl(false)
	for start := time.Now(); time.Since(start) < limit; time.Sleep(10 * time.Millisecond) {
		c.mu.Lock()
		done := len(c.down) == 0 || c.snap.Status != Connected
		c.mu.Unlock()
		if done {
			return
		}
	}
}

// maySend reports whether a message may be sent now, noting the keys it moves. Commands
// may be only while control is on, except to release a key that is down.
func (c *Client) maySend(msg []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case !isCommand(msg):
		return true
	case isRelease(msg):
		if _, ok := c.down[msg[2]]; !ok {
			return false // its press was dropped
		}
		c.down[msg[2]] = true
		return true
	case !c.snap.Control:
		return false
	case isPress(msg):
		c.down[msg[2]] = false
	}
	return true
}

// unreleased returns the messages to release those keys that are down.
func (c *Client) unreleased() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	var msgs [][]byte
	for key, sent := range c.down {
		if !sent {
			msgs = append(msgs, []byte{rptp.OpExec | rptp.CmdDML, dmlRelease, key})
		}
	}
	return msgs
}

// SetKnob sets the headphone "volume" or "balance", 0-255. The codec must have
// reported the knob's position, so that moving it can't make it jump.
func (c *Client) SetKnob(knob string, v int) error {
	if v < 0 || v > 255 {
		return fmt.Errorf("knob position %d out of range", v)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var pot byte
	var pos *int
	switch knob {
	case "volume":
		pot, pos = potVolume, &c.snap.Panel.Volume[0]
	case "balance":
		pot, pos = potBalance, &c.snap.Panel.Balance[0]
	default:
		return fmt.Errorf("unknown knob %q", knob)
	}
	if *pos < 0 {
		return errors.New("the codec hasn't reported that knob's position yet")
	}
	if err := c.enqueue([][]byte{{rptp.OpExec | rptp.CmdDML, dmlPot, pot, byte(v)}}); err != nil {
		return err
	}
	*pos = v
	c.dirty = true
	return nil
}

// enqueue queues a command's messages if control is enabled. c.mu must be held.
func (c *Client) enqueue(msgs [][]byte) error {
	if !c.snap.Control || c.snap.Status != Connected {
		return errors.New("control is not enabled")
	}
	if len(c.keys) >= maxQueued {
		return errors.New("codec is busy; command ignored")
	}
	c.keys <- msgs // has room, as only c.mu's holder sends
	return nil
}

// Run monitors the codec, reconnecting after failures, until ctx is cancelled.
func (c *Client) Run(ctx context.Context) {
	defer c.update(func(s *Snapshot) {
		s.Status, s.Control, s.Lines = Disconnected, false, nil
		s.addEvent("disconnected")
	})
	c.update(func(s *Snapshot) { s.Status = Connecting })
	for {
		err := c.session(ctx)
		if ctx.Err() != nil {
			return
		}
		c.update(func(s *Snapshot) {
			// Say so once, however many times it fails the same way.
			if s.Status != Retrying || s.Error != err.Error() {
				s.addEvent("connection: " + err.Error())
			}
			s.Status, s.Error, s.Control, s.Lines = Retrying, err.Error(), false, nil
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
	conn, err := d.DialContext(parent, c.network, c.addr)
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
		clear(c.held)
		clear(c.down)
		s.Panel = newPanel() // never show a previous session's panel as live
		s.DeviceID, s.Version = "", 0
	})

	read, write := rptp.Read, rptp.Write
	if c.network == "udp" {
		read, write = rptp.ReadDatagram, rptp.WriteDatagram
	}
	msgs := make(chan rptp.Message)
	readErr := make(chan error, 1)
	go func() {
		for {
			m, err := read(conn)
			if err != nil {
				// Leave out the local port, so repeated errors read the same.
				if op := (*net.OpError)(nil); errors.As(err, &op) {
					err = op.Err
				}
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
		return write(conn, m)
	}

	// The protocol allows one unacknowledged message at a time.
	queue := [][]byte{reqDeviceID, reqVersion, reqLineTypes, reqHello}
	frame, nextFrame := rptp.SyncFrame, byte(0)
	var tries int
	var sentAt, lastHello, lastPoll, lastQuality time.Time
	var poll int
	// If the connection fails, try to release any keys left down before closing it.
	// They aren't released on reconnecting, as that could be much later.
	defer func() {
		for _, msg := range c.unreleased() {
			if send(rptp.Message{Type: rptp.DataR, Frame: nextFrame, Channel: rptp.LocalChannel, Payload: msg}) != nil {
				c.update(func(s *Snapshot) { s.addEvent("connection lost with a key down; it may be stuck down on the codec") })
				return
			}
			nextFrame = (nextFrame + 1) % 15
		}
	}()
	lastFrame := -1 // of the last reliable message received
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
		case cmd := <-keys:
			queue = append(queue, cmd...)
		case err := <-readErr:
			return fmt.Errorf("connection lost: %w", err)
		case m := <-msgs:
			switch m.Type {
			case rptp.DataR, rptp.DataU:
				if m.Type == rptp.DataR {
					if err := send(rptp.Message{Type: rptp.Ack, Frame: m.Frame, Channel: m.Channel}); err != nil {
						return err
					}
					// Over UDP, the codec sends a message again if our acknowledgement was lost.
					if c.network == "udp" && int(m.Frame) == lastFrame {
						continue
					}
					lastFrame = int(m.Frame)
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
			c.mu.Lock()
			if c.snap.flushDrops(time.Now()) {
				c.dirty = true
			}
			if c.snap.flushBuzzer(time.Now()) {
				c.dirty = true
			}
			c.mu.Unlock()
			if time.Since(lastQuality) >= time.Second {
				lastQuality = time.Now()
				c.checkQuality()
			}
			if len(queue) == 0 {
				if time.Since(lastHello) >= helloInterval {
					queue = append(queue, reqHello)
				} else if time.Since(lastPoll) >= pollInterval {
					lastPoll = time.Now()
					if req := c.statusRequest(poll); req != nil {
						queue = append(queue, req)
					}
					poll++
				}
				if len(queue) == 0 {
					continue
				}
			}
			if tries > 0 && time.Since(sentAt) < ackTimeout {
				continue
			}
			if tries == 0 && !c.maySend(queue[0]) {
				queue = queue[1:]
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

func isPress(req []byte) bool   { return isCommand(req) && req[1] == dmlPress }
func isRelease(req []byte) bool { return isCommand(req) && req[1] == dmlRelease }

func (c *Client) handleReply(req []byte, m rptp.Message) error {
	if isRelease(req) {
		c.mu.Lock()
		delete(c.down, req[2])
		c.mu.Unlock()
	}
	isStatus := req[0] == rptp.OpGet|cmdConnect
	if m.Type == rptp.Nack {
		if isStatus {
			c.update(func(s *Snapshot) { s.forgetLine(req[1], req[2]) })
			return nil
		}
		if bytes.Equal(req, reqLineTypes) {
			return nil // calls just aren't shown
		}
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
		case isStatus:
			if len(m.Payload) > 0 {
				s.setLine(req[1], req[2], m.Payload[0])
			}
		case bytes.Equal(req, reqLineTypes):
			s.Lines = newLines(m.Payload[:min(len(m.Payload), 6)])
		case bytes.Equal(req, reqDeviceID):
			s.DeviceID = string(m.Payload)
		case bytes.Equal(req, reqVersion):
			if len(m.Payload) > 0 {
				s.Version = int(m.Payload[0])
			}
		case bytes.Equal(req, reqHello):
			if s.Status != Connected {
				s.addEvent("connected to " + s.DeviceID)
			}
			s.Status, s.Error = Connected, ""
		}
	})
	return nil
}

func (c *Client) handle(m rptp.Message) {
	if len(m.Payload) == 0 {
		return
	}
	cmd := m.Payload[0] & 0x3F
	switch cmd {
	case rptp.CmdHeartbeat, cmdVolume, cmdBitrate, cmdRemoteControl:
		return
	case cmdDebug:
		if text := debugText(m.Payload[1:]); text != "" {
			c.update(func(s *Snapshot) {
				s.addEvent("codec: " + text)
				s.noteEndReason(text)
				s.noteConnected(text)
			})
		}
		return
	}
	c.update(func(s *Snapshot) {
		if d, ok := dmlData(m); ok {
			if d[0] == dmlBuzzer {
				s.noteBuzzer(d, time.Now())
				return
			}
			if d[0] == dmlGetPots || s.Panel.apply(d) {
				return
			}
		}
		if p := m.Payload; cmd == cmdConnect && len(p) >= 4 && s.setLine(p[1], p[2], p[3]) {
			return
		}
		s.addEvent(fmt.Sprintf("unrecognized message %d: % x", cmd, m.Payload[1:]))
	})
}

// debugText returns the text of a debug message, or "" if it's of no use to the user.
func debugText(d []byte) string {
	if len(d) == 0 || d[0] == debugRTP || d[0] == debugThreads {
		return ""
	}
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7E {
			return ' '
		}
		return r
	}, string(d[1:])))
}

func (s *Snapshot) addEvent(text string) {
	if now := time.Now(); now.Sub(s.rateStart) >= time.Second {
		s.rateStart, s.rateCount = now, 0
	}
	s.rateCount++
	if s.rateCount > maxEventRate {
		return
	}
	if s.rateCount == maxEventRate {
		text = "too many events; some left out"
	}
	if s.onEvent != nil {
		s.onEvent(text)
	}
	s.Events = append(s.Events, Event{time.Now().Format("15:04:05.000"), text})
	if n := len(s.Events) - maxEvents; n > 0 {
		s.Events = slices.Delete(s.Events, 0, n)
	}
}
