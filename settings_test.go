package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestSettings(t *testing.T) {
	a := &App{dir: t.TempDir()}
	a.SaveEntry("", Entry{Name: "a", Address: "10.0.0.1", UDP: true, Notes: "n", Hotkeys: [4]Hotkey{{Calls: true, Lit: "on air"}}})
	a.SaveEntry("", Entry{Name: "b", Address: "10.0.0.2"})
	a.SetStacked("10.0.0.2", true)
	book, _ := a.Phonebook()
	book.Connected = nil
	b, _ := json.Marshal(Settings{settingsApp, true, book})
	s, err := parseSettings(b)
	if err != nil || !s.AlertSounds || !reflect.DeepEqual(s.Phonebook, book) {
		t.Fatalf("got %+v, %v; want %+v", s, err, book)
	}

	stopped := false
	other := &App{dir: t.TempDir(), closing: map[string]chan struct{}{}, sessions: map[string]*session{"10.0.0.9": {stop: func() { stopped = true }}}}
	other.SaveEntry("", Entry{Name: "old", Address: "10.0.0.9"})
	if err := other.useSettings(s); err != nil {
		t.Fatal(err)
	}
	saved, _ := loadPhonebook(other.dir)
	if !stopped || len(saved.Entries) != 2 || len(saved.Stack) != 1 || len(saved.Connected) != 0 {
		t.Errorf("stopped %v, saved %+v", stopped, saved)
	}
	other.bookErr = os.ErrPermission
	other.sessions["10.0.0.1"] = &session{stop: func() { t.Error("disconnected though not imported") }}
	if other.useSettings(s) == nil {
		t.Error("no error")
	}
}

func TestBadSettings(t *testing.T) {
	for _, b := range []string{
		``, `{}`, `{"entries":[{"name":"a","address":"10.0.0.1"}]}`,
		`{"app":"Commander G3 Panel","entries":[{"name":"a","address":"oops"}]}`,
		`{"app":"Commander G3 Panel","entries":[{"name":"a","address":"10.0.0.1"},{"name":"b","address":"10.0.0.1"}]}`,
	} {
		if _, err := parseSettings([]byte(b)); err == nil {
			t.Errorf("accepted %s", b)
		}
	}
	s, err := parseSettings([]byte(`{"app":"Commander G3 Panel","stack":["10.0.0.1"],"connected":["10.0.0.1"]}`))
	if err != nil || len(s.Stack) != 0 || len(s.Connected) != 0 {
		t.Errorf("got %+v, %v", s, err)
	}
}
