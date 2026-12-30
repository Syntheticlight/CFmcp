package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const defaultMaxBytes int64 = 10 * 1024 * 1024

// Entry represents one redacted JSONL audit log entry.
// Raw command arguments, file contents, and tokens are never recorded.
type Entry struct {
	Timestamp  time.Time `json:"timestamp"`
	Tool       string    `json:"tool"`
	Role       string    `json:"role,omitempty"`
	ClientIP   string    `json:"client_ip,omitempty"`
	Country    string    `json:"country,omitempty"`
	CFRay      string    `json:"cf_ray,omitempty"`
	CFIdentity string    `json:"cf_identity,omitempty"`
	DurationMs int64     `json:"duration_ms"`
	Status     string    `json:"status"`
	Error      string    `json:"error,omitempty"`
}

// Logger writes JSONL audit records with size-based single-file rotation.
type Logger struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	file     *os.File
	size     int64
}

// New creates an audit logger at path. If path is empty, returns nil (no-op).
func New(path string, maxBytes int64) (*Logger, error) {
	if path == "" {
		return nil, nil
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	var size int64
	if err == nil {
		size = info.Size()
	}
	return &Logger{
		path:     path,
		maxBytes: maxBytes,
		file:     f,
		size:     size,
	}, nil
}

// Log writes one JSONL entry. Safe to call on a nil Logger.
func (l *Logger) Log(entry Entry) {
	if l == nil {
		return
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return
	}
	data = append(data, '\n')

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return
	}
	if l.size+int64(len(data)) > l.maxBytes && l.size > 0 {
		_ = l.file.Close()
		_ = os.Rename(l.path, l.path+".1")
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			l.file = nil
			return
		}
		l.file = f
		l.size = 0
	}
	n, err := l.file.Write(data)
	if err == nil {
		l.size += int64(n)
	}
}

// Close flushes and closes the audit log file. Safe to call on a nil Logger.
func (l *Logger) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}
