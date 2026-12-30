package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestResolveShell(t *testing.T) {
	bin, flag := resolveShell()
	if bin == "" || flag == "" {
		t.Fatalf("resolveShell returned empty values: bin=%q, flag=%q", bin, flag)
	}

	if strings.Contains(bin, "cmd.exe") {
		if flag != "/c" {
			t.Errorf("expected /c for cmd.exe, got %s", flag)
		}
	} else {
		if flag != "-c" {
			t.Errorf("expected -c for unix shells, got %s", flag)
		}
	}
}

func TestCappedBufferBoundedMemory(t *testing.T) {
	buf := newCappedBuffer(8)
	n, err := buf.Write([]byte("123456789012345"))
	if err != nil {
		t.Fatalf("unexpected write error: %v", err)
	}
	if n != 15 {
		t.Fatalf("writer must report full child-process write length, got %d", n)
	}
	if got := buf.String(); got != "12345678" {
		t.Fatalf("expected only capped bytes to be retained, got %q", got)
	}
	if !buf.Truncated() {
		t.Fatal("expected buffer to report truncation")
	}
}

func TestCommandRejectsExcessivePositiveTimeout(t *testing.T) {
	tmpDir := t.TempDir()
	mcpSrv := server.NewMCPServer("test-timeout", "2.0.0")
	RegisterCommandTool(mcpSrv, tmpDir, 5*time.Second)

	tool := mcpSrv.GetTool("execute_command")
	req := mcp.CallToolRequest{}
	req.Params.Name = "execute_command"
	req.Params.Arguments = map[string]any{
		"command":         "echo should-not-run",
		"timeout_seconds": MaxExecTimeout.Seconds() + 1,
	}

	res, err := tool.Handler(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected handler error: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected excessive timeout to be rejected")
	}
}

func TestCommandRejectsUnsupportedShell(t *testing.T) {
	tmpDir := t.TempDir()
	mcpSrv := server.NewMCPServer("test-shell", "2.0.0")
	RegisterCommandTool(mcpSrv, tmpDir, 5*time.Second)

	tool := mcpSrv.GetTool("execute_command")
	req := mcp.CallToolRequest{}
	req.Params.Name = "execute_command"
	req.Params.Arguments = map[string]any{
		"command": "echo nope",
		"shell":   "nonexistent-shell",
	}

	res, err := tool.Handler(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected handler error: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected unsupported shell to be rejected")
	}
}

func TestListDirDeterministicSorting(t *testing.T) {
	tmpDir := t.TempDir()
	for _, d := range []string{"zetaDir", "AlphaDir"} {
		if err := os.Mkdir(filepath.Join(tmpDir, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"b.txt", "A.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(tmpDir, f), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	mcpSrv := server.NewMCPServer("test-sort", "2.0.0")
	RegisterFileTools(mcpSrv, tmpDir)
	req := mcp.CallToolRequest{}
	req.Params.Name = "list_dir"
	req.Params.Arguments = map[string]any{"path": ""}

	res, err := mcpSrv.GetTool("list_dir").Handler(context.Background(), req)
	if err != nil || res.IsError {
		t.Fatalf("list_dir failed: err=%v res=%+v", err, res)
	}
	out := res.StructuredContent.(ListDirOutput)
	want := []string{"AlphaDir", "zetaDir", "A.txt", "b.txt", "c.txt"}
	if len(out.Entries) != len(want) {
		t.Fatalf("got %d entries, want %d", len(out.Entries), len(want))
	}
	for i, w := range want {
		if out.Entries[i].Name != w {
			t.Fatalf("entry[%d] = %q, want %q", i, out.Entries[i].Name, w)
		}
	}
}

func TestListDirTruncatesLargeDirectories(t *testing.T) {
	tmpDir := t.TempDir()
	for i := 0; i < MaxListDirEntries+1; i++ {
		name := filepath.Join(tmpDir, fmt.Sprintf("f-%04d.txt", i))
		if err := os.WriteFile(name, []byte("x"), 0600); err != nil {
			t.Fatalf("create test file %d: %v", i, err)
		}
	}

	mcpSrv := server.NewMCPServer("test-list", "2.0.0")
	RegisterFileTools(mcpSrv, tmpDir)

	tool := mcpSrv.GetTool("list_dir")
	req := mcp.CallToolRequest{}
	req.Params.Name = "list_dir"
	req.Params.Arguments = map[string]any{"path": ""}

	res, err := tool.Handler(context.Background(), req)
	if err != nil || res.IsError {
		t.Fatalf("list_dir failed: err=%v res=%+v", err, res)
	}
	text := res.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, "listing truncated after") {
		t.Fatal("expected large directory listing to be truncated")
	}
}

func TestReadFileLineSlicing(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "lines.txt"), []byte("one\ntwo\nthree\nfour\n"), 0600); err != nil {
		t.Fatal(err)
	}
	mcpSrv := server.NewMCPServer("test-lines", "2.0.0")
	RegisterFileTools(mcpSrv, tmpDir)
	tool := mcpSrv.GetTool("read_file")

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{"path": "lines.txt", "start_line": float64(2), "end_line": float64(3)}
	res, err := tool.Handler(context.Background(), req)
	if err != nil || res.IsError {
		t.Fatalf("read_file slice failed: err=%v res=%+v", err, res)
	}
	out := res.StructuredContent.(ReadFileOutput)
	if out.Content != "two\nthree" || out.TotalLines != 4 || out.StartLine != 2 || out.EndLine != 3 || !out.Truncated {
		t.Fatalf("unexpected slice output: %#v", out)
	}

	badReq := mcp.CallToolRequest{}
	badReq.Params.Arguments = map[string]any{"path": "lines.txt", "start_line": float64(4), "end_line": float64(2)}
	badRes, err := tool.Handler(context.Background(), badReq)
	if err != nil || !badRes.IsError {
		t.Fatalf("expected invalid line range to fail: %v %+v", err, badRes)
	}
}

