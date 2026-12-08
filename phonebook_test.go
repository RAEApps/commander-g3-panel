package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPhonebook(t *testing.T) {
	dir := t.TempDir()
	a := &App{dir: dir, closing: map[string]chan struct{}{}, sessions: map[string]*session{}}
	check := func(what string, err error, ok bool) {
		t.Helper()
		if (err == nil) != ok {
			t.Errorf("%s: err = %v", what, err)
		}
	}
	check("add", a.SaveEntry("", Entry{Name: " Zoo ", Address: " 10.0.0.1 ", Notes: "rack 2"}), true)
	check("add second", a.SaveEntry("", Entry{Name: "arena", Address: "10.0.0.2"}), true)
	check("duplicate address", a.SaveEntry("", Entry{Name: "x", Address: "10.0.0.1"}), false)
	check("bad address", a.SaveEntry("", Entry{Name: "x", Address: "10.0.1"}), false)
	check("no name", a.SaveEntry("", Entry{Address: "10.0.0.3"}), false)
	check("edit missing", a.SaveEntry("10.0.0.9", Entry{Name: "x", Address: "10.0.0.9"}), false)
	check("stack", a.SetStacked("10.0.0.1", true), true)
	check("stack second", a.SetStacked("10.0.0.2", true), true)
	check("edit onto another", a.SaveEntry("10.0.0.1", Entry{Name: "Zoo", Address: "10.0.0.2"}), false)
	check("move", a.SaveEntry("10.0.0.1", Entry{Name: "Zoo", Address: "10.0.0.7", Contact: "Pat"}), true)

	a.sessions["10.0.0.7"] = &session{stop: func() {}}
	check("move while connected", a.SaveEntry("10.0.0.7", Entry{Name: "Zoo", Address: "10.0.0.8"}), false)
	check("switch to UDP while connected", a.SaveEntry("10.0.0.7", Entry{Name: "Zoo", Address: "10.0.0.7", UDP: true}), false)
	check("rename while connected", a.SaveEntry("10.0.0.7", Entry{Name: "Zoo 2", Address: "10.0.0.7", Hotkeys: [4]Hotkey{3: {Lit: " Connected "}}}), true)

	want := Phonebook{
		Entries: []Entry{{Name: "arena", Address: "10.0.0.2"}, {Name: "Zoo 2", Address: "10.0.0.7", Hotkeys: [4]Hotkey{3: {Lit: "Connected"}}}},
		Stack:   []string{"10.0.0.7", "10.0.0.2"},
	}
	if got, err := loadPhonebook(dir); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("saved %+v, %v; want %+v", got, err, want)
	}
	check("delete", a.DeleteEntry("10.0.0.7"), true)
	if a.sessions["10.0.0.7"] != nil || len(a.book.Entries) != 1 || len(a.book.Stack) != 1 {
		t.Errorf("after delete: %+v", a.book)
	}
}

