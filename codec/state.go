package codec

import (
	"bytes"
	"math/bits"

	"tieline-commander/rptp"
)

// Front-panel (DML) message types sent by the codec.
const (
	dmlSetLCD       = 1
	dmlWriteLCD     = 2
	dmlClearLCD     = 3
	dmlLED          = 7
	dmlPot          = 8
	dmlVU           = 9
	dmlGetPots      = 10 // asks for our knob positions; never answered
	dmlCallState    = 11 // not decoded; sent as calls start and end
	dmlSetVULabel   = 22
	dmlClearVULabel = 24
)

const (
	lcdRows   = 4
	lcdCols   = 20
	labelCols = 2
)

// Meter is one front-panel PPM.
type Meter struct {
	Label    [2]string `json:"label"`
	Segments int       `json:"segments"` // lit segments, 0-10
}

// Panel is the state of the codec's front panel.
// Pot positions are 0-255, or -1 until the codec reports them.
type Panel struct {
	LCD      [lcdRows]string `json:"lcd"`
	Meters   [4]Meter        `json:"meters"`
	On       [4]bool         `json:"on"`
	Cue      [4]bool         `json:"cue"`
	Hotkeys  [4]bool         `json:"hotkeys"`
	Softkeys [4]bool         `json:"softkeys"`
	Inputs   [4]int          `json:"inputs"`
	Volume   [2]int          `json:"volume"`
	Balance  [2]int          `json:"balance"`

	row, col int // LCD cursor
}

func newPanel() Panel {
	p := Panel{Inputs: [4]int{-1, -1, -1, -1}, Volume: [2]int{-1, -1}, Balance: [2]int{-1, -1}}
	p.clearLCD()
	return p
}

func (p *Panel) clearLCD() {
	for i := range p.LCD {
		p.LCD[i] = overlay("", 0, nil, lcdCols)
	}
	p.row, p.col = 0, 0
}

// apply updates the panel from a DML message, reporting whether it was understood.
func (p *Panel) apply(d []byte) bool {
	if len(d) == 0 {
		return false
	}
	switch d[0] {
	case 0: // hello
	case dmlSetLCD:
		if len(d) < 2 {
			return false
		}
		p.row, p.col = int(d[1]&7), int(d[1]>>3)
		p.writeLCD(d[2:])
	case dmlWriteLCD:
		p.writeLCD(d[1:])
	case dmlClearLCD:
		p.clearLCD()
	case dmlLED:
		if len(d) < 3 {
			return false
		}
		return p.setLED(d[1]&7, int(d[1]>>3), d[2] != 0)
	case dmlPot:
		if len(d) < 3 {
			return false
		}
		return p.setPot(d[1]&7, int(d[1]>>3), int(d[2]))
	case dmlVU:
		if len(d) < 4 || int(d[1]) >= len(p.Meters) {
			return false
		}
		// Each of the low ten bits is one segment.
		p.Meters[d[1]].Segments = bits.OnesCount16((uint16(d[2]) | uint16(d[3])<<8) & 0x3FF)
	case dmlSetVULabel:
		if len(d) < 3 || int(d[1]) >= len(p.Meters) || d[2]&7 > 1 {
			return false
		}
		l := &p.Meters[d[1]].Label[d[2]&7]
		*l = overlay(*l, int(d[2]>>3), d[3:], labelCols)
	case dmlClearVULabel:
		if len(d) < 2 || int(d[1]) >= len(p.Meters) {
			return false
		}
		p.Meters[d[1]].Label = [2]string{}
	default:
		return false
	}
	return true
}

func (p *Panel) writeLCD(text []byte) {
	if p.row >= lcdRows {
		return
	}
	text, _, _ = bytes.Cut(text, []byte{0})
	p.LCD[p.row] = overlay(p.LCD[p.row], p.col, text, lcdCols)
	p.col += len(text)
}

func (p *Panel) setLED(kind byte, n int, on bool) bool {
	var leds *[4]bool
	switch kind {
	case 1:
		leds = &p.On
	case 2:
		leds = &p.Cue
	case 3:
		leds = &p.Hotkeys
	case 4:
		leds = &p.Softkeys
	}
	if leds == nil || n >= len(leds) {
		return false
	}
	leds[n] = on
	return true
}

func (p *Panel) setPot(kind byte, n, v int) bool {
	switch {
	case kind == 0 && n < len(p.Balance):
		p.Balance[n] = v
	case kind == 1 && n < len(p.Volume):
		p.Volume[n] = v
	case kind == 2 && n < len(p.Inputs):
		p.Inputs[n] = v
	default:
		return false
	}
	return true
}

// overlay writes text over s at col, padding or clipping to width. Bytes outside
// printable ASCII become '.', since the LCD's character set is unknown.
func overlay(s string, col int, text []byte, width int) string {
	b := bytes.Repeat([]byte{' '}, width)
	copy(b, s)
	for i, c := range text {
		if col+i >= width {
			break
		}
		if c < 0x20 || c > 0x7E {
			c = '.'
		}
		b[col+i] = c
	}
	return string(b)
}

// dmlData returns the front-panel message in m, if it carries one.
func dmlData(m rptp.Message) ([]byte, bool) {
	if len(m.Payload) < 2 || m.Payload[0]&0x3F != rptp.CmdDML {
		return nil, false
	}
	return m.Payload[1:], true
}