func TestReadFileRejectsOversizedContent(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "large.bin")
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create oversized file: %v", err)
	}
	if err := file.Truncate(int64(MaxReadFileBytes) + 1); err != nil {
		_ = file.Close()
		t.Fatalf("truncate oversized file: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close oversized file: %v", err)
	}

	mcpSrv := server.NewMCPServer("test-read-limit", "2.0.0")
	RegisterFileTools(mcpSrv, tmpDir)

	tool := mcpSrv.GetTool("read_file")
	req := mcp.CallToolRequest{}
	req.Params.Name = "read_file"
	req.Params.Arguments = map[string]any{"path": "large.bin"}

	res, err := tool.Handler(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected handler error: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected oversized file read to be rejected")
	}
}

func TestAllSevenToolsDeclareSchemasAndAnnotations(t *testing.T) {
	tmpDir := t.TempDir()
	mcpSrv := server.NewMCPServer("schema-test", "2.0.0")

	RegisterCommandTool(mcpSrv, tmpDir, 5*time.Second)
	RegisterFileTools(mcpSrv, tmpDir)
	RegisterSysInfoTool(mcpSrv, "CFmcp-Test")

	for _, name := range []string{
		"check_update",
		"execute_command",
		"list_dir",
		"read_file",
		"system_info",
		"system_status",
		"write_file",
	} {
		tool := mcpSrv.GetTool(name)
		if tool == nil {
			t.Fatalf("missing tool %s", name)
		}
		if tool.Tool.OutputSchema.Type != "object" {
			t.Fatalf("%s must declare an object output schema, got %q", name, tool.Tool.OutputSchema.Type)
		}
		if len(tool.Tool.OutputSchema.Properties) == 0 {
			t.Fatalf("%s output schema must declare properties", name)
		}
		if tool.Tool.Annotations.ReadOnlyHint == nil || tool.Tool.Annotations.DestructiveHint == nil {
			t.Fatalf("%s must declare readOnlyHint and destructiveHint annotations", name)
		}
	}

	for _, removed := range []string{"setup_2fa", "unlock_gate", "lock_gate"} {
		if mcpSrv.GetTool(removed) != nil {
			t.Fatalf("removed 2FA tool %s must not be registered", removed)
		}
	}
}

func TestCoreToolsReturnStructuredContent(t *testing.T) {
	tmpDir := t.TempDir()
	mcpSrv := server.NewMCPServer("structured-test", "2.0.0")

	RegisterCommandTool(mcpSrv, tmpDir, 5*time.Second)
	RegisterFileTools(mcpSrv, tmpDir)
	RegisterSysInfoTool(mcpSrv, "CFmcp-Node")

	assertStructured := func(name string, ctx context.Context, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		tool := mcpSrv.GetTool(name)
		req := mcp.CallToolRequest{}
		req.Params.Name = name
		req.Params.Arguments = args
		res, err := tool.Handler(ctx, req)
		if err != nil {
			t.Fatalf("%s handler error: %v", name, err)
		}
		if res == nil || res.IsError {
			t.Fatalf("%s expected successful result, got %+v", name, res)
		}
		if res.StructuredContent == nil {
			t.Fatalf("%s must return structuredContent on success", name)
		}
		if len(res.Content) == 0 {
			t.Fatalf("%s must retain text fallback content", name)
		}
		return res
	}

	assertStructured("execute_command", context.Background(), map[string]any{"command": "echo structured"})
	assertStructured("write_file", context.Background(), map[string]any{"path": "a.txt", "content": "hello"})
	assertStructured("read_file", context.Background(), map[string]any{"path": "a.txt"})
	assertStructured("list_dir", context.Background(), map[string]any{"path": ""})

	statusRes := assertStructured("system_status", context.Background(), map[string]any{})
	statusOut, ok := statusRes.StructuredContent.(SystemStatusOutput)
	if !ok || statusOut.ServerName != "CFmcp-Node" || statusOut.Hostname == "" {
		t.Fatalf("system_status must include server_name and hostname: %#v", statusRes.StructuredContent)
	}
	assertStructured("system_info", context.Background(), map[string]any{})

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	assertStructured("check_update", cancelled, map[string]any{"force": true})
}
