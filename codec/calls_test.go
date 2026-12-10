package codec

import (
	"fmt"
	"testing"
	"time"

	"tieline-commander/rptp"
)

func debugMsg(text string) rptp.Message {
	return rptp.Message{Payload: append([]byte{0x94, 0x96}, text...)}
}
func lineMsg(state byte) rptp.Message { return rptp.Message{Payload: []byte{0x8F, 5, 1, state}} }

func withLines() *Client {
	c := New("tcp", "")
	c.snap.hungUp = time.Now().Add(-time.Hour)
	c.snap.Lines = newLines([]byte{2, 1, 0, 0, 0, 2})
	return c
}

// summary leaves out the times, which vary.
func summary(c Call) string {
	return fmt.Sprintf("%s in=%v %d %q %q ended=%v", c.Name, c.Incoming, c.Bitrate, c.Outcome, c.Reason, c.End != "")
}

func TestCallHistory(t *testing.T) {
	for _, test := range []struct {
		name string
		msgs []rptp.Message
		want []string
	}{
		{"answered, then ended by far end", []rptp.Message{lineMsg(3), lineMsg(5), debugMsg("Connected @48000 Ans=1"), lineMsg(1), debugMsg("Disconnected: [3] Remote Disconnected")},
			[]string{`IP 2 in=true 48000 "ended by far end" "Remote Disconnected" ended=true`}},
		{"made, bitrate changed", []rptp.Message{lineMsg(4), lineMsg(5), debugMsg("Connected @48000 Ans=0"), debugMsg("Connected @64000 Ans=0")},
			[]string{`IP 2 in=false 64000 "" "" ended=false`}},
		{"bitrate first", []rptp.Message{debugMsg("Connected @24000 Ans=0"), lineMsg(5)},
			[]string{`IP 2 in=false 24000 "" "" ended=false`}},
		{"failed", []rptp.Message{lineMsg(4), debugMsg("Disconnected: [11] Network error"), lineMsg(1)},
			[]string{`IP 2 in=false 0 "failed" "Network error" ended=true`}},
		{"missed", []rptp.Message{lineMsg(3), lineMsg(1)}, []string{`IP 2 in=true 0 "missed" "" ended=true`}},
		{"two", []rptp.Message{lineMsg(5), lineMsg(1), lineMsg(4), lineMsg(1)},
			[]string{`IP 2 in=false 0 "dropped" "" ended=true`, `IP 2 in=false 0 "failed" "" ended=true`}},
	} {
		c := withLines()
		for _, m := range test.msgs {
			c.handle(m)
		}
		var got []string
		for _, call := range c.snap.Calls {
			got = append(got, summary(call))
		}
		if fmt.Sprint(got) != fmt.Sprint(test.want) {
			t.Errorf("%s:\n got %q\nwant %q", test.name, got, test.want)
		}
	}
}

func TestCallHungUpHere(t *testing.T) {
	c := withLines()
	c.handle(lineMsg(5))
	c.snap.hungUp = time.Now()
	c.handle(lineMsg(6))
	c.handle(lineMsg(1))
	c.handle(debugMsg("Disconnected: [1] User Disconnected"))
	if len(c.snap.Calls) != 1 || summary(c.snap.Calls[0]) != `IP 2 in=false 0 "hung up here" "User Disconnected" ended=true` {
		t.Errorf("got %+v", c.snap.Calls)
	}
	if len(c.snap.Drops) != 0 {
		t.Errorf("alerted: %+v", c.snap.Drops)
	}
}

func TestLineBitrate(t *testing.T) {
	c := withLines()
	c.handle(lineMsg(5))
	c.handle(debugMsg("Connected @64000 Ans=1"))
	if b := c.snap.Lines[2].Bitrate; b != 64000 {
		t.Errorf("bitrate %d while up", b)
	}
	c.snap.Lines = newLines([]byte{2, 1, 0, 0, 0, 2}) // as on reconnecting
	c.handle(lineMsg(5))
	if b := c.snap.Lines[2].Bitrate; b != 64000 {
		t.Errorf("bitrate %d after reconnecting", b)
	}
	c.handle(lineMsg(1))
	if b := c.snap.Lines[2].Bitrate; b != 0 {
		t.Errorf("bitrate %d after the call", b)
	}
}

func TestCallHistoryLimit(t *testing.T) {
	c := withLines()
	for range maxCalls + 5 {
		c.handle(lineMsg(5))
		c.handle(lineMsg(1))
	}
	if len(c.snap.Calls) != maxCalls {
		t.Errorf("kept %d calls", len(c.snap.Calls))
	}
}

func TestCallLength(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                                     "0:00",
		59*time.Second + 900*time.Millisecond: "0:59",
		12*time.Minute + 5*time.Second:        "12:05",
		2*time.Hour + 3*time.Minute + 4*time.Second: "2:03:04",
	} {
		if got := callLength(d); got != want {
			t.Errorf("callLength(%v) = %q, want %q", d, got, want)
		}
	}
}
