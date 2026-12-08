package codec

import "tieline-commander/rptp"

const (
	dmlEncoder = 4
	dmlPress   = 5
	dmlRelease = 6

	buttonKeypad  = 0
	buttonInput   = 1
	buttonCue     = 2
	buttonHotkey  = 3
	buttonSoftkey = 4
	buttonPPM     = 6

	potBalance = 0
	potVolume  = 1
)

type button struct{ kind, n byte }

// buttons are the front-panel buttons. The input and talkback ones change audio.
var buttons = map[string]button{
	"0": {buttonKeypad, 0}, "1": {buttonKeypad, 1}, "2": {buttonKeypad, 2}, "3": {buttonKeypad, 3},
	"4": {buttonKeypad, 4}, "5": {buttonKeypad, 5}, "6": {buttonKeypad, 6}, "7": {buttonKeypad, 7},
	"8": {buttonKeypad, 8}, "9": {buttonKeypad, 9}, "*": {buttonKeypad, 10}, "#": {buttonKeypad, 11},
	"enter": {buttonKeypad, 12}, "clear": {buttonKeypad, 13}, "answer": {buttonKeypad, 14},
	"hangup": {buttonKeypad, 15}, "memory": {buttonKeypad, 16}, "store": {buttonKeypad, 17},
	"f1": {buttonKeypad, 18}, "f2": {buttonKeypad, 19}, "wheel": {buttonKeypad, 20},
	"soft1": {buttonSoftkey, 0}, "soft2": {buttonSoftkey, 1}, "soft3": {buttonSoftkey, 2}, "soft4": {buttonSoftkey, 3},
	"hot1": {buttonHotkey, 0}, "hot2": {buttonHotkey, 1}, "hot3": {buttonHotkey, 2}, "hot4": {buttonHotkey, 3},
	"input1": {buttonInput, 0}, "input2": {buttonInput, 1}, "input3": {buttonInput, 2}, "input4": {buttonInput, 3},
	"talkback": {buttonCue, 0}, "ppm": {buttonPPM, 0},
}

// keyMessages returns the payloads that press and release a key.
func keyMessages(key string) ([][]byte, bool) {
	const dml = rptp.OpExec | rptp.CmdDML
	switch key {
	case "wheel+":
		return [][]byte{{dml, dmlEncoder, 1}}, true
	case "wheel-":
		return [][]byte{{dml, dmlEncoder, 0xFF}}, true
	}
	b, ok := buttons[key]
	if !ok {
		return nil, false
	}
	return [][]byte{b.message(dmlPress), b.message(dmlRelease)}, true
}

func (b button) message(op byte) []byte {
	return []byte{rptp.OpExec | rptp.CmdDML, op, b.n<<3 | b.kind}
}
