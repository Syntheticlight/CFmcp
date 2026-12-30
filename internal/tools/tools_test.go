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
	} else if flag != "-c" {
		t.Errorf("expected -c for unix shells, got %s", flag)
	}
}

func TestCappedBufferBoundedMemory(t *testing.T) {
	buf := newCappedBuffer(8)
	n, err := buf.Write([]byte("123456789012345"))
	if err != nil {
		t.Fatalf("unexpected write error: %v", err)
	}
	if n != 15 {
		t.Fatalf("writer must report full length, got %d", n)
	}
	if got := buf.String(); got != "12345678" {
		t.Fatalf("expected capped bytes, got %q", got)
	}
	if !buf.Truncated() {
		t.Fatal("expected truncation flag")
	}
}

func TestCommandPolicies(t *testing.T) {
	tmpDir := t.TempDir()
	mcpSrv := server.NewMCPServer("test-policy", "2.0.0")
	RegisterCommandTool(mcpSrv, tmpDir, 5*time.Second, RuntimeDeps{
		Mode: ModeFull,
		CommandPolicy: CommandPolicy{
			AllowCommands: []string{"echo"},
			DenyPatterns:  []string{"secret"},
		},
	})
	tool := mcpSrv.GetTool("execute_command")

	// Allowed
	okReq := mcp.CallToolRequest{}
	okReq.Params.Arguments = map[string]any{"command": "echo hello"}
	if res, err := tool.Handler(context.Background(), okReq); err != nil || res.IsError {
		t.Fatalf("expected echo allowed: %v %+v", err, res)
	}
	// Denied by allowlist
	badAllow := mcp.CallToolRequest{}
	badAllow.Params.Arguments = map[string]any{"command": "whoami"}
	if res, err := tool.Handler(context.Background(), badAllow); err != nil || !res.IsError {
		t.Fatalf("expected whoami rejected by allowlist: %v %+v", err, res)
	}
	// Denied by denylist
	badDeny := mcp.CallToolRequest{}
	badDeny.Params.Arguments = map[string]any{"command": "echo SECRET_KEY"}
	if res, err := tool.Handler(context.Background(), badDeny); err != nil || !res.IsError {
		t.Fatalf("expected secret rejected by denylist: %v %+v", err, res)
	}
}

func TestCommandRejectsExcessivePositiveTimeoutAndBadShell(t *testing.T) {
	tmpDir := t.TempDir()
	mcpSrv := server.NewMCPServer("test-timeout", "2.0.0")
	RegisterCommandTool(mcpSrv, tmpDir, 5*time.Second)
	tool := mcpSrv.GetTool("execute_command")

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{"command": "echo x", "timeout_seconds": MaxExecTimeout.Seconds() + 1}
	if res, err := tool.Handler(context.Background(), req); err != nil || !res.IsError {
		t.Fatal("expected excessive timeout rejected")
	}
	badShell := mcp.CallToolRequest{}
	badShell.Params.Arguments = map[string]any{"command": "echo x", "shell": "bad-shell"}
	if res, err := tool.Handler(context.Background(), badShell); err != nil || !res.IsError {
		t.Fatal("expected bad shell rejected")
	}
}

func TestEditSearchAndGrepTools(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "sub", "hello.txt"), []byte("alpha\nbeta target\ngamma\n"), 0600)
	_ = os.WriteFile(filepath.Join(dir, "node_modules", "ignore.txt"), []byte("target\n"), 0600)

	s := server.NewMCPServer("files-test", "2.0.0")
	RegisterFileTools(s, dir)

	// edit_file unique replacement
	editReq := mcp.CallToolRequest{}
	editReq.Params.Arguments = map[string]any{"path": "sub/hello.txt", "old_text": "beta target", "new_text": "beta updated"}
	editRes, err := s.GetTool("edit_file").Handler(context.Background(), editReq)
	if err != nil || editRes.IsError {
		t.Fatalf("edit_file failed: %v %+v", err, editRes)
	}

	// search_files skips node_modules
	searchReq := mcp.CallToolRequest{}
	searchReq.Params.Arguments = map[string]any{"pattern": "*.txt"}
	searchRes, err := s.GetTool("search_files").Handler(context.Background(), searchReq)
	if err != nil || searchRes.IsError {
		t.Fatalf("search_files failed: %v %+v", err, searchRes)
	}
	searchOut := searchRes.StructuredContent.(SearchFilesOutput)
	if searchOut.Count != 1 || searchOut.Matches[0] != "sub/hello.txt" {
		t.Fatalf("unexpected search_files output: %+v", searchOut)
	}

	// grep_text finds updated content and skips node_modules
	grepReq := mcp.CallToolRequest{}
	grepReq.Params.Arguments = map[string]any{"query": "beta updated"}
	grepRes, err := s.GetTool("grep_text").Handler(context.Background(), grepReq)
	if err != nil || grepRes.IsError {
		t.Fatalf("grep_text failed: %v %+v", err, grepRes)
	}
	grepOut := grepRes.StructuredContent.(GrepTextOutput)
	if grepOut.Count != 1 || grepOut.Matches[0].Line != 2 {
		t.Fatalf("unexpected grep_text output: %+v", grepOut)
	}
}

