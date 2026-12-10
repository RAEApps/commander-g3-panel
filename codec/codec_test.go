package codec

import (
	"bytes"
	"context"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tieline-commander/rptp"
)

func TestPanelFromCapturedMessages(t *testing.T) {
	p := newPanel()
	for _, d := range []string{
		"\x01\x01[POTS1< Enter#     ]", "\x16\x00\x00In", "\x16\x00\x0101",
		"\x07\x01\x01", "\x08\x01\x84", "\x08\x00\x79", "\x09\x00\x03\x00",
	} {
		if !p.apply([]byte(d)) {
			t.Errorf("%q not understood", d)
		}
	}
	if p.LCD[1] != "[POTS1< Enter#     ]" || p.Meters[0] != (Meter{[2]string{"In", "01"}, 2}) ||
		!p.On[0] || p.Volume[0] != 132 || p.Balance[0] != 121 || p.Inputs[0] != -1 {
		t.Errorf("wrong panel: %+v", p)
	}
}

func TestPanelSurvivesAnyShortMessage(t *testing.T) {
	for a := range 256 {
		for b := range 256 {
			for n := range 5 {
				p := newPanel()
				p.apply([]byte{byte(a), byte(b), 255, 255, 255}[:n])
			}
		}
	}
}

func TestLCDCursorAndClipping(t *testing.T) {
	p := newPanel()
	p.apply([]byte("\x01\x92ab")) // row 2, column 18
	p.apply([]byte("\x02xyz"))
	if p.LCD[2] != strings.Repeat(" ", 18)+"ab" {
		t.Errorf("got %q", p.LCD[2])
	}
}

// waitFor polls until ok accepts a snapshot.
func waitFor(t *testing.T, c *Client, what string, ok func(Snapshot) bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if s, _ := c.Changed(); ok(s) {
			return
		}
	}
	s, _ := c.Changed()
	t.Fatalf("timed out waiting for %s: %+v", what, s)
}

func TestClientIsReadOnlyAndReconnects(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var acked = make(chan byte, 10)
	serve := func(conn net.Conn) {
		frames := []byte{15, 0, 1}
		for i := 0; ; i++ {
			m, err := rptp.Read(conn)
			if err != nil {
				return
			}
			if m.Type == rptp.Ack {
				acked <- m.Frame
				continue
			}
			if m.Payload[0]&0xC0 != rptp.OpGet && !bytes.Equal(m.Payload, reqHello) {
				t.Errorf("client sent unexpected message % x", m.Payload)
			}
			if i < len(frames) && m.Frame != frames[i] {
				t.Errorf("message %d has frame %d, want %d", i, m.Frame, frames[i])
			}
			r := rptp.Message{Type: rptp.Ack, Frame: m.Frame, Channel: 1}
			if m.Payload[0] == reqDeviceID[0] {
				r.Type, r.Payload = rptp.AckD, []byte("TLR350")
			}
			rptp.Write(conn, r)
			if m.Payload[0] == reqHello[0] {
				rptp.Write(conn, rptp.Message{Type: rptp.DataU, Channel: 1, Payload: []byte("\xa5\x0a")})
				rptp.Write(conn, rptp.Message{Type: rptp.DataU, Channel: 1, Payload: []byte("\xa5\x01\x00Hi")})
				rptp.Write(conn, rptp.Message{Type: rptp.DataR, Frame: 7, Channel: 1, Payload: []byte{0x8b, 8, 0xe1}})
			}
		}
	}
	conns := make(chan net.Conn, 5)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conns <- conn
			go serve(conn)
		}
	}()

	c := New("tcp", ln.Addr().String())
	c.retryDelay = 500 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()

	live := func(s Snapshot) bool {
		return s.Status == Connected && s.DeviceID == "TLR350" && strings.HasPrefix(s.Panel.LCD[0], "Hi") && len(s.Events) > 0
	}
	waitFor(t, c, "first connection", live)
	if f := <-acked; f != 7 {
		t.Errorf("acked frame %d, want 7", f)
	}
	(<-conns).Close()
	waitFor(t, c, "retry", func(s Snapshot) bool { return s.Status == Retrying && s.Error != "" })
	waitFor(t, c, "reconnection", live)

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not stop")
	}
	if s, _ := c.Changed(); s.Status != Disconnected {
		t.Errorf("status %q after stop", s.Status)
	}
}

