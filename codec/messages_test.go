package codec

import (
	"slices"
	"testing"

	"tieline-commander/rptp"
)

func TestCodecMessagesReadable(t *testing.T) {
	c := New("tcp", "")
	debug := func(source byte, text string) []byte { return append([]byte{0x94, source}, text...) }
	for _, p := range [][]byte{
		debug(0x96, "Disconnected: [3] Remote Disconnected \n"),
		debug(0xFB, "[rtp_stream_sub_hdr] RTP Sub Header ChanMask set to 0 \n"),
		debug(0xFD, "[MsgThread:RptpCxnSend-Udp] Process timeout(800>500)ms cnt=4\n"),
		debug(0x96, ""),
		{0x94},
		{0x91, 5, 0, 0, 0x3C},
		{0x93, 1},
		{0xE5, 11, 1, 2},
		{0x90, 1, 2},
	} {
		c.handle(rptp.Message{Payload: p})
	}
	var got []string
	for _, e := range c.snap.Events {
		got = append(got, e.Text)
	}
	want := []string{"codec: Disconnected: [3] Remote Disconnected", "unrecognized message 16: 01 02"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
