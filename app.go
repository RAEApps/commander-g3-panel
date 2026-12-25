package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"tieline-commander/codec"
	"tieline-commander/rptp"
)

//go:embed wails.json
var wailsConfig []byte

// App is the Wails backend. Codecs are identified by their IP address.
type App struct {
	ctx context.Context

	mu       sync.Mutex
	dir      string // holds the phonebook
	book     Phonebook
	bookErr  error // why the phonebook couldn't be loaded
	sessions map[string]*session
	closing  map[string]chan struct{} // connections being stopped; closed when done
	log      eventLog
}

// session is a running connection to a codec.
type session struct {
	client *codec.Client
	stop   func() // stops the connection and waits for it
}

func newApp() *App {
	a := &App{sessions: map[string]*session{}, closing: map[string]chan struct{}{}}
	dir, err := os.UserConfigDir()
	if err != nil {
		a.bookErr = err
		return a
	}
	a.dir = filepath.Join(dir, "TielineCommander") // the app's old name, so saved codecs carry over
	a.book, a.bookErr = loadPhonebook(a.dir)
	a.log.dir = filepath.Join(a.dir, "logs")
	a.log.open() // if it fails, so will writing, which mustn't stop the app
	return a
}

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

// beforeClose asks before closing the window on calls, reporting whether to keep
// it open.
func (a *App) beforeClose(ctx context.Context) bool {
	names := a.inCall()
	if len(names) == 0 {
		return false
	}
	answer, err := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
		Type:          runtime.QuestionDialog,
		Title:         appTitle,
		Message:       "In a call: " + strings.Join(names, ", ") + ". Are you sure you want to close?",
		DefaultButton: "No",
	})
	return err == nil && answer != "Yes"
}

// inCall returns the names of the connected codecs that are in calls.
func (a *App) inCall() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var names []string
	for _, e := range a.book.Entries {
		if s := a.sessions[e.Address]; s != nil && s.client.InCall() {
			names = append(names, e.Name)
		}
	}
	return names
}

func (a *App) shutdown(context.Context) { a.disconnectAll() }

func (a *App) disconnectAll() {
	a.mu.Lock()
	addresses := slices.Collect(maps.Keys(a.sessions))
	a.mu.Unlock()
	var wg sync.WaitGroup
	for _, address := range addresses {
		wg.Go(func() { a.disconnect(address) })
	}
	wg.Wait()
}

// secondCopy shows the window when the app is started again.
func (a *App) secondCopy(options.SecondInstanceData) {
	if a.ctx != nil {
		runtime.WindowUnminimise(a.ctx)
		runtime.Show(a.ctx)
	}
}

// Phonebook returns the saved codecs.
func (a *App) Phonebook() (Phonebook, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.book.clone(), a.bookErr
}

// edit changes the phonebook and saves it. a.mu must be held.
func (a *App) edit(f func(*Phonebook) error) error {
	if a.bookErr != nil {
		return a.bookErr // don't overwrite a file we couldn't read
	}
	b := a.book.clone()
	if err := f(&b); err != nil {
		return err
	}
	if err := b.save(a.dir); err != nil {
		return err
	}
	a.book = b
	return nil
}

// SaveEntry adds e to the phonebook, or replaces the entry whose address is old.
func (a *App) SaveEntry(old string, e Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.edit(func(b *Phonebook) error {
		if err := b.put(old, e); err != nil {
			return err
		}
		if a.sessions[old] != nil && (b.index(old) < 0 || b.network(old) != a.book.network(old)) {
			return errors.New("disconnect from this codec before changing its IP address or connection type")
		}
		return nil
	})
}

// DeleteEntry disconnects from a codec and removes it from the phonebook.
func (a *App) DeleteEntry(address string) error {
	a.mu.Lock()
	err := a.edit(func(b *Phonebook) error { b.remove(address); return nil })
	a.mu.Unlock()
	if err == nil {
		a.disconnect(address)
	}
	return err
}

// SetStacked shows a codec in the window, or disconnects from it and hides it.
func (a *App) SetStacked(address string, on bool) error {
	a.mu.Lock()
	err := a.edit(func(b *Phonebook) error { b.setStacked(address, on); return nil })
	a.mu.Unlock()
	if err == nil && !on {
		a.disconnect(address)
	}
	return err
}

// Connect starts monitoring a codec in the phonebook.
func (a *App) Connect(address string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	// The codec takes one controller at a time, so let any old connection finish.
	for a.closing[address] != nil {
		done := a.closing[address]
		a.mu.Unlock()
		<-done
		a.mu.Lock()
	}
	i := a.book.index(address)
	if i < 0 {
		return errors.New("that codec is not in the codec list")
	}
	if a.sessions[address] != nil {
		return nil
	}
	a.remember(address, true)
	ctx, cancel := context.WithCancel(a.ctx)
	client := codec.New(a.book.network(address), net.JoinHostPort(address, rptp.DefaultPort))
	name := fmt.Sprintf("%s (%s)", a.book.Entries[i].Name, address)
	client.OnEvent(func(text string) { a.log.write(name, text) })
	var wg sync.WaitGroup
	wg.Go(func() { client.Run(ctx) })
	wg.Go(func() { a.publish(ctx, address, client) })
	a.sessions[address] = &session{client, func() {
		client.Finish(2 * time.Second)
		cancel()
		wg.Wait()
	}}
	return nil
}

// publish sends a codec's state changes to the UI, at most 20 times a second.
func (a *App) publish(ctx context.Context, address string, client *codec.Client) {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if s, changed := client.Changed(); changed {
				runtime.EventsEmit(a.ctx, "state", address, s)
			}
		}
	}
}