func TestListDirDeterministicSortingAndTruncation(t *testing.T) {
	tmpDir := t.TempDir()
	for _, d := range []string{"zetaDir", "AlphaDir"} {
		_ = os.Mkdir(filepath.Join(tmpDir, d), 0755)
	}
	for _, f := range []string{"b.txt", "A.txt", "c.txt"} {
		_ = os.WriteFile(filepath.Join(tmpDir, f), []byte("x"), 0600)
	}
	mcpSrv := server.NewMCPServer("test-sort", "2.0.0")
	RegisterFileTools(mcpSrv, tmpDir)
	req := mcp.CallToolRequest{}
	res, err := mcpSrv.GetTool("list_dir").Handler(context.Background(), req)
	if err != nil || res.IsError {
		t.Fatalf("list_dir failed: %v %+v", err, res)
	}
	out := res.StructuredContent.(ListDirOutput)
	want := []string{"AlphaDir", "zetaDir", "A.txt", "b.txt", "c.txt"}
	for i, w := range want {
		if out.Entries[i].Name != w {
			t.Fatalf("entry[%d] = %q, want %q", i, out.Entries[i].Name, w)
		}
	}

	bigDir := t.TempDir()
	for i := 0; i < MaxListDirEntries+1; i++ {
		_ = os.WriteFile(filepath.Join(bigDir, fmt.Sprintf("f-%04d.txt", i)), []byte("x"), 0600)
	}
	bigSrv := server.NewMCPServer("big", "2.0.0")
	RegisterFileTools(bigSrv, bigDir)
	bigRes, err := bigSrv.GetTool("list_dir").Handler(context.Background(), mcp.CallToolRequest{})
	if err != nil || !strings.Contains(bigRes.Content[0].(mcp.TextContent).Text, "listing truncated after") {
		t.Fatal("expected truncation")
	}
}

func TestReadFileLineSlicingAndOversizeLimit(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmpDir, "lines.txt"), []byte("one\ntwo\nthree\nfour\n"), 0600)
	mcpSrv := server.NewMCPServer("test-lines", "2.0.0")
	RegisterFileTools(mcpSrv, tmpDir)
	tool := mcpSrv.GetTool("read_file")

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{"path": "lines.txt", "start_line": float64(2), "end_line": float64(3)}
	res, err := tool.Handler(context.Background(), req)
	if err != nil || res.IsError {
		t.Fatalf("read_file slice failed: %v %+v", err, res)
	}
	out := res.StructuredContent.(ReadFileOutput)
	if out.Content != "two\nthree" || out.TotalLines != 4 || !out.Truncated {
		t.Fatalf("unexpected slice output: %#v", out)
	}

	largePath := filepath.Join(tmpDir, "large.bin")
	f, err := os.Create(largePath)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Truncate(int64(MaxReadFileBytes) + 1)
	_ = f.Close()
	bigReq := mcp.CallToolRequest{}
	bigReq.Params.Arguments = map[string]any{"path": "large.bin"}
	if r, err := tool.Handler(context.Background(), bigReq); err != nil || !r.IsError {
		t.Fatal("expected oversized file rejected")
	}
}

func TestAllFourteenToolsDeclareSchemasAndAnnotations(t *testing.T) {
	tmpDir := t.TempDir()
	mcpSrv := server.NewMCPServer("schema-test", "2.0.0")
	deps := RuntimeDeps{Mode: ModeFull, ServerName: "CFmcp-Test"}
	RegisterCommandTool(mcpSrv, tmpDir, 5*time.Second, deps)
	RegisterFileTools(mcpSrv, tmpDir, deps)
	RegisterTaskTools(mcpSrv, NewTaskManager(), tmpDir, deps)
	RegisterSysInfoTool(mcpSrv, "CFmcp-Test", deps)

	for _, name := range []string{
		"check_update", "edit_file", "execute_command", "grep_text",
		"list_dir", "list_tasks", "read_file", "search_files",
		"start_task", "stop_task", "system_info", "system_status",
		"task_status", "write_file",
	} {
		tool := mcpSrv.GetTool(name)
		if tool == nil {
			t.Fatalf("missing tool %s", name)
		}
		if tool.Tool.OutputSchema.Type != "object" || len(tool.Tool.OutputSchema.Properties) == 0 {
			t.Fatalf("%s missing output schema", name)
		}
		if tool.Tool.Annotations.ReadOnlyHint == nil || tool.Tool.Annotations.DestructiveHint == nil {
			t.Fatalf("%s missing annotations", name)
		}
	}
}