func TestKeyMessages(t *testing.T) {
	for key, want := range map[string][][]byte{
		"soft4":  {{0xE5, 5, 0x1C}, {0xE5, 6, 0x1C}},
		"hangup": {{0xE5, 5, 0x78}, {0xE5, 6, 0x78}},
		"wheel":  {{0xE5, 5, 0xA0}, {0xE5, 6, 0xA0}},
		"wheel-": {{0xE5, 4, 0xFF}},
	} {
		got, ok := keyMessages(key)
		if !ok || !slices.EqualFunc(got, want, bytes.Equal) {
			t.Errorf("%s: got % x, want % x", key, got, want)
		}
	}
	if _, ok := keyMessages("on1"); ok {
		t.Error("unknown key accepted")
	}
}

// fakeCodec accepts connections, acknowledging everything except key presses when
// ackKeys is false, and reports the key messages it receives.
func fakeCodec(t *testing.T, ackKeys bool) (addr string, keys chan []byte) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	keys = make(chan []byte, 20)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				for {
					m, err := rptp.Read(conn)
					if err != nil {
						return
					}
					if isCommand(m.Payload) {
						keys <- m.Payload
						if !ackKeys {
							continue
						}
					}
					rptp.Write(conn, fakeReply(m))
				}
			}()
		}
	}()
	return ln.Addr().String(), keys
}

func connected(s Snapshot) bool { return s.Status == Connected }

