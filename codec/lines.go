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

// farEndHungUp is the codec's reason for a call that the far end hung up. Those
// aren't alerted.
const farEndHungUp = "Remote Disconnected"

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
	Bitrate int    `json:"bitrate"` // of the call that's up, in bits a second; 0 if unknown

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
		line := [2]byte{kind, instance}
		s.checkFailure(l.Name, line, state)
		s.checkDrop(l.Name, line, state)
		l.Bitrate = 0
		if c := s.openCall(l.Name); c != nil && s.up[line] {
			l.Bitrate = c.Bitrate
		}
		return true
	}
	return false
}

// checkFailure records a call ending without connecting. It's alerted as failed
// unless it was incoming (it rang) or Hang Up was pressed here. Like calls, attempts are
// remembered while the codec can't be reached.
func (s *Snapshot) checkFailure(name string, line [2]byte, state byte) {
	if s.trying == nil {
		s.trying = map[[2]byte]bool{}
	}
	switch {
	case int(state) >= len(stateNames):
	case state == stateConnected || s.up[line]:
		delete(s.trying, line)
	case state == stateRinging:
		s.trying[line] = true
	case state > stateIdle:
		if _, ok := s.trying[line]; !ok {
			s.trying[line] = false
		}
	default:
		incoming, ok := s.trying[line]
		delete(s.trying, line)
		if !ok {
			return
		}
		now, why, outcome := time.Now(), s.takeReason(), "failed"
		switch {
		case incoming:
			outcome = "missed"
		case time.Since(s.hungUp) < hangUpTime:
			outcome = "cancelled"
		default:
			s.addDrop(name, true, why)
		}
		s.addCall(Call{Name: name, Incoming: incoming, Outcome: outcome, Reason: why, start: now, end: now})
	}
}

// checkDrop records a call dropping. Calls are remembered while the codec can't be
// reached, so one lost along with the network is noticed on reconnecting.
func (s *Snapshot) checkDrop(name string, line [2]byte, state byte) {
	if state == stateConnected {
		if s.up == nil {
			s.up = map[[2]byte]bool{}
		}
		if !s.up[line] {
			s.startCall(name)
			s.lastUp, s.buzzed = time.Now(), time.Time{}
		}
		s.up[line] = true
		return
	}
	if !s.up[line] || state == stateSession1 || state == stateSession2 || int(state) >= len(stateNames) {
		return
	}
	delete(s.up, line)
	why := s.takeReason()
	if time.Since(s.hungUp) < hangUpTime {
		s.endCall(name, "hung up here", why)
		return
	}
	s.endCall(name, "dropped", why)
	s.addDrop(name, false, why)
}

// addDrop records a dropped or failed call. Until the codec gives its reason, or
// reasonTime passes, it isn't alerted, as the far end may just have hung up.
func (s *Snapshot) addDrop(name string, failed bool, why string) {
	now := time.Now()
	d := Drop{Name: name, Time: now.Format("15:04:05"), Failed: failed, Reason: why, at: now}
	if why != "" {
		s.alertDrop(d)
		return
	}
	s.pending = append(s.pending, d)
}

// alertDrop alerts a dropped or failed call, replacing any earlier one on that line,
// unless the far end hung up.
func (s *Snapshot) alertDrop(d Drop) {
	if !d.Failed && d.Reason == farEndHungUp {
		s.addEvent(d.Name + ": call ended by far end")
		for i := len(s.Calls) - 1; i >= 0; i-- {
			if c := &s.Calls[i]; c.Name == d.Name && c.Outcome != "" {
				if c.Outcome == "dropped" {
					c.Outcome = "ended by far end"
				}
				break
			}
		}
		return
	}
	s.addEvent(d.Name + map[bool]string{true: ": call failed", false: ": call dropped"}[d.Failed])
	s.Drops = slices.DeleteFunc(s.Drops, func(x Drop) bool { return x.Name == d.Name })
	s.Drops = append(s.Drops, d)
}

// flushDrops alerts the drops that waited reasonTime for a reason, as of now,
// reporting whether there were any.
func (s *Snapshot) flushDrops(now time.Time) bool {
	n := len(s.pending)
	s.pending = slices.DeleteFunc(s.pending, func(d Drop) bool {
		if now.Sub(d.at) < reasonTime {
			return false
		}
		s.alertDrop(d)
		return true
	})
	return len(s.pending) != n
}

// noteEndReason takes the codec's reason for a call ending from its message text. It
// goes with the call that just ended, or else the next to end shortly.
func (s *Snapshot) noteEndReason(text string) {
	m := endReason.FindStringSubmatch(text)
	if m == nil {
		return
	}
	now := time.Now()
	used := false
	for i := len(s.Calls) - 1; i >= 0; i-- {
		if c := &s.Calls[i]; c.Outcome != "" && c.Reason == "" && now.Sub(c.end) < reasonTime {
			c.Reason, used = m[1], true
			break
		}
	}
	for i := len(s.pending) - 1; i >= 0; i-- {
		if d := s.pending[i]; now.Sub(d.at) < reasonTime {
			s.pending = slices.Delete(s.pending, i, i+1)
			d.Reason, used = m[1], true
			s.alertDrop(d)
			break
		}
	}
	if !used {
		s.lastReason = reason{m[1], now}
	}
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