func TestPhonebookStartsWithOldAddress(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"address":"10.0.0.1"}`), 0o644)
	p, err := loadPhonebook(dir)
	if err != nil || len(p.Entries) != 1 || len(p.Stack) != 1 || p.Stack[0] != "10.0.0.1" {
		t.Errorf("got %+v, %v", p, err)
	}
}

func TestDamagedPhonebookIsKept(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "phonebook.json")
	os.WriteFile(path, []byte("{oops"), 0o644)
	a := &App{dir: dir}
	a.book, a.bookErr = loadPhonebook(dir)
	if a.bookErr == nil || a.SaveEntry("", Entry{Name: "x", Address: "10.0.0.1"}) == nil {
		t.Error("damaged phonebook accepted")
	}
	if b, _ := os.ReadFile(path); string(b) != "{oops" {
		t.Errorf("file overwritten with %q", b)
	}
}

func TestMerge(t *testing.T) {
	var p Phonebook
	p.put("", Entry{Name: "a", Address: "10.0.0.1"})
	n := p.merge([]Entry{{Name: "other", Address: "10.0.0.1"}, {Name: "b", Address: "10.0.0.2", UDP: true}, {Name: "bad", Address: "x"}})
	if n != 1 || len(p.Entries) != 2 || p.Entries[0].Name != "a" || p.network("10.0.0.2") != "udp" || p.network("10.0.0.1") != "tcp" {
		t.Errorf("added %d: %+v", n, p)
	}
}

func TestLog(t *testing.T) {
	l := eventLog{dir: filepath.Join(t.TempDir(), "logs")}
	os.MkdirAll(l.dir, 0o755)
	old, other := filepath.Join(l.dir, "2020-01-01.log"), filepath.Join(l.dir, "notes.txt")
	os.WriteFile(old, nil, 0o644)
	os.WriteFile(other, nil, 0o644)
	if err := l.open(); err != nil {
		t.Fatal(err)
	}
	l.write("Arena (10.0.0.1)", "IP 1: Ringing")
	if _, err := os.Stat(old); err == nil {
		t.Error("old log kept")
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("deleted something that isn't a log")
	}
	files, _ := filepath.Glob(filepath.Join(l.dir, "*.log"))
	if len(files) != 1 {
		t.Fatalf("logs: %v", files)
	}
	if b, _ := os.ReadFile(files[0]); !strings.HasSuffix(string(b), "  Arena (10.0.0.1)  IP 1: Ringing\r\n") {
		t.Errorf("logged %q", b)
	}
}

func TestLogWhenLeftRunning(t *testing.T) {
	l := eventLog{dir: t.TempDir(), day: "2020-12-31"}
	old := filepath.Join(l.dir, "2020-01-01.log")
	os.WriteFile(old, nil, 0o644)
	l.write("a", "one\r\ntwo\x1b"+strings.Repeat("x", 5000))
	if _, err := os.Stat(old); err == nil {
		t.Error("old log kept after the date changed")
	}
	path := filepath.Join(l.dir, l.day+".log")
	b, _ := os.ReadFile(path)
	if strings.Count(string(b), "\n") != 1 || strings.Contains(string(b), "\x1b") || len(b) > 600 {
		t.Errorf("logged %d bytes: %.80q", len(b), b)
	}
	os.Truncate(path, maxLogSize)
	l.write("a", "too much")
	if info, _ := os.Stat(path); info.Size() != maxLogSize {
		t.Error("log grew past its limit")
	}
}

// A codec that takes time to stop mustn't hold up the others.
func TestDisconnectDoesNotBlockOthers(t *testing.T) {
	stopping, stop := make(chan struct{}), make(chan struct{})
	a := &App{dir: t.TempDir(), closing: map[string]chan struct{}{}, sessions: map[string]*session{
		"10.0.0.1": {stop: func() { close(stopping); <-stop }},
	}}
	done := make(chan struct{})
	go func() { a.Disconnect("10.0.0.1"); close(done) }()
	<-stopping
	if _, err := a.Phonebook(); err != nil { // hangs if blocked
		t.Error(err)
	}
	if _, err := a.Test("10.0.0.1", false); err == nil {
		t.Error("connected to a codec still being disconnected")
	}
	close(stop)
	<-done
	if len(a.closing) != 0 || len(a.sessions) != 0 {
		t.Error("session left behind")
	}
}

func TestFailedSaveKeepsConnection(t *testing.T) {
	a := &App{dir: t.TempDir()}
	a.SaveEntry("", Entry{Name: "a", Address: "10.0.0.1"})
	a.SetStacked("10.0.0.1", true)
	a.sessions = map[string]*session{"10.0.0.1": {stop: func() { t.Error("disconnected") }}}
	a.bookErr = os.ErrPermission
	if a.SetStacked("10.0.0.1", false) == nil || a.DeleteEntry("10.0.0.1") == nil {
		t.Error("no error")
	}
}

func TestRememberConnected(t *testing.T) {
	dir := t.TempDir()
	a := &App{dir: dir}
	a.SaveEntry("", Entry{Name: "a", Address: "10.0.0.1"})
	a.SaveEntry("", Entry{Name: "b", Address: "10.0.0.2"})
	for _, address := range []string{"10.0.0.1", "10.0.0.2", "10.0.0.1"} {
		a.SetStacked(address, true)
		a.remember(address, true)
	}
	a.shutdown(t.Context()) // closing the app isn't disconnecting
	if p, _ := loadPhonebook(dir); len(p.Connected) != 2 {
		t.Errorf("got %q", p.Connected)
	}
	a.Disconnect("10.0.0.1")
	a.SetStacked("10.0.0.2", false)
	if p, _ := loadPhonebook(dir); len(p.Connected) != 0 {
		t.Errorf("after disconnecting: %q", p.Connected)
	}
}
