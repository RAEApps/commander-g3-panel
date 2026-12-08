package codec

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"tieline-commander/rptp"
)

// slowCodec is a codec that takes a while to answer commands.
func slowCodec(t *testing.T, delay time.Duration) (c *Client, sent chan []byte, cancel func()) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	sent = make(chan []byte, 50)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		for {
			m, err := rptp.Read(conn)
			if err != nil {
				return
			}
			if isCommand(m.Payload) {
				sent <- m.Payload
				time.Sleep(delay)
			}
			rptp.Write(conn, fakeReply(m))
		}
	}()
	c = New("tcp", ln.Addr().String())
	ctx, cancel := context.WithCancel(t.Context())
	go c.Run(ctx)
	waitFor(t, c, "connection", connected)
	if err := c.SetControl(true); err != nil {
		t.Fatal(err)
	}
	return c, sent, cancel
}

func TestControlOffDropsQueuedCommands(t *testing.T) {
	c, sent, _ := slowCodec(t, 200*time.Millisecond)
	c.Hold("talkback")
	for _, k := range []string{"1", "2", "3"} {
		c.Press(k)
	}
	expect(t, sent, []byte{0xE5, 5, 2})
	c.SetControl(false)
	expect(t, sent, []byte{0xE5, 6, 2}) // still released
	time.Sleep(time.Second)
	if n := len(sent); n != 0 {
		t.Errorf("%d commands sent after control was turned off", n)
	}
}

func TestControlOffDropsHoldNotYetSent(t *testing.T) {
	c, sent, _ := slowCodec(t, 200*time.Millisecond)
	c.Press("wheel+")
	expect(t, sent, []byte{0xE5, 4, 1})
	c.Hold("talkback")
	c.SetControl(false)
	time.Sleep(700 * time.Millisecond)
	if n := len(sent); n != 0 {
		t.Errorf("%d commands sent after control was turned off", n)
	}
}

func TestFinishReleasesKeys(t *testing.T) {
	c, sent, cancel := slowCodec(t, 100*time.Millisecond)
	for _, k := range []string{"talkback", "input1", "input2", "hot1"} {
		c.Hold(k)
	}
	c.Press("1")
	down := map[byte]bool{}
	for range 5 {
		m := <-sent
		down[m[2]] = true
	}
	c.Finish(3 * time.Second) // "1" is still down
	cancel()
	for range 5 {
		select {
		case m := <-sent:
			if m[1] != dmlRelease {
				t.Errorf("got % x, want a release", m)
			}
			delete(down, m[2])
		default:
			t.Fatalf("still down: %v", down)
		}
	}
}

func TestFinishDoesNotWaitNeedlessly(t *testing.T) {
	c, _, _ := slowCodec(t, 0)
	start := time.Now()
	c.Finish(3 * time.Second)
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("took %v", d)
	}
}

func TestEventFlood(t *testing.T) {
	logged := 0
	s := Snapshot{onEvent: func(string) { logged++ }}
	for i := range 10000 {
		s.addEvent(fmt.Sprint(i))
	}
	if logged < maxEventRate || logged > 5*maxEventRate {
		t.Errorf("logged %d", logged)
	}
	s.rateStart = time.Now().Add(-time.Minute)
	s.addEvent("later")
	if got := s.Events[len(s.Events)-1].Text; got != "later" {
		t.Errorf("last event %q", got)
	}
}
