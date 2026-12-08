package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var errBadAddress = errors.New("enter a valid IP address, such as 192.168.0.51")

// Entry is a codec saved in the phonebook. Its address identifies it.
type Entry struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	Location string `json:"location"`
	Contact  string `json:"contact"`
	Notes    string `json:"notes"`
	UDP      bool   `json:"udp"` // connect over UDP instead of TCP

	Hotkeys [4]Hotkey `json:"hotkeys"`
}

// Hotkey is how the user has set up a hotkey: what its mouse hint says when its light
// is on or off, and whether the codec lights it during calls. The codec doesn't say
// which hotkeys are already lit when the app connects, so the app must be told.
type Hotkey struct {
	Calls bool   `json:"calls"`
	Lit   string `json:"lit"`
	Unlit string `json:"unlit"`
}

// Phonebook is the saved codecs, by name, and the addresses of those stacked in the window.
type Phonebook struct {
	Entries []Entry  `json:"entries"`
	Stack   []string `json:"stack"`

	Connected []string `json:"connected"` // addresses to connect to on starting
}

// loadPhonebook reads the phonebook in dir. If there isn't one, it starts with
// the codec remembered by earlier versions.
func loadPhonebook(dir string) (Phonebook, error) {
	p := Phonebook{Entries: []Entry{}, Stack: []string{}}
	path := filepath.Join(dir, "phonebook.json")
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		var old struct{ Address string }
		if b, err := os.ReadFile(filepath.Join(dir, "config.json")); err == nil && json.Unmarshal(b, &old) == nil && old.Address != "" {
			if p.put("", Entry{Name: old.Address, Address: old.Address}) == nil {
				p.setStacked(p.Entries[0].Address, true)
			}
		}
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("could not read the codec list, %s: %w", path, err)
	}
	return p, nil
}

func (p Phonebook) save(dir string) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Replace the file in one step, so a crash can't leave half a phonebook.
	path := filepath.Join(dir, "phonebook.json")
	f, err := os.Create(path + ".tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync() // or a power cut could leave it empty
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (p Phonebook) clone() Phonebook {
	return Phonebook{slices.Clone(p.Entries), slices.Clone(p.Stack), slices.Clone(p.Connected)}
}

// network returns the network to reach a codec over.
func (p Phonebook) network(address string) string {
	if i := p.index(address); i >= 0 && p.Entries[i].UDP {
		return "udp"
	}
	return "tcp"
}

func (p Phonebook) index(address string) int {
	return slices.IndexFunc(p.Entries, func(e Entry) bool { return e.Address == address })
}

// put adds e, or replaces the entry whose address is old.
func (p *Phonebook) put(old string, e Entry) error {
	for _, s := range []*string{&e.Name, &e.Address, &e.Location, &e.Contact, &e.Notes} {
		*s = strings.TrimSpace(*s)
	}
	for i := range e.Hotkeys {
		h := &e.Hotkeys[i]
		h.Lit, h.Unlit = strings.TrimSpace(h.Lit), strings.TrimSpace(h.Unlit)
	}
	ip, err := netip.ParseAddr(e.Address)
	if err != nil {
		return errBadAddress
	}
	e.Address = ip.String()
	if e.Name == "" {
		return errors.New("enter a name")
	}
	if i := p.index(e.Address); i >= 0 && e.Address != old {
		return fmt.Errorf("%s is already in the codec list as %s", e.Address, p.Entries[i].Name)
	}
	if old == "" {
		p.Entries = append(p.Entries, e)
	} else {
		i := p.index(old)
		if i < 0 {
			return errors.New("that codec is no longer in the codec list")
		}
		p.Entries[i] = e
		if i := slices.Index(p.Stack, old); i >= 0 {
			p.Stack[i] = e.Address
		}
	}
	slices.SortStableFunc(p.Entries, func(a, b Entry) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return nil
}

func (p *Phonebook) remove(address string) {
	p.Entries = slices.DeleteFunc(p.Entries, func(e Entry) bool { return e.Address == address })
	p.setStacked(address, false)
}

// setStacked adds a codec to the bottom of the stack, or takes it off.
func (p *Phonebook) setStacked(address string, on bool) {
	i := slices.Index(p.Stack, address)
	switch {
	case on && i < 0 && p.index(address) >= 0:
		p.Stack = append(p.Stack, address)
	case !on && i >= 0:
		p.Stack = slices.Delete(p.Stack, i, i+1)
	}
	if !on {
		p.setConnected(address, false)
	}
}

// setConnected records whether to connect to a codec on starting.
func (p *Phonebook) setConnected(address string, on bool) {
	p.Connected = slices.DeleteFunc(p.Connected, func(a string) bool { return a == address })
	if on {
		p.Connected = append(p.Connected, address)
	}
}

// merge adds those entries that are valid and not already listed, returning how
// many it added.
func (p *Phonebook) merge(entries []Entry) int {
	n := 0
	for _, e := range entries {
		if p.put("", e) == nil {
			n++
		}
	}
	return n
}
