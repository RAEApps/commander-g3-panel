package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"tieline-commander/codec"
	"tieline-commander/rptp"
)

const version = "2026.12.0"

// App is the Wails backend. Codecs are identified by their IP address.
type App struct {
	ctx context.Context

	mu       sync.Mutex
	dir      string // holds the phonebook
	book     Phonebook
	bookErr  error // why the phonebook couldn't be loaded
	sessions map[string]*session
}

// session is a running connection to a codec.
type session struct {
	client *codec.Client
	stop   func() // stops the connection and waits for it
}

func newApp() *App {
	a := &App{sessions: map[string]*session{}}
	dir, err := os.UserConfigDir()
	if err != nil {
		a.bookErr = err
		return a
	}
	a.dir = filepath.Join(dir, "TielineCommander")
	a.book, a.bookErr = loadPhonebook(a.dir)
	return a
}

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

func (a *App) shutdown(context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for address := range a.sessions {
		a.disconnect(address)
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
		if a.sessions[old] != nil && b.index(old) < 0 {
			return errors.New("disconnect from this codec before changing its IP address")
		}
		return nil
	})
}

// DeleteEntry disconnects from a codec and removes it from the phonebook.
func (a *App) DeleteEntry(address string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.disconnect(address)
	return a.edit(func(b *Phonebook) error { b.remove(address); return nil })
}

// SetStacked shows a codec in the window, or disconnects from it and hides it.
func (a *App) SetStacked(address string, on bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !on {
		a.disconnect(address)
	}
	return a.edit(func(b *Phonebook) error { b.setStacked(address, on); return nil })
}

// Connect starts monitoring a codec in the phonebook.
func (a *App) Connect(address string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.book.index(address) < 0 {
		return errors.New("that codec is not in the codec list")
	}
	if a.sessions[address] != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(a.ctx)
	client := codec.New(net.JoinHostPort(address, rptp.DefaultPort))
	var wg sync.WaitGroup
	wg.Go(func() { client.Run(ctx) })
	wg.Go(func() { a.publish(ctx, address, client) })
	a.sessions[address] = &session{client, func() {
		if client.Holding() {
			client.SetControl(false)
			time.Sleep(400 * time.Millisecond) // let the releases go out
		}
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
	defer a.mu.Unlock()
	a.disconnect(address)
}

func (a *App) disconnect(address string) {
	if s := a.sessions[address]; s != nil {
		s.stop()
		delete(a.sessions, address)
	}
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
func (a *App) Test(address string) (string, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(address))
	if err != nil {
		return "", errBadAddress
	}
	a.mu.Lock()
	open := a.sessions[ip.String()] != nil
	a.mu.Unlock()
	if open {
		return "", errors.New("that codec is already connected in this window")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 7*time.Second)
	client := codec.New(net.JoinHostPort(ip.String(), rptp.DefaultPort))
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
func (a *App) Version() string { return version }
