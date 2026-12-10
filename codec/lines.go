package codec

import (
	"fmt"
	"regexp"
	"slices"
	"time"

	"tieline-commander/rptp"
)

const (
	cmdVolume        byte = 11 // not decoded; the codec can send bursts of these
	cmdConnect       byte = 15
	cmdBitrate       byte = 17 // sent on connecting a call; not decoded
	cmdRemoteControl byte = 19 // whether a call's two codecs can control each other
	cmdDebug         byte = 20 // a source, then text
	cmdLineTypes     byte = 36

	// Sources of debug messages about the codec's workings.
	debugRTP     = 0xFB
	debugThreads = 0xFD
)

var reqLineTypes = []byte{rptp.OpGet | cmdLineTypes}

// lineTypes names the connection types that carry calls.
var lineTypes = map[byte]string{1: "POTS", 2: "ISDN", 3: "GSM", 5: "IP"}

// stateNames are the line states, numbered as in the protocol.
var stateNames = []string{"Unavailable", "Idle", "Dialing", "Ringing", "Connecting", "Connected", "Disconnecting",
	"Session", "Session", "Dialing", "Answering", "Answering", "Hanging up", "Resetting"}

const (
	stateIdle      byte = 1
	stateRinging   byte = 3
	stateConnected byte = 5
	stateSession1  byte = 7
	stateSession2  byte = 8
)

// hangUpTime is how long after Hang Up is pressed a call may end without it
// counting as dropped. The codec may ask which call to end first.
const hangUpTime = 30 * time.Second

// reasonTime is how far apart a call ending and the codec's reason for it may arrive.
const reasonTime = 2 * time.Second

// endReason matches the codec's reason for a call ending, such as
// "Disconnected: [11] Network error".
var endReason = regexp.MustCompile(`^Disconnected: \[\d+\] (.+)$`)

// Drop is a call that ended, or a call made that failed, without Hang Up being
// pressed here.
type Drop struct {
	Name   string `json:"name"`
	Time   string `json:"time"`
	Failed bool   `json:"failed"` // never connected
	Reason string `json:"reason"` // the codec's, if known

	at time.Time
}

// reason is the codec's reason for a call ending, kept until the line's state shows it.
type reason struct {
	text string
	at   time.Time
}

// Line is one of the codec's connections.
type Line struct {
	Name    string `json:"name"`
	State   string `json:"state"`   // empty until known
	Active  bool   `json:"active"`  // in or setting up a call
	Ringing bool   `json:"ringing"` // has an incoming call
	Quality string `json:"quality"` // such as "S99 R99"; empty unless known
	Poor    bool   `json:"poor"`    // has had poor quality for a while

	kind, instance byte
	qualitySeen    time.Time // when Quality was last on the codec's screen
	qualityTurned  time.Time // since when it has disagreed with Poor; zero if it agrees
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
		s.checkFailure(l.Name, [2]byte{kind, instance}, state)
		s.checkDrop(l.Name, [2]byte{kind, instance}, state)
		return true
	}
	return false
}

// checkFailure records a call made here, or elsewhere, ending without connecting.
// Incoming calls that aren't answered don't count; they rang. Like calls, attempts are
// remembered while the codec can't be reached.
func (s *Snapshot) checkFailure(name string, line [2]byte, state byte) {
	if s.trying == nil {
		s.trying = map[[2]byte]bool{}
	}
	switch {
	case int(state) >= len(stateNames):
	case state == stateConnected || s.up[line]:
		delete(s.trying, line)
		s.lastReason = reason{} // it can't be for a call ending after this
	case state == stateRinging:
		s.trying[line] = true
	case state > stateIdle:
		if _, ok := s.trying[line]; !ok {
			s.trying[line] = false
		}
	default:
		incoming, ok := s.trying[line]
		delete(s.trying, line)
		if ok && !incoming && time.Since(s.hungUp) >= hangUpTime {
			s.addEvent(name + ": call failed")
			s.addDrop(name, true)
		}
	}
}

// checkDrop records a call dropping. Calls are remembered while the codec can't be
// reached, so one lost along with the network is noticed on reconnecting.
func (s *Snapshot) checkDrop(name string, line [2]byte, state byte) {
	if state == stateConnected {
		if s.up == nil {
			s.up = map[[2]byte]bool{}
		}
		s.up[line] = true
		return
	}
	if !s.up[line] || state == stateSession1 || state == stateSession2 || int(state) >= len(stateNames) {
		return
	}
	delete(s.up, line)
	if time.Since(s.hungUp) < hangUpTime {
		return
	}
	s.addEvent(name + ": call dropped")
	s.addDrop(name, false)
}

// addDrop records a dropped or failed call, replacing any earlier one on that line.
func (s *Snapshot) addDrop(name string, failed bool) {
	now := time.Now()
	d := Drop{Name: name, Time: now.Format("15:04:05"), Failed: failed, at: now}
	if now.Sub(s.lastReason.at) < reasonTime {
		d.Reason = s.lastReason.text
		s.lastReason = reason{}
	}
	s.Drops = slices.DeleteFunc(s.Drops, func(d Drop) bool { return d.Name == name })
	s.Drops = append(s.Drops, d)
}

// noteEndReason takes the codec's reason for a call ending from its message text. It
// goes with the call that just ended, or else the next to end shortly.
func (s *Snapshot) noteEndReason(text string) {
	m := endReason.FindStringSubmatch(text)
	if m == nil {
		return
	}
	now := time.Now()
	for i := len(s.Drops) - 1; i >= 0; i-- {
		if d := &s.Drops[i]; d.Reason == "" && now.Sub(d.at) < reasonTime {
			d.Reason = m[1]
			return
		}
	}
	s.lastReason = reason{m[1], now}
}

// DismissDrops clears the dropped calls.
func (c *Client) DismissDrops() { c.update(func(s *Snapshot) { s.Drops = nil }) }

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
