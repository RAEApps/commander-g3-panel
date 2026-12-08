package codec

import (
	"fmt"
	"slices"

	"tieline-commander/rptp"
)

const (
	cmdConnect   byte = 15
	cmdLineTypes byte = 36
)

var reqLineTypes = []byte{rptp.OpGet | cmdLineTypes}

// lineTypes names the connection types that carry calls.
var lineTypes = map[byte]string{1: "POTS", 2: "ISDN", 3: "GSM", 5: "IP"}

// stateNames are the line states, numbered as in the protocol.
var stateNames = []string{"Unavailable", "Idle", "Dialing", "Ringing", "Connecting", "Connected", "Disconnecting",
	"Session", "Session", "Dialing", "Answering", "Answering", "Hanging up", "Resetting"}

const (
	stateIdle    byte = 1
	stateRinging byte = 3
)

// Line is one of the codec's connections.
type Line struct {
	Name    string `json:"name"`
	State   string `json:"state"`   // empty until known
	Active  bool   `json:"active"`  // in or setting up a call
	Ringing bool   `json:"ringing"` // has an incoming call

	kind, instance byte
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
			lines = append(lines, Line{Name: fmt.Sprintf("%s %d", name, i+1), kind: kind, instance: i})
		}
	}
	return lines
}

// setLine records a line's state, reporting whether there is such a line.
func (s *Snapshot) setLine(kind, instance, state byte) bool {
	for i := range s.Lines {
		l := &s.Lines[i]
		if l.kind != kind || l.instance != instance {
			continue
		}
		name := "Unknown"
		if int(state) < len(stateNames) {
			name = stateNames[state]
		}
		old := l.State
		l.State, l.Active, l.Ringing = name, state > stateIdle, state == stateRinging
		if name != old && (old != "" || l.Active) {
			s.addEvent(l.Name + ": " + name)
		}
		return true
	}
	return false
}

// forgetLine marks a line's state unknown, so that it can't seem to ring forever.
func (s *Snapshot) forgetLine(kind, instance byte) {
	for i := range s.Lines {
		if l := &s.Lines[i]; l.kind == kind && l.instance == instance {
			l.State, l.Active, l.Ringing = "", false, false
		}
	}
}

// InCall reports whether any line is in a call, or setting one up.
func (c *Client) InCall() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.ContainsFunc(c.snap.Lines, func(l Line) bool { return l.Active })
}

// statusRequest returns the nth line status query, cycling through the lines.
func (c *Client) statusRequest(n int) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.snap.Lines) == 0 {
		return nil
	}
	l := c.snap.Lines[n%len(c.snap.Lines)]
	return []byte{rptp.OpGet | cmdConnect, l.kind, l.instance}
}
