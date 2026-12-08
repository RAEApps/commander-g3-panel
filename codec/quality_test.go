package codec

import (
	"strings"
	"testing"
	"time"
)

func TestQualityReadings(t *testing.T) {
	for row, want := range map[string]string{
		" IP1    48.0 S99R99 ": "IP 1 S99 R99", // from the test codec
		"[IP1> 48.0 L96R92 ]":  "IP 1 L96 R92", // from the manuals
		"[POTS2> 28.8 L91R89]": "POTS 2 L91 R89",
		"[POTS1< Enter#     ]": "",
		"[IP1 Setup         ]": "",
		"[IP1> 48.0 L9 R92  ]": "",
	} {
		p := newPanel()
		p.LCD[2] = row
		var got []string
		for name, r := range p.qualities() {
			got = append(got, name, r[0], r[1])
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q: got %q, want %q", row, s, want)
		}
	}
}

func TestQualityAlerts(t *testing.T) {
	const good, bad, menu = "IP1    48.0 S99R99", "IP1    48.0 S99R42", "[IP1 Setup         ]"
	type step struct {
		row     string
		seconds int
		poor    bool // after them
	}
	for name, steps := range map[string][]step{
		"good":                   {{good, 60, false}},
		"dip":                    {{good, 5, false}, {bad, 9, false}, {good, 5, false}, {bad, 9, false}},
		"poor":                   {{good, 5, false}, {bad, 12, true}},
		"recovers":               {{bad, 12, true}, {good, 9, true}, {good, 3, false}},
		"still poor":             {{bad, 12, true}, {good, 5, true}, {bad, 5, true}, {good, 9, true}},
		"redrawn":                {{bad, 6, false}, {"", 1, false}, {bad, 6, true}},
		"interrupted by menu":    {{bad, 6, false}, {menu, 20, false}, {bad, 6, false}},
		"poor, then in menus":    {{bad, 12, true}, {menu, 60, true}},
		"phone line's limit":     {{"POTS1> 28.8 L35R40", 30, false}},
		"phone line under limit": {{"POTS1> 28.8 L35R20", 30, true}},
	} {
		var s Snapshot
		s.Lines = newLines([]byte{2, 1, 0, 0, 0, 2})
		for i := range s.Lines {
			s.Lines[i].State = "Connected"
		}
		now := time.Now()
		for i, st := range steps {
			s.Panel.LCD[2] = st.row
			for range st.seconds {
				now = now.Add(time.Second)
				s.checkQuality(now)
			}
			var poor bool
			for _, l := range s.Lines {
				poor = poor || l.Poor
			}
			if poor != st.poor {
				t.Errorf("%s: step %d: poor = %v", name, i, poor)
			}
		}
	}
}

func TestQualityClearedAfterCall(t *testing.T) {
	var s Snapshot
	s.Lines = newLines([]byte{2, 0, 0, 0, 0, 1})
	s.Lines[0].State = "Connected"
	s.Panel.LCD[1] = "IP1    48.0 S10R99"
	now := time.Now()
	s.checkQuality(now)
	if !s.checkQuality(now.Add(qualityTime)) || !s.Lines[0].Poor || s.Lines[0].Quality != "S10 R99" {
		t.Errorf("in call: %+v", s.Lines[0])
	}
	if s.checkQuality(now.Add(qualityTime)) {
		t.Error("changed with nothing new")
	}
	s.Lines[0].State = "Idle"
	if !s.checkQuality(now.Add(qualityTime)) || s.Lines[0].Poor || s.Lines[0].Quality != "" {
		t.Errorf("after call: %+v", s.Lines[0])
	}
	if len(s.Events) != 1 || s.Events[0].Text != "IP 1: quality poor (S10 R99)" {
		t.Errorf("logged %+v", s.Events)
	}
}
