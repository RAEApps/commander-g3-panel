package codec

import (
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"tieline-commander/rptp"
)

const (
	cmdConnect   byte = 15
	cmdLineTypes byte = 36
	callDial     byte = 0
	callHangUp   byte = 2

	typeIP byte = 5

	callMessageLen = 32 // including a 4-byte header and the number's terminator
	lastNumberAt   = 5  // offset of the last number dialled in a status reply
)

var reqLineTypes = []byte{rptp.OpGet | cmdLineTypes}

// lineTypes names the connection types we can call on.
var lineTypes = map[byte]string{1: "POTS", 2: "ISDN", 3: "GSM", typeIP: "IP"}

// CallState is the state of a line, numbered as in the protocol.
type CallState int

const (
	stateUnknown     CallState = -1
	stateUnavailable CallState = 0
	stateIdle        CallState = 1
	stateDialing     CallState = 2
)

var stateNames = []string{"Unavailable", "Idle", "Dialing", "Ringing", "Connecting", "Connected", "Disconnecting",
	"Session", "Session", "Dialing", "Answering", "Answering", "Hanging up", "Resetting"}

func (s CallState) String() string {
	if s < 0 || int(s) >= len(stateNames) {
		return "Unknown"
	}
	return stateNames[s]
}

// Line is one of the codec's connections.
type Line struct {
	Name    string `json:"name"`
	State   string `json:"state"`
	CanDial bool   `json:"canDial"`
	CanHang bool   `json:"canHang"`
	Number  string `json:"number"` // last number dialled

	kind, instance byte
	state          CallState
}

func (l *Line) setState(s CallState) {
	l.state = s
	l.State = s.String()
	l.CanDial = s == stateIdle
	l.CanHang = s > stateIdle
}

// newLines builds the line list from the codec's count of each connection type.
func newLines(counts []byte) []Line {
	var lines []Line
	for kind := range byte(len(counts)) {
		name, ok := lineTypes[kind]
		if !ok {
			continue
		}
		for i := range min(counts[kind], 8) {
			l := Line{Name: fmt.Sprintf("%s %d", name, i+1), kind: kind, instance: i}
			l.setState(stateUnknown)
			lines = append(lines, l)
		}
	}
	return lines
}

func (s *Snapshot) line(kind, instance byte) *Line {
	for i := range s.Lines {
		if l := &s.Lines[i]; l.kind == kind && l.instance == instance {
			return l
		}
	}
	return nil
}

func (l *Line) statusRequest() []byte {
	return []byte{rptp.OpGet | cmdConnect, l.kind, l.instance}
}

// applyStatus updates the line from a status reply.
func (l *Line) applyStatus(b []byte) {
	if len(b) == 0 {
		return
	}
	l.setState(CallState(b[0]))
	if len(b) > lastNumberAt {
		n, _, ok := bytes.Cut(b[lastNumberAt:], []byte{0})
		if ok && validNumber(l.kind, string(n)) == nil {
			l.Number = string(n)
		}
	}
}

func validNumber(kind byte, n string) error {
	if kind == typeIP {
		if a, err := netip.ParseAddr(n); err != nil || !a.Is4() {
			return errors.New("enter an IP address to dial, such as 192.168.0.51")
		}
		return nil
	}
	if n == "" || len(n) > callMessageLen-5 || strings.Trim(n, "0123456789*#") != "" {
		return errors.New("enter a phone number using only digits, * and #")
	}
	return nil
}

func (l *Line) callMessage(op byte, number string) []byte {
	b := make([]byte, callMessageLen)
	copy(b, []byte{rptp.OpExec | cmdConnect, op, l.kind, l.instance})
	copy(b[4:], number)
	return b
}

// Dial calls number on the named line, which must be idle.
func (c *Client) Dial(name, number string) error {
	return c.call(name, func(l *Line) ([]byte, error) {
		number = strings.TrimSpace(number)
		if err := validNumber(l.kind, number); err != nil {
			return nil, err
		}
		if !l.CanDial {
			return nil, fmt.Errorf("%s is not idle", name)
		}
		return l.callMessage(callDial, number), nil
	})
}

// HangUp ends the call on the named line, leaving others up.
func (c *Client) HangUp(name string) error {
	return c.call(name, func(l *Line) ([]byte, error) {
		if !l.CanHang {
			return nil, fmt.Errorf("%s has no call to hang up", name)
		}
		return l.callMessage(callHangUp, ""), nil
	})
}

func (c *Client) call(name string, build func(*Line) ([]byte, error)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.snap.Lines {
		l := &c.snap.Lines[i]
		if l.Name != name {
			continue
		}
		msg, err := build(l)
		if err != nil {
			return err
		}
		if err := c.enqueue([][]byte{msg}); err != nil {
			return err
		}
		if msg[1] == callDial {
			l.setState(stateDialing) // until the codec reports, so a second click can't dial again
			c.dirty = true
		}
		return nil
	}
	return fmt.Errorf("no line %q", name)
}
