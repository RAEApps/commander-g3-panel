package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPhonebook(t *testing.T) {
	dir := t.TempDir()
	a := &App{dir: dir, sessions: map[string]*session{}}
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
	check("rename while connected", a.SaveEntry("10.0.0.7", Entry{Name: "Zoo 2", Address: "10.0.0.7"}), true)

	want := Phonebook{
		Entries: []Entry{{Name: "arena", Address: "10.0.0.2"}, {Name: "Zoo 2", Address: "10.0.0.7"}},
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
