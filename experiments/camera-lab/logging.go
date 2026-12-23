package main

import (
	"io"
	"log"
	"os"
	"strings"
	"sync"
)

const maxBufferedLogLines = 200

type logRing struct {
	mu      sync.Mutex
	lines   []string
	partial string
}

func (r *logRing) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	text := r.partial + string(p)
	parts := strings.Split(text, "\n")
	r.partial = parts[len(parts)-1]
	for _, line := range parts[:len(parts)-1] {
		line = redactSecrets(strings.TrimSpace(line))
		if line == "" {
			continue
		}
		r.lines = append(r.lines, line)
		if len(r.lines) > maxBufferedLogLines {
			r.lines = r.lines[len(r.lines)-maxBufferedLogLines:]
		}
	}
	return len(p), nil
}

func (r *logRing) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.lines...)
}

var appLogs = &logRing{}

func setupLogCapture() {
	log.SetOutput(io.MultiWriter(os.Stderr, appLogs))
}

func recentLogs() []string {
	return appLogs.Lines()
}
