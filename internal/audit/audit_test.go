package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditLoggerWritesAndRotates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.jsonl")
	logger, err := New(path, 220)
	if err != nil {
		t.Fatal(err)
	}
	defer logger.Close()

	for i := 0; i < 4; i++ {
		logger.Log(Entry{
			Tool:       "execute_command",
			Role:       "admin",
			ClientIP:   "203.0.113.10",
			Country:    "US",
			CFRay:      "abc123-WAW",
			DurationMs: 12,
			Status:     "ok",
		})
	}
	_ = logger.Close()

	cur, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cur), `"tool":"execute_command"`) || !strings.Contains(string(cur), `"cf_ray":"abc123-WAW"`) {
		t.Fatalf("unexpected audit entry: %s", cur)
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("expected rotated backup file audit.jsonl.1: %v", err)
	}
}

func TestNilAuditLoggerIsNoOp(t *testing.T) {
	var logger *Logger
	logger.Log(Entry{Tool: "noop"})
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
}
