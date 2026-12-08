package codec

import (
	"bytes"
	"context"
	"net"
	"slices"
	"strings"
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

	c := New(ln.Addr().String())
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
					r := rptp.Message{Type: rptp.Ack, Frame: m.Frame, Channel: 1}
					switch {
					case bytes.Equal(m.Payload, reqLineTypes): // as captured from a TLR300B
						r.Type, r.Payload = rptp.AckD, []byte{2, 1, 0, 0, 0, 2, 0x39}
					case bytes.Equal(m.Payload, []byte{0x4F, typeIP, 0}):
						r.Type, r.Payload = rptp.AckD, []byte("\x01\x02\x00\x00\x01192.0.2.12\x00\x00\x1c")
					case bytes.Equal(m.Payload, []byte{0x4F, typeIP, 1}):
						r.Type, r.Payload = rptp.AckD, []byte{5, 2, 0, 0, 0, 0}
					case m.Payload[0] == 0x4F:
						r.Type, r.Payload = rptp.Nack, []byte{8}
					}
					rptp.Write(conn, r)
				}
			}()
		}
	}()
	return ln.Addr().String(), keys
}

func connected(s Snapshot) bool { return s.Status == Connected }

func TestPressNeedsControl(t *testing.T) {
	addr, keys := fakeCodec(t, true)
	c := New(addr)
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
	c := New(addr)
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
	if n := len(keys); n != 1 {
		t.Errorf("codec received %d key messages, want 1", n)
	}
}

func TestCalls(t *testing.T) {
	addr, sent := fakeCodec(t, true)
	c := New(addr)
	go c.Run(t.Context())
	waitFor(t, c, "line status", func(s Snapshot) bool {
		return s.Status == Connected && len(s.Lines) == 3 && s.Lines[0].Name == "POTS 1" && s.Lines[0].State == "Unknown" &&
			s.Lines[1].CanDial && s.Lines[1].Number == "192.0.2.12" && s.Lines[2].State == "Connected"
	})
	if c.Dial("IP 1", "10.0.0.1") == nil || c.HangUp("IP 2") == nil {
		t.Error("call accepted without control")
	}
	c.SetControl(true)
	for what, err := range map[string]error{
		"dial busy line":     c.Dial("IP 2", "10.0.0.1"),
		"dial unknown state": c.Dial("POTS 1", "5551234"),
		"dial bad address":   c.Dial("IP 1", "192..168.111"),
		"dial no line":       c.Dial("IP 9", "10.0.0.1"),
		"hang up idle line":  c.HangUp("IP 1"),
	} {
		if err == nil {
			t.Errorf("%s: accepted", what)
		}
	}
	if err := c.Dial("IP 1", " 10.0.0.1 "); err != nil {
		t.Fatal(err)
	}
	if c.Dial("IP 1", "10.0.0.1") == nil {
		t.Error("second dial accepted")
	}
	if err := c.HangUp("IP 2"); err != nil {
		t.Fatal(err)
	}
	for _, start := range []string{"\xCF\x00\x05\x0010.0.0.1", "\xCF\x02\x05\x01"} {
		want := make([]byte, 32)
		copy(want, start)
		select {
		case got := <-sent:
			if !bytes.Equal(got, want) {
				t.Errorf("got % x, want % x", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("% x never sent", want)
		}
	}
}

func TestUnacknowledgedDialIsNotResent(t *testing.T) {
	addr, sent := fakeCodec(t, false)
	c := New(addr)
	c.retryDelay = 200 * time.Millisecond
	go c.Run(t.Context())
	idle := func(s Snapshot) bool { return connected(s) && len(s.Lines) == 3 && s.Lines[1].CanDial }
	waitFor(t, c, "idle line", idle)
	c.SetControl(true)
	if err := c.Dial("IP 1", "10.0.0.1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, "link drop", func(s Snapshot) bool { return s.Status == Retrying })
	waitFor(t, c, "reconnection", idle)
	if n := len(sent); n != 1 {
		t.Errorf("codec received %d dial messages, want 1", n)
	}
}

func TestValidNumber(t *testing.T) {
	for n, ok := range map[string]bool{"5551234": true, "*70#5551234": true, "": false, "12a": false, strings.Repeat("1", 28): false, strings.Repeat("1", 27): true} {
		if (validNumber(1, n) == nil) != ok {
			t.Errorf("%q: valid = %v", n, !ok)
		}
	}
}
