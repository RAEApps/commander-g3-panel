package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const settingsApp = "Commander G3 Panel" // marks a settings file

// Settings is everything the user has set up, as saved in a settings file.
type Settings struct {
	App         string `json:"app"`
	AlertSounds bool   `json:"alertSounds"` // kept by the page
	Phonebook
}

// ExportSettings saves the settings to a file the user picks, returning what it did.
func (a *App) ExportSettings(alertSounds bool) (string, error) {
	book, err := a.Phonebook()
	if err != nil {
		return "", err
	}
	book.Connected = nil // a codec takes one controller, so another PC mustn't connect by itself
	path, err := a.export("Export settings", "commander-g3-panel-settings.json", Settings{settingsApp, alertSounds, book})
	if err != nil || path == "" {
		return "", err
	}
	return "Settings exported.", nil
}

// ImportSettings replaces the settings with those in a file the user picks, after
// disconnecting from all codecs. It returns nil if they cancel.
func (a *App) ImportSettings() (*Settings, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Import settings", Filters: jsonFiles})
	if err != nil || path == "" {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s, err := parseSettings(b)
	if err != nil {
		return nil, err
	}
	old, err := a.Phonebook()
	if err != nil {
		return nil, err
	}
	msg := fmt.Sprintf("This disconnects from all codecs and replaces your settings. Your codec list has %d; the file's has %d.", len(old.Entries), len(s.Entries))
	if names := a.inCall(); len(names) > 0 {
		msg += "\n\nIn a call: " + strings.Join(names, ", ") + "."
	}
	answer, err := runtime.MessageDialog(a.ctx, runtime.MessageDialogOptions{
		Type: runtime.QuestionDialog, Title: "Import settings", Message: msg + "\n\nAre you sure?", DefaultButton: "No"})
	if err != nil || answer != "Yes" {
		return nil, err
	}
	if err := a.useSettings(s); err != nil {
		return nil, err
	}
	return &s, nil
}

// useSettings saves the settings, then disconnects from all codecs.
func (a *App) useSettings(s Settings) error {
	a.mu.Lock()
	err := a.edit(func(b *Phonebook) error { *b = s.Phonebook.clone(); return nil })
	a.mu.Unlock()
	if err == nil {
		a.disconnectAll()
	}
	return err
}

// parseSettings reads and checks a settings file.
func parseSettings(b []byte) (Settings, error) {
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil || s.App != settingsApp {
		return s, errors.New("that isn't a settings file; to import a codec list, click Codecs, then Import")
	}
	book := Phonebook{Entries: []Entry{}, Stack: []string{}}
	for _, e := range s.Entries {
		if err := book.put("", e); err != nil {
			return s, fmt.Errorf("codec %q in that file: %w", e.Name, err)
		}
	}
	for _, address := range s.Stack {
		book.setStacked(address, true)
	}
	s.Phonebook = book
	return s, nil
}