// Disconnect stops monitoring a codec.
func (a *App) Disconnect(address string) {
	a.mu.Lock()
	a.remember(address, false)
	a.mu.Unlock()
	a.disconnect(address)
}

// remember saves whether to connect to a codec on starting. If that can't be saved
// it doesn't matter enough to stop the user. a.mu must be held.
func (a *App) remember(address string, on bool) {
	a.edit(func(b *Phonebook) error { b.setConnected(address, on); return nil })
}

// DismissDrops clears a codec's dropped call alert.
func (a *App) DismissDrops(address string) error {
	c, err := a.client(address)
	if err != nil {
		return err
	}
	c.DismissDrops()
	return nil
}

// DismissBuzz clears a codec's buzzer alert.
func (a *App) DismissBuzz(address string) error {
	c, err := a.client(address)
	if err != nil {
		return err
	}
	c.DismissBuzz()
	return nil
}

// disconnect stops a codec's connection, if any. It can take a while, so a.mu must not
// be held, lest it hold up the other codecs.
func (a *App) disconnect(address string) {
	a.mu.Lock()
	s := a.sessions[address]
	if s == nil {
		a.mu.Unlock()
		return
	}
	done := make(chan struct{})
	delete(a.sessions, address)
	a.closing[address] = done
	a.mu.Unlock()

	s.stop()

	a.mu.Lock()
	delete(a.closing, address)
	a.mu.Unlock()
	close(done)
}

func (a *App) client(address string) (*codec.Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.sessions[address]; s != nil {
		return s.client, nil
	}
	return nil, errors.New("not connected")
}

// SetControl allows or forbids key presses on a codec.
func (a *App) SetControl(address string, on bool) error {
	c, err := a.client(address)
	if err != nil {
		return err
	}
	return c.SetControl(on)
}

// Press presses and releases a front-panel key on a codec.
func (a *App) Press(address, key string) error {
	c, err := a.client(address)
	if err != nil {
		return err
	}
	return c.Press(key)
}

// Hold presses a front-panel button on a codec until Release.
func (a *App) Hold(address, key string) error {
	c, err := a.client(address)
	if err != nil {
		return err
	}
	return c.Hold(key)
}

// Release releases a button held on a codec.
func (a *App) Release(address, key string) error {
	c, err := a.client(address)
	if err != nil {
		return err
	}
	c.Release(key)
	return nil
}

// SetKnob moves a codec's headphone "volume" or "balance" knob.
func (a *App) SetKnob(address, knob string, value int) error {
	c, err := a.client(address)
	if err != nil {
		return err
	}
	return c.SetKnob(knob, value)
}

// Test connects briefly to a codec and returns its model.
func (a *App) Test(address string, udp bool) (string, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(address))
	if err != nil {
		return "", errBadAddress
	}
	a.mu.Lock()
	open := a.sessions[ip.String()] != nil || a.closing[ip.String()] != nil
	a.mu.Unlock()
	if open {
		return "", errors.New("that codec is already connected in this window")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 7*time.Second)
	network := "tcp"
	if udp {
		network = "udp"
	}
	client := codec.New(network, net.JoinHostPort(ip.String(), rptp.DefaultPort))
	var wg sync.WaitGroup
	wg.Go(func() { client.Run(ctx) })
	defer wg.Wait()
	defer cancel()
	for ctx.Err() == nil {
		switch s, _ := client.Changed(); {
		case s.DeviceID != "":
			return s.DeviceID, nil
		case s.Status == codec.Retrying:
			return "", errors.New(s.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return "", errors.New("no answer")
}

// Version returns the app's version.
func (a *App) Version() string {
	var c struct {
		Info struct{ ProductVersion string }
	}
	json.Unmarshal(wailsConfig, &c)
	return c.Info.ProductVersion
}

// OpenLogs opens the log folder in Explorer.
func (a *App) OpenLogs() error {
	return exec.Command("explorer", a.log.dir).Start()
}

var jsonFiles = []runtime.FileFilter{{DisplayName: "Codec list (*.json)", Pattern: "*.json"}}

// Export saves the codec list to a file the user picks, returning what it did.
func (a *App) Export() (string, error) {
	book, err := a.Phonebook()
	if err != nil {
		return "", err
	}
	book.Stack, book.Connected = nil, nil // which codecs are in use is this PC's business
	path, err := a.export("Export codecs", "tieline-codecs.json", book)
	if err != nil || path == "" {
		return "", err
	}
	return fmt.Sprintf("Exported %d.", len(book.Entries)), nil
}

// export saves v to a file the user picks, returning its path, or "" if they cancel.
func (a *App) export(title, name string, v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: title, DefaultFilename: name, Filters: jsonFiles})
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, b, 0o644)
}

// Import adds codecs from a file the user picks, returning what it did.
func (a *App) Import() (string, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Import codecs", Filters: jsonFiles})
	if err != nil || path == "" {
		return "", err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var book Phonebook
	if err := json.Unmarshal(b, &book); err != nil || len(book.Entries) == 0 {
		return "", errors.New("that file isn't a codec list")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var n int
	if err := a.edit(func(b *Phonebook) error { n = b.merge(book.Entries); return nil }); err != nil {
		return "", err
	}
	msg := fmt.Sprintf("Added %d.", n)
	if skipped := len(book.Entries) - n; skipped > 0 {
		msg += fmt.Sprintf(" Skipped %d already listed or invalid.", skipped)
	}
	return msg, nil
}
