package codec

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

const (
	qualityTime  = 10 * time.Second // how long quality must be poor, or good again, to count
	qualityStale = 3 * time.Second  // how long a reading lasts once off the screen
)

// qualityText matches a call on the codec's screen, such as "[IP1> 48.0 L96R92 ]".
// The readings, in percent, are for each direction. Some firmware shows S for L.
var qualityText = regexp.MustCompile(`^[\[ ]?(POTS|ISDN|GSM|IP)(\d)\D.*([LS]\d\d) ?(R\d\d)\D*$`)

// poorBelow returns the quality under which a call is poor, going by Tieline's manuals.
func poorBelow(kind byte) int {
	if lineTypes[kind] == "POTS" {
		return 30
	}
	return 70
}

// qualities returns the readings on the codec's screen, by line name.
func (p *Panel) qualities() map[string][2]string {
	q := map[string][2]string{}
	for _, row := range p.LCD {
		if m := qualityText.FindStringSubmatch(row); m != nil {
			q[m[1]+" "+m[2]] = [2]string{m[3], m[4]}
		}
	}
	return q
}

// checkQuality updates the lines' call quality, reporting whether any changed. It
// comes from the screen, so is unknown while the codec's menus are in use.
func (s *Snapshot) checkQuality(now time.Time) (changed bool) {
	readings := s.Panel.qualities()
	for i := range s.Lines {
		l := &s.Lines[i]
		quality, poor := l.Quality, l.Poor
		r, ok := readings[l.Name]
		switch {
		case l.State != stateNames[stateConnected]:
			l.Quality, l.Poor, l.qualityTurned = "", false, time.Time{}
		case ok:
			l.Quality, l.qualitySeen = r[0]+" "+r[1], now
			a, _ := strconv.Atoi(r[0][1:])
			b, _ := strconv.Atoi(r[1][1:])
			bad := min(a, b) < poorBelow(l.kind)
			switch {
			case bad == l.Poor:
				l.qualityTurned = time.Time{}
			case l.qualityTurned.IsZero():
				l.qualityTurned = now
			case now.Sub(l.qualityTurned) >= qualityTime:
				l.Poor, l.qualityTurned = bad, time.Time{}
				word := "good again"
				if bad {
					word = "poor"
				}
				s.addEvent(fmt.Sprintf("%s: quality %s (%s)", l.Name, word, l.Quality))
			}
		case now.Sub(l.qualitySeen) > qualityStale:
			l.Quality, l.qualityTurned = "", time.Time{}
		}
		changed = changed || l.Quality != quality || l.Poor != poor
	}
	return changed
}

func (c *Client) checkQuality() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.snap.checkQuality(time.Now()) {
		c.dirty = true
	}
}
