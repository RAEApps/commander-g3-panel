package codec

import (
	"testing"
	"time"

	"tieline-commander/rptp"
)

// The messages are as captured from two TLR300Bs.
func TestBuzzer(t *testing.T) {
	on := rptp.Message{Payload: []byte{0xE5, 11, 1, 2}}
	off := rptp.Message{Payload: []byte{0xE5, 11, 0, 0}}
	const later = -2 * buzzTime
	for _, test := range []struct {
		name   string
		msgs   []rptp.Message
		upAgo  time.Duration // how long before the last message a call connected, if it did
		alert  bool
		inCall bool
	}{
		{"call connecting", []rptp.Message{on, lineMsg(5)}, 0, false, false},
		{"connecting, state first", []rptp.Message{lineMsg(5), on}, 0, false, false},
		{"page during a call", []rptp.Message{lineMsg(5), on}, later, true, true},
		{"call ending", []rptp.Message{lineMsg(5), off, lineMsg(1), off}, later, false, false},
		{"ringing", []rptp.Message{lineMsg(3), on}, 0, false, false},
		{"buzzer before ringing", []rptp.Message{on, lineMsg(3)}, 0, false, false},
		{"no call", []rptp.Message{on}, 0, true, false},
		{"too short", []rptp.Message{{Payload: []byte{0xE5, 11}}}, 0, false, false},
	} {
		c := withLines()
		for i, m := range test.msgs {
			if i == len(test.msgs)-1 && test.upAgo != 0 {
				c.snap.lastUp = c.snap.lastUp.Add(test.upAgo)
			}
			c.handle(m)
		}
		if c.snap.flushBuzzer(time.Now()); c.snap.Buzz.Time != "" {
			t.Errorf("%s: alerted without waiting", test.name)
		}
		got := c.snap.flushBuzzer(time.Now().Add(buzzTime))
		if b := c.snap.Buzz; got != test.alert || (b.Time != "") != test.alert || b.InCall != test.inCall {
			t.Errorf("%s: alerted %v, %+v", test.name, got, b)
		}
		if c.DismissBuzz(); c.snap.Buzz != (Buzz{}) {
			t.Errorf("%s: not dismissed", test.name)
		}
	}
}

// A second page after the first is dismissed, or not, alerts again.
func TestBuzzerRepeats(t *testing.T) {
	c := withLines()
	now := time.Now()
	for i := range 2 {
		at := now.Add(time.Duration(i) * time.Minute)
		c.snap.noteBuzzer([]byte{11, 1, 2}, at)
		if !c.snap.flushBuzzer(at.Add(buzzTime)) || c.snap.Buzz.Time != at.Format("15:04:05") {
			t.Errorf("buzz %d: got %+v", i, c.snap.Buzz)
		}
	}
}