func TestPressNeedsControl(t *testing.T) {
	addr, keys := fakeCodec(t, true)
	c := New("tcp", addr)
	if c.SetControl(true) == nil {
		t.Error("control enabled while disconnected")
	}
	go c.Run(t.Context())
	waitFor(t, c, "connection", connected)
	if c.Press("1") == nil {
		t.Error("key accepted without control")
	}
	if err := c.SetControl(true); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"1", "wheel+"} {
		if err := c.Press(k); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range [][]byte{{0xE5, 5, 8}, {0xE5, 6, 8}, {0xE5, 4, 1}} {
		select {
		case got := <-keys:
			if !bytes.Equal(got, want) {
				t.Errorf("got % x, want % x", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("% x never sent", want)
		}
	}
	c.SetControl(false)
	if c.Press("1") == nil {
		t.Error("key accepted after control was turned off")
	}
}

func TestUnacknowledgedKeyIsNotResent(t *testing.T) {
	addr, keys := fakeCodec(t, false)
	c := New("tcp", addr)
	c.retryDelay = 200 * time.Millisecond
	go c.Run(t.Context())
	waitFor(t, c, "connection", connected)
	c.SetControl(true)
	c.Press("1")
	c.Press("2")
	waitFor(t, c, "link drop", func(s Snapshot) bool { return s.Status == Retrying })
	waitFor(t, c, "reconnection", connected)
	if s, _ := c.Changed(); s.Control {
		t.Error("control survived a reconnect")
	}
	time.Sleep(300 * time.Millisecond)
	// The key is let go before closing the connection, but never pressed again.
	expect(t, keys, []byte{0xE5, 5, 8}, []byte{0xE5, 6, 8})
	if n := len(keys); n != 0 {
		t.Errorf("codec received %d more key messages", n)
	}
}

func expect(t *testing.T, sent chan []byte, want ...[]byte) {
	t.Helper()
	for _, w := range want {
		select {
		case got := <-sent:
			if !bytes.Equal(got, w) {
				t.Errorf("got % x, want % x", got, w)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("% x never sent", w)
		}
	}
}

func TestHold(t *testing.T) {
	addr, sent := fakeCodec(t, true)
	c := New("tcp", addr)
	go c.Run(t.Context())
	waitFor(t, c, "connection", connected)
	if c.Hold("talkback") == nil {
		t.Error("hold accepted without control")
	}
	c.SetControl(true)
	if c.Hold("wheel+") == nil || c.Hold("nope") == nil {
		t.Error("held something that isn't a button")
	}
	for range 2 {
		if err := c.Hold("talkback"); err != nil {
			t.Fatal(err)
		}
	}
	c.Release("input1") // not held
	c.Release("talkback")
	c.Hold("input2")
	c.Hold("ppm")
	expect(t, sent, []byte{0xE5, 5, 2}, []byte{0xE5, 6, 2}, []byte{0xE5, 5, 9}, []byte{0xE5, 5, 6})
	c.SetControl(false)
	released := map[byte]bool{}
	for range 2 {
		select {
		case m := <-sent:
			if m[1] != dmlRelease {
				t.Errorf("got % x, want a release", m)
			}
			released[m[2]] = true
		case <-time.After(3 * time.Second):
			t.Fatal("held buttons not released")
		}
	}
	if !released[9] || !released[6] || len(c.held) > 0 {
		t.Errorf("released %v", released)
	}
}

// Releases must get through even when presses are being turned away.
func TestReleaseWhenBusy(t *testing.T) {
	c := New("tcp", "")
	c.snap.Status, c.snap.Control = Connected, true
	if err := c.Hold("talkback"); err != nil {
		t.Fatal(err)
	}
	for c.Press("1") == nil {
	}
	n := len(c.keys)
	c.Release("talkback")
	if len(c.keys) != n+1 {
		t.Error("release dropped")
	}
}

func TestSetKnob(t *testing.T) {
	c := New("tcp", "")
	c.snap.Status, c.snap.Control = Connected, true
	if c.SetKnob("volume", 5) == nil {
		t.Error("moved a knob whose position is unknown")
	}
	c.snap.Panel.Volume[0], c.snap.Panel.Balance[0] = 132, 121
	if c.SetKnob("volume", 256) == nil || c.SetKnob("volume", -1) == nil || c.SetKnob("gain", 1) == nil {
		t.Error("bad knob setting accepted")
	}
	if c.SetKnob("volume", 255) != nil || c.SetKnob("balance", 0) != nil {
		t.Fatal("knob refused")
	}
	for _, want := range [][]byte{{0xE5, 8, 1, 255}, {0xE5, 8, 0, 0}} {
		if got := <-c.keys; !bytes.Equal(got[0], want) {
			t.Errorf("got % x, want % x", got[0], want)
		}
	}
	c.snap.Control = false
	if c.SetKnob("volume", 5) == nil || c.snap.Panel.Volume[0] != 255 {
		t.Error("knob moved without control")
	}
}

// fakeReply answers as a TLR300B does, with IP 1 ringing and IP 2 connected.
func fakeReply(m rptp.Message) rptp.Message {
	r := rptp.Message{Type: rptp.Ack, Frame: m.Frame, Channel: 1}
	switch {
	case bytes.Equal(m.Payload, reqDeviceID):
		r.Type, r.Payload = rptp.AckD, []byte("TLR350")
	case bytes.Equal(m.Payload, reqLineTypes):
		r.Type, r.Payload = rptp.AckD, []byte{2, 1, 0, 0, 0, 2, 0x39}
	case bytes.Equal(m.Payload, []byte{0x4F, 5, 0}):
		r.Type, r.Payload = rptp.AckD, []byte{3, 2, 0, 0}
	case bytes.Equal(m.Payload, []byte{0x4F, 5, 1}):
		r.Type, r.Payload = rptp.AckD, []byte{5, 2, 0, 0}
	case m.Payload[0] == 0x4F:
		r.Type, r.Payload = rptp.Nack, []byte{8}
	}
	return r
}

func ringing(s Snapshot) bool {
	return connected(s) && len(s.Lines) == 3 && s.Lines[0].Name == "POTS 1" && s.Lines[0].State == "" &&
		s.Lines[1].Ringing && s.Lines[2].State == "Connected" && !s.Lines[2].Ringing
}

func TestLines(t *testing.T) {
	addr, _ := fakeCodec(t, true)
	c := New("tcp", addr)
	var mu sync.Mutex
	var log []string
	c.OnEvent(func(text string) {
		mu.Lock()
		defer mu.Unlock()
		log = append(log, text)
	})
	if c.InCall() {
		t.Error("in a call before connecting")
	}
	go c.Run(t.Context())
	waitFor(t, c, "line status", ringing)
	if !c.InCall() {
		t.Error("not in a call")
	}
	mu.Lock()
	defer mu.Unlock()
	for _, want := range []string{"connected to TLR350", "IP 1: Ringing", "IP 2: Connected"} {
		if !slices.Contains(log, want) {
			t.Errorf("%q not logged: %q", want, log)
		}
	}
}

func TestLineReports(t *testing.T) {
	c := New("tcp", "")
	c.snap.Lines = newLines([]byte{2, 1, 0, 0, 0, 2})
	for _, state := range []byte{1, 3, 3, 5, 99} {
		c.handle(rptp.Message{Payload: []byte{0x8F, 5, 1, state}})
	}
	var got []string
	for _, e := range c.snap.Events {
		got = append(got, e.Text)
	}
	if want := []string{"IP 2: Ringing", "IP 2: Connected", "IP 2: Unknown"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUDP(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	sent := make(chan []byte, 20)
	go func() {
		b := make([]byte, 300)
		var started bool
		for {
			n, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			m, err := rptp.ReadDatagram(bytes.NewReader(b[:n]))
			if err != nil || m.Type != rptp.DataR {
				continue
			}
			if isCommand(m.Payload) {
				sent <- m.Payload
			}
			reply := func(m rptp.Message) {
				var w bytes.Buffer
				rptp.WriteDatagram(&w, m)
				pc.WriteTo(w.Bytes(), from)
			}
			reply(fakeReply(m))
			if bytes.Equal(m.Payload, reqHello) && !started {
				started = true
				// The same message twice, as if the acknowledgement was lost.
				for range 2 {
					reply(rptp.Message{Type: rptp.DataR, Frame: 15, Channel: 1, Payload: append([]byte{0xA5, dmlWriteLCD}, "Hi"...)})
				}
			}
		}
	}()
	c := New("udp", pc.LocalAddr().String())
	go c.Run(t.Context())
	waitFor(t, c, "line status", ringing)
	waitFor(t, c, "screen", func(s Snapshot) bool { return s.Panel.LCD[0] == "Hi                  " })
	c.SetControl(true)
	c.Press("1")
	expect(t, sent, []byte{0xE5, 5, 8}, []byte{0xE5, 6, 8})
	if s, _ := c.Changed(); s.Panel.LCD[0] != "Hi                  " {
		t.Errorf("repeated message shown twice: %q", s.Panel.LCD[0])
	}
}

func TestUDPWithNoCodec(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close() // listens, but never answers
	c := New("udp", pc.LocalAddr().String())
	go c.Run(t.Context())
	waitFor(t, c, "giving up", func(s Snapshot) bool { return s.Status == Retrying })
}

func TestDrops(t *testing.T) {
	for _, test := range []struct {
		name   string
		states []byte
		hungUp time.Duration // ago
		want   int
	}{
		{"dropped", []byte{5, 1}, time.Hour, 1},
		{"dropped via disconnecting", []byte{5, 6, 1}, time.Hour, 1},
		{"hung up", []byte{5, 6, 1}, time.Second, 0},
		{"never answered", []byte{1, 3, 1, 3, 10, 4, 1}, time.Hour, 0},
		{"still up", []byte{5, 7, 8, 99, 5}, time.Hour, 0},
		{"twice", []byte{5, 1, 5, 1}, time.Hour, 1},
	} {
		c := New("tcp", "")
		c.snap.hungUp = time.Now().Add(-test.hungUp)
		c.snap.Lines = newLines([]byte{2, 1, 0, 0, 0, 2})
		for _, state := range test.states {
			c.handle(rptp.Message{Payload: []byte{0x8F, 5, 1, state}})
		}
		settle(c)
		if len(c.snap.Drops) != test.want {
			t.Errorf("%s: %+v", test.name, c.snap.Drops)
		}
	}

	// A call lost while the codec can't be reached.
	c := New("tcp", "")
	for _, state := range []byte{5, 1} {
		c.snap.Lines = newLines([]byte{2, 1, 0, 0, 0, 2}) // as on reconnecting
		c.handle(rptp.Message{Payload: []byte{0x8F, 5, 1, state}})
	}
	settle(c)
	if len(c.snap.Drops) != 1 || c.snap.Drops[0].Name != "IP 2" {
		t.Errorf("after reconnecting: %+v", c.snap.Drops)
	}
	c.DismissDrops()
	if len(c.snap.Drops) != 0 {
		t.Error("not dismissed")
	}
}

func TestFailedCalls(t *testing.T) {
	for _, test := range []struct {
		name   string
		states []byte
		hungUp time.Duration // ago
		want   []Drop
	}{
		{"failed", []byte{1, 4, 1}, time.Hour, []Drop{{Name: "IP 2", Failed: true}}},
		{"failed while dialing", []byte{2, 9, 0}, time.Hour, []Drop{{Name: "IP 2", Failed: true}}},
		{"failed after session", []byte{1, 4, 7, 6, 1}, time.Hour, []Drop{{Name: "IP 2", Failed: true}}},
		{"cancelled", []byte{1, 4, 1}, time.Second, nil},
		{"connected", []byte{1, 4, 7, 5}, time.Hour, nil},
		{"connected, then dropped", []byte{1, 4, 7, 5, 7, 6, 1}, time.Hour, []Drop{{Name: "IP 2"}}},
		{"missed incoming", []byte{1, 3, 10, 4, 1}, time.Hour, nil},
		{"unknown state", []byte{1, 4, 99, 1}, time.Hour, []Drop{{Name: "IP 2", Failed: true}}},
	} {
		c := New("tcp", "")
		c.snap.hungUp = time.Now().Add(-test.hungUp)
		c.snap.Lines = newLines([]byte{2, 1, 0, 0, 0, 2})
		for _, state := range test.states {
			c.handle(rptp.Message{Payload: []byte{0x8F, 5, 1, state}})
		}
		settle(c)
		var got []Drop
		for _, d := range c.snap.Drops {
			got = append(got, Drop{Name: d.Name, Failed: d.Failed})
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: got %+v, want %+v", test.name, got, test.want)
		}
	}
}

func TestEndReasons(t *testing.T) {
	ended := []byte{0x94, 0x96}
	reason := func(text string) rptp.Message { return rptp.Message{Payload: append(ended, text...)} }
	state := func(s byte) rptp.Message { return rptp.Message{Payload: []byte{0x8F, 5, 1, s}} }
	for _, test := range []struct {
		name string
		msgs []rptp.Message
		want string
	}{
		{"reason after", []rptp.Message{state(5), state(1), reason("Disconnected: [11] Network error \n")}, "Network error"},
		{"reason before", []rptp.Message{state(1), state(4), reason("Disconnected: [11] Network error\n"), state(1)}, "Network error"},
		{"other text", []rptp.Message{state(5), state(1), reason("Connected @48000 Ans=1")}, ""},
		{"from before the call", []rptp.Message{reason("Disconnected: [1] User Disconnected"), state(1), state(5), state(1)}, ""},
	} {
		c := New("tcp", "")
		c.snap.Lines = newLines([]byte{2, 1, 0, 0, 0, 2})
		for _, m := range test.msgs {
			c.handle(m)
		}
		settle(c)
		var got string
		if len(c.snap.Drops) > 0 {
			got = c.snap.Drops[0].Reason
		}
		if got != test.want {
			t.Errorf("%s: reason %q, want %q (%+v)", test.name, got, test.want, c.snap.Drops)
		}
	}

	// A reason is for the call that just ended, not one that ends later.
	c := New("tcp", "")
	c.snap.Lines = newLines([]byte{2, 1, 0, 0, 0, 2})
	c.handle(reason("Disconnected: [11] Network error"))
	c.snap.lastReason.at = time.Now().Add(-time.Minute)
	c.handle(state(5))
	c.handle(state(1))
	settle(c)
	if len(c.snap.Drops) != 1 || c.snap.Drops[0].Reason != "" {
		t.Errorf("stale reason used: %+v", c.snap.Drops)
	}
}

// settle lets drops waiting for the codec's reason be alerted.
func settle(c *Client) { c.snap.flushDrops(time.Now().Add(reasonTime)) }

func TestFarEndHangUpsQuiet(t *testing.T) {
	ended := func(text string) rptp.Message { return rptp.Message{Payload: append([]byte{0x94, 0x96}, text...)} }
	state := func(s byte) rptp.Message { return rptp.Message{Payload: []byte{0x8F, 5, 1, s}} }
	for _, test := range []struct {
		name    string
		msgs    []rptp.Message
		alerted bool
		outcome string
	}{
		{"reason after", []rptp.Message{state(5), state(1), ended("Disconnected: [3] Remote Disconnected")}, false, "ended by far end"},
		{"reason before", []rptp.Message{state(5), ended("Disconnected: [2] Remote Disconnected"), state(1)}, false, "ended by far end"},
		{"network error", []rptp.Message{state(5), state(1), ended("Disconnected: [11] Network error")}, true, "dropped"},
		{"no reason", []rptp.Message{state(5), state(1)}, true, "dropped"},
		{"failed, far end refused", []rptp.Message{state(4), state(1), ended("Disconnected: [3] Remote Disconnected")}, true, "failed"},
	} {
		c := New("tcp", "")
		c.snap.Lines = newLines([]byte{2, 1, 0, 0, 0, 2})
		for _, m := range test.msgs {
			c.handle(m)
		}
		if c.snap.flushDrops(time.Now()) {
			t.Errorf("%s: alerted before the reason could arrive", test.name)
		}
		settle(c)
		if alerted := len(c.snap.Drops) > 0; alerted != test.alerted {
			t.Errorf("%s: alerted %v, want %v: %+v", test.name, alerted, test.alerted, c.snap.Drops)
		}
		if n := len(c.snap.Calls); n != 1 || c.snap.Calls[0].Outcome != test.outcome {
			t.Errorf("%s: history %+v, want outcome %q", test.name, c.snap.Calls, test.outcome)
		}
	}
}

func TestVolumeReportsNotLogged(t *testing.T) {
	c := New("tcp", "")
	c.handle(rptp.Message{Payload: []byte{0x8B, 8, 0xE1}})
	if len(c.snap.Events) != 0 {
		t.Errorf("logged %+v", c.snap.Events)
	}
}
