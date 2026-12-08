package rptp

import (
	"bytes"
	"reflect"
	"testing"
	"testing/iotest"
)

func TestWriteDeviceIDRequest(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, Message{Type: DataR, Frame: SyncFrame, Channel: LocalChannel, Payload: []byte{OpGet | CmdDeviceID}}); err != nil {
		t.Fatal(err)
	}
	if want := []byte{0, 3, 0x0F, 1, 0x40}; !bytes.Equal(b.Bytes(), want) {
		t.Errorf("got % x, want % x", b.Bytes(), want)
	}
}

func TestReadFragmentedStream(t *testing.T) {
	r := iotest.OneByteReader(bytes.NewReader([]byte{0, 4, 0x3F, 1, 'A', 'B', 0, 2, 0x25, 1}))
	for _, want := range []Message{
		{Type: AckD, Frame: 15, Channel: 1, Payload: []byte("AB")},
		{Type: Ack, Frame: 5, Channel: 1, Payload: []byte{}},
	} {
		got, err := Read(r)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, %v; want %+v", got, err, want)
		}
	}
}

func TestReadRejectsBadHeader(t *testing.T) {
	for _, b := range [][]byte{{1, 2, 0, 0}, {0, 1, 0}, {0, 9, 0}} {
		if _, err := Read(bytes.NewReader(b)); err == nil {
			t.Errorf("% x: expected error", b)
		}
	}
}

func TestWriteRejectsLongPayload(t *testing.T) {
	if Write(&bytes.Buffer{}, Message{Payload: make([]byte, 254)}) == nil {
		t.Error("expected error")
	}
}
