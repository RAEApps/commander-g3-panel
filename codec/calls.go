package codec

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

const maxCalls = 50 // kept in the history

// connectedText matches the codec's message as a call connects, such as
// "Connected @48000 Ans=1": its bitrate, and whether this codec answered it.
var connectedText = regexp.MustCompile(`^Connected @(\d+) Ans=([01])`)

// Call is one call in the history, made or received since connecting to the codec.
type Call struct {
	Name     string `json:"name"`
	Start    string `json:"start"`
	End      string `json:"end"`    // empty while the call is up
	Length   string `json:"length"` // how long it was up, such as "12:05"
	Incoming bool   `json:"incoming"`
	Bitrate  int    `json:"bitrate"` // bits a second; 0 if unknown
	// Outcome is empty while the call is up, or else "hung up here", "ended by far
	// end", "dropped", "failed", "cancelled" (here, before it connected) or "missed".
	Outcome string `json:"outcome"`
	Reason  string `json:"reason"` // the codec's, if known

	start, end time.Time
}

// connectReport is the codec's report of a call connecting, kept until the line's state shows it.
type connectReport struct {
	bitrate  int
	incoming bool
	at       time.Time
}

// addCall adds a call to the history, dropping the oldest beyond maxCalls.
func (s *Snapshot) addCall(c Call) {
	if c.start.IsZero() {
		c.start = time.Now()
	}
	c.Start = c.start.Format("15:04:05")
	if !c.end.IsZero() {
		c.End = c.end.Format("15:04:05")
	}
	s.Calls = append(s.Calls, c)
	if n := len(s.Calls) - maxCalls; n > 0 {
		s.Calls = s.Calls[n:]
	}
}

// startCall records a line connecting.
func (s *Snapshot) startCall(name string) {
	c := Call{Name: name}
	if time.Since(s.lastConnected.at) < reasonTime {
		c.Bitrate, c.Incoming = s.lastConnected.bitrate, s.lastConnected.incoming
	}
	s.lastConnected = connectReport{}
	s.lastReason = reason{} // it can't be for a call ending after this
	s.addCall(c)
}

// endCall records the end of the call on a line.
func (s *Snapshot) endCall(name, outcome, why string) {
	c := s.openCall(name)
	if c == nil {
		return
	}
	c.end = time.Now()
	c.End, c.Length = c.end.Format("15:04:05"), callLength(c.end.Sub(c.start))
	c.Outcome, c.Reason = outcome, why
}

// openCall returns the call that's up on a line, if any.
func (s *Snapshot) openCall(name string) *Call {
	for i := len(s.Calls) - 1; i >= 0; i-- {
		if c := &s.Calls[i]; c.Name == name && c.Outcome == "" {
			return c
		}
	}
	return nil
}

// noteConnected takes a call's bitrate and direction from the codec's message text.
// They go with the call that just connected, or else the next to connect shortly.
// The codec may report a second bitrate soon after the first.
func (s *Snapshot) noteConnected(text string) {
	m := connectedText.FindStringSubmatch(text)
	if m == nil {
		return
	}
	bitrate, _ := strconv.Atoi(m[1])
	now := time.Now()
	for i := len(s.Calls) - 1; i >= 0; i-- {
		if c := &s.Calls[i]; c.Outcome == "" && now.Sub(c.start) < reasonTime {
			c.Bitrate, c.Incoming = bitrate, m[2] == "1"
			for j := range s.Lines {
				if s.Lines[j].Name == c.Name {
					s.Lines[j].Bitrate = bitrate
				}
			}
			return
		}
	}
	s.lastConnected = connectReport{bitrate, m[2] == "1", now}
}

// takeReason returns the codec's reason for a call ending, if it has just given one.
func (s *Snapshot) takeReason() string {
	r := s.lastReason
	s.lastReason = reason{}
	if time.Since(r.at) < reasonTime {
		return r.text
	}
	return ""
}

// callLength formats how long a call was up.
func callLength(d time.Duration) string {
	sec := int(d / time.Second)
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}
