package tools

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/auth"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestLoadAndExecuteRecipes(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "tools.yaml")
	yamlBody := `
tools:
  - name: greet_node
    description: Echo greeting
    command: echo hello {{target}}
    read_only: true
    args:
      - name: target
        required: true
        pattern: "^[a-zA-Z0-9_-]+$"
  - name: write_marker
    description: Mutating recipe
    command: echo hi
    read_only: false
`
	if err := os.WriteFile(cfgPath, []byte(yamlBody), 0600); err != nil {
		t.Fatal(err)
	}
	recipes, err := LoadRecipes(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	s := server.NewMCPServer("recipe-test", "2.0.0")
	count := RegisterRecipes(s, dir, 5*time.Second, recipes, RuntimeDeps{Mode: ModeFull})
	if count != 2 {
		t.Fatalf("expected 2 recipes registered, got %d", count)
	}

	// Valid invocation
	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{"target": "world"}
	res, err := s.GetTool("greet_node").Handler(context.Background(), req)
	if err != nil || res.IsError || !strings.Contains(res.Content[0].(mcp.TextContent).Text, "hello world") {
		t.Fatalf("unexpected recipe result: err=%v res=%+v", err, res)
	}

	// Shell metacharacter rejected
	bad := mcp.CallToolRequest{}
	bad.Params.Arguments = map[string]any{"target": "world;id"}
	badRes, err := s.GetTool("greet_node").Handler(context.Background(), bad)
	if err != nil || !badRes.IsError {
		t.Fatalf("expected metacharacter rejection, got %v %+v", err, badRes)
	}

	// Read-only token cannot invoke mutating recipe
	roHdr := make(http.Header)
	roHdr.Set(auth.CanonicalAuthRoleHeader, auth.RoleReadOnly)
	mut := mcp.CallToolRequest{Header: roHdr}
	mutRes, err := s.GetTool("write_marker").Handler(context.Background(), mut)
	if err != nil || !mutRes.IsError {
		t.Fatalf("expected readonly role to be blocked on write_marker, got %v %+v", err, mutRes)
	}

	// ReadOnly mode registers only read_only recipes
	sRO := server.NewMCPServer("recipe-ro", "2.0.0")
	if got := RegisterRecipes(sRO, dir, 5*time.Second, recipes, RuntimeDeps{Mode: ModeReadOnly}); got != 1 {
		t.Fatalf("expected only 1 read-only recipe, got %d", got)
	}
}

func TestLoadRecipesRejectsBuiltinCollision(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(cfgPath, []byte("tools:\n  - name: read_file\n    command: echo x\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecipes(cfgPath); err == nil {
		t.Fatal("expected built-in tool collision error")
	}
}
