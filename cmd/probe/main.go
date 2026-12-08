// Command probe is a read-only RPTP monitor. It sends only identity queries,
// acknowledgements and (with -hello) the front-panel keep-alive.
package main

import (
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"net"
	"strings"
	"time"

	"tieline-commander/rptp"
)

var dmlNames = map[byte]string{
	0: "hello", 1: "lcd-set", 2: "lcd-write", 3: "lcd-clear", 7: "led", 8: "pot", 9: "vu",
	10: "request-state", 11: "buzzer", 18: "reset", 19: "buzzer-enable", 20: "lcd-vu-state",
	22: "vulabel-set", 23: "vulabel-write", 24: "vulabel-clear",
}

func main() {
	addr := flag.String("addr", "", "codec IP address")
	dur := flag.Duration("for", 8*time.Second, "how long to listen")
	hello := flag.Bool("hello", false, "send the front-panel keep-alive every 2s")
	get := flag.String("get", "", "comma-separated hex queries to send, such as 64,4f0100")
	flag.Parse()
	log.SetFlags(log.Ltime | log.Lmicroseconds)
	if *addr == "" {
		log.Fatal("-addr is required")
	}
	queries, err := parseQueries(*get)
	if err != nil {
		log.Fatal(err)
	}
	if err := run(*addr, *dur, *hello, queries); err != nil {
		log.Fatal(err)
	}
}

// parseQueries decodes hex payloads, refusing any that aren't GET operations.
func parseQueries(list string) ([][]byte, error) {
	var out [][]byte
	if list == "" {
		return nil, nil
	}
	for q := range strings.SplitSeq(list, ",") {
		b, err := hex.DecodeString(q)
		if err != nil {
			return nil, err
		}
		if len(b) == 0 || b[0]&0xC0 != rptp.OpGet {
			return nil, fmt.Errorf("%q is not a query", q)
		}
		out = append(out, b)
	}
	return out, nil
}

func run(addr string, dur time.Duration, hello bool, queries [][]byte) error {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(addr, rptp.DefaultPort), 5*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	log.Printf("connected to %s", conn.RemoteAddr())
	conn.SetWriteDeadline(time.Now().Add(dur + 5*time.Second))

	msgs := make(chan rptp.Message)
	errs := make(chan error, 1)
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			m, err := rptp.Read(conn)
			if err != nil {
				errs <- err
				return
			}
			select {
			case msgs <- m:
			case <-done:
				return
			}
		}
	}()

	// Only one reliable message may be outstanding, so requests are queued.
	queue := [][]byte{{rptp.OpGet | rptp.CmdDeviceID}, {rptp.OpGet | rptp.CmdProtocolVersion}}
	queue = append(queue, queries...)
	frame, next := rptp.SyncFrame, byte(0)
	tries := 0
	var sentAt time.Time
	waiting := false
	counts := map[string]int{}
	end := time.After(dur)
	tick := time.Tick(100 * time.Millisecond)
	lastHello := time.Now()

	for {
		select {
		case <-end:
			log.Printf("done; message counts: %v", counts)
			return nil
		case err := <-errs:
			return fmt.Errorf("connection lost: %w", err)
		case m := <-msgs:
			if m.Type == rptp.DataR {
				if err := rptp.Write(conn, rptp.Message{Type: rptp.Ack, Frame: m.Frame, Channel: m.Channel}); err != nil {
					return err
				}
			}
			if waiting && m.Type >= rptp.Ack && m.Type <= rptp.Nack && m.Channel == rptp.LocalChannel && m.Frame == frame {
				log.Printf("reply to % x: type %d % x %q", queue[0], m.Type, m.Payload, m.Payload)
				queue, waiting, tries = queue[1:], false, 0
				frame, next = next, (next+1)%15
				continue
			}
			describe(m, counts)
		case <-tick:
			if hello && len(queue) == 0 && time.Since(lastHello) >= 2*time.Second {
				queue = append(queue, []byte{rptp.OpExec | rptp.CmdDML, 0, 0, 0})
				lastHello = time.Now()
			}
			if len(queue) == 0 || waiting && time.Since(sentAt) < 2*time.Second {
				continue
			}
			if tries++; tries > 3 {
				return fmt.Errorf("no reply to % x", queue[0])
			}
			if err := rptp.Write(conn, rptp.Message{Type: rptp.DataR, Frame: frame, Channel: rptp.LocalChannel, Payload: queue[0]}); err != nil {
				return err
			}
			waiting, sentAt = true, time.Now()
		}
	}
}

func describe(m rptp.Message, counts map[string]int) {
	name := fmt.Sprintf("type%d", m.Type)
	if m.Type <= rptp.DataU && len(m.Payload) > 0 {
		name = fmt.Sprintf("cmd%d", m.Payload[0]&0x3F)
		if m.Payload[0]&0x3F == rptp.CmdDML && len(m.Payload) > 1 {
			name = "dml:" + dmlNames[m.Payload[1]]
			if name == "dml:" {
				name = fmt.Sprintf("dml:%d", m.Payload[1])
			}
		}
	}
	counts[name]++
	if name == "dml:vu" && counts[name] > 4 {
		return
	}
	log.Printf("%-16s t%d f%d ch%d  % x  %q", name, m.Type, m.Frame, m.Channel, m.Payload, m.Payload)
}
