package logger

import (
	"encoding/json"
	"io"
	"os"
	"time"
)

// AccessLog represents a structured access log entry.
type AccessLog struct {
	Timestamp    string `json:"timestamp"`
	RequestID    string `json:"request_id,omitempty"`
	ClientIP     string `json:"client_ip"`
	Method       string `json:"method"`
	Path         string `json:"path"`
	StatusCode   int    `json:"status_code"`
	LatencyMS    int64  `json:"latency_ms"`
	Route        string `json:"route,omitempty"`
	Service      string `json:"service,omitempty"`
	UserAgent    string `json:"user_agent,omitempty"`
	CacheResult  string `json:"cache_result,omitempty"`  // "HIT" | "MISS" | ""
	BytesSent    int    `json:"bytes_sent,omitempty"`
}

// Logger writes structured JSON access logs.
type Logger struct {
	out io.Writer
}

// New creates a new Logger writing to the given writer (defaults to os.Stdout).
func New(out io.Writer) *Logger {
	if out == nil {
		out = os.Stdout
	}
	return &Logger{out: out}
}

// Log emits a structured JSON log entry.
func (l *Logger) Log(entry *AccessLog) {
	if entry.Timestamp == "" {
		entry.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return
	}
	_, _ = l.out.Write(append(data, '\n'))
}
