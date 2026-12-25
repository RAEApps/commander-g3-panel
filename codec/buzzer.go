package codec

import (
	"slices"
	"time"
)

// buzzTime is how long to wait for the reason for the codec's buzzer: it also sounds
// just before a call connects, with the same message.
const buzzTime = time.Second

// Buzz is the codec's buzzer sounding for something other than a call connecting or
// ringing. The far end can sound it by pressing F2 then 0, to page whoever is here.
type Buzz struct {
	Time   string `json:"time"`   // empty if there's none to alert
	InCall bool   `json:"inCall"` // so it's probably a page
}

// noteBuzzer records a buzzer message: whether it's on, then probably a count of beeps.
func (s *Snapshot) noteBuzzer(d []byte, now time.Time) {
	if len(d) < 2 || d[1] == 0 || !s.buzzed.IsZero() || now.Sub(s.lastUp) < buzzTime {
		return
	}
	s.buzzed = now
}

// flushBuzzer alerts a buzzer that waited buzzTime without a call connecting or
// ringing, as of now, reporting whether it did.
func (s *Snapshot) flushBuzzer(now time.Time) bool {
	if s.buzzed.IsZero() || now.Sub(s.buzzed) < buzzTime {
		return false
	}
	at := s.buzzed
	s.buzzed = time.Time{}
	if slices.ContainsFunc(s.Lines, func(l Line) bool { return l.Ringing }) {
		return false
	}
	s.Buzz = Buzz{at.Format("15:04:05"), len(s.up) > 0}
	if s.Buzz.InCall {
		s.addEvent("buzzer: probably the far end paging")
	} else {
		s.addEvent("buzzer")
	}
	return true
}

// DismissBuzz clears the buzzer alert.
func (c *Client) DismissBuzz() { c.update(func(s *Snapshot) { s.Buzz = Buzz{} }) }
