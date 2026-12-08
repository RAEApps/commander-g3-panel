package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	logDays    = 90       // how long logs are kept
	maxLogSize = 20 << 20 // of a day's log
	maxLogText = 500      // of one event, in characters
)

// eventLog records codec events in one file a day.
type eventLog struct {
	mu  sync.Mutex
	dir string
	day string // when old logs were last deleted
}

func (l *eventLog) write(codec, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if day := now.Format(time.DateOnly); day != l.day {
		l.day = day
		l.prune()
	}
	f, err := os.OpenFile(filepath.Join(l.dir, now.Format(time.DateOnly)+".log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return // logging mustn't get in the way of running the codecs
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || info.Size() >= maxLogSize {
		return
	}
	fmt.Fprintf(f, "%s  %s  %s\r\n", now.Format("2006-01-02 15:04:05.000"), oneLine(codec), oneLine(text))
}

// oneLine makes text from a codec safe to log, so that it can't pass for other events.
func oneLine(s string) string {
	r := []rune(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, s))
	return string(r[:min(len(r), maxLogText)])
}

// open creates the log directory.
func (l *eventLog) open() error {
	l.prune()
	return os.MkdirAll(l.dir, 0o755)
}

// prune deletes old logs.
func (l *eventLog) prune() {
	files, _ := filepath.Glob(filepath.Join(l.dir, "????-??-??.log"))
	for _, f := range files {
		day, err := time.Parse(time.DateOnly, filepath.Base(f)[:len(time.DateOnly)])
		if err == nil && time.Since(day) > logDays*24*time.Hour {
			os.Remove(f)
		}
	}
}
