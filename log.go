package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const logDays = 90 // how long logs are kept

// eventLog records codec events in one file a day.
type eventLog struct {
	mu  sync.Mutex
	dir string
}

func (l *eventLog) write(codec, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	f, err := os.OpenFile(filepath.Join(l.dir, now.Format(time.DateOnly)+".log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return // logging mustn't get in the way of running the codecs
	}
	defer f.Close()
	fmt.Fprintf(f, "%s  %s  %s\r\n", now.Format("2006-01-02 15:04:05.000"), codec, text)
}

// open creates the log directory and deletes old logs.
func (l *eventLog) open() error {
	if err := os.MkdirAll(l.dir, 0o755); err != nil {
		return err
	}
	files, _ := filepath.Glob(filepath.Join(l.dir, "????-??-??.log"))
	for _, f := range files {
		day, err := time.Parse(time.DateOnly, filepath.Base(f)[:len(time.DateOnly)])
		if err == nil && time.Since(day) > logDays*24*time.Hour {
			os.Remove(f)
		}
	}
	return nil
}
