package main

import (
	"context"
	"encoding/json"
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

// App is the Wails backend.
type App struct {
	ctx context.Context

	mu     sync.Mutex
	stop   func()        // stops the current monitor and waits for it; nil when idle
	client *codec.Client // nil when idle
}

type config struct {
	Address string `json:"address"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "TielineCommander", "config.json"), err
}

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

func (a *App) shutdown(context.Context) { a.Disconnect() }

// SavedAddress returns the last codec address used, if any.
func (a *App) SavedAddress() string {
	var c config
	if path, err := configPath(); err == nil {
		if b, err := os.ReadFile(path); err == nil {
			json.Unmarshal(b, &c)
		}
	}
	return c.Address
}

func saveAddress(addr string) error {
	path, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(config{addr})
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// Connect starts monitoring the codec at the given IP address.
func (a *App) Connect(address string) error {
	ip, err := netip.ParseAddr(strings.TrimSpace(address))
	if err != nil {
		return errors.New("enter a valid IP address, such as 192.168.0.51")
	}
	a.Disconnect()
	if err := saveAddress(ip.String()); err != nil {
		runtime.LogWarning(a.ctx, "could not save address: "+err.Error())
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	ctx, cancel := context.WithCancel(a.ctx)
	client := codec.New(net.JoinHostPort(ip.String(), rptp.DefaultPort))
	var wg sync.WaitGroup
	wg.Go(func() { client.Run(ctx) })
	wg.Go(func() { a.publish(ctx, client) })
	a.stop = func() {
		cancel()
		wg.Wait()
	}
	a.client = client
	return nil
}

// publish sends state changes to the UI, at most 20 times a second.
func (a *App) publish(ctx context.Context, client *codec.Client) {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if s, changed := client.Changed(); changed {
				runtime.EventsEmit(a.ctx, "state", s)
			}
		}
	}
}

// Disconnect stops monitoring.
func (a *App) Disconnect() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stop != nil {
		a.stop()
		a.stop, a.client = nil, nil
	}
}

func (a *App) current() (*codec.Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.client == nil {
		return nil, errors.New("not connected")
	}
	return a.client, nil
}

// SetControl allows or forbids key presses.
func (a *App) SetControl(on bool) error {
	c, err := a.current()
	if err != nil {
		return err
	}
	return c.SetControl(on)
}

// Press presses and releases a front-panel key.
func (a *App) Press(key string) error {
	c, err := a.current()
	if err != nil {
		return err
	}
	return c.Press(key)
}

// Dial calls number on the named line.
func (a *App) Dial(line, number string) error {
	c, err := a.current()
	if err != nil {
		return err
	}
	return c.Dial(line, number)
}

// HangUp ends the call on the named line.
func (a *App) HangUp(line string) error {
	c, err := a.current()
	if err != nil {
		return err
	}
	return c.HangUp(line)
}
