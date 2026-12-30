package tools

import (
	"context"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/auth"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestAsyncTaskLifecycleAndCancellation(t *testing.T) {
	mgr := NewTaskManager()
	defer mgr.Shutdown()

	s := server.NewMCPServer("tasks-test", "2.0.0")
	RegisterTaskTools(s, mgr, t.TempDir(), RuntimeDeps{Mode: ModeFull})

	// Read-only role cannot start tasks
	roHdr := make(http.Header)
	roHdr.Set(auth.CanonicalAuthRoleHeader, auth.RoleReadOnly)
	roReq := mcp.CallToolRequest{Header: roHdr}
	roReq.Params.Arguments = map[string]any{"command": "echo forbidden"}
	roRes, err := s.GetTool("start_task").Handler(context.Background(), roReq)
	if err != nil || !roRes.IsError {
		t.Fatalf("expected readonly role rejected for start_task, got %v %+v", err, roRes)
	}

	// Start fast task and poll completion with pagination
	startReq := mcp.CallToolRequest{}
	startReq.Params.Arguments = map[string]any{"command": "echo async_hello_world"}
	startRes, err := s.GetTool("start_task").Handler(context.Background(), startReq)
	if err != nil || startRes.IsError {
		t.Fatalf("start_task failed: %v %+v", err, startRes)
	}
	taskID := startRes.StructuredContent.(StartTaskOutput).TaskID

	var finalOut TaskStatusOutput
	for i := 0; i < 30; i++ {
		stReq := mcp.CallToolRequest{}
		stReq.Params.Arguments = map[string]any{"task_id": taskID, "offset": float64(0), "limit": float64(1024)}
		stRes, err := s.GetTool("task_status").Handler(context.Background(), stReq)
		if err != nil || stRes.IsError {
			t.Fatalf("task_status failed: %v %+v", err, stRes)
		}
		finalOut = stRes.StructuredContent.(TaskStatusOutput)
		if finalOut.Status != "running" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if finalOut.Status != "completed" || !strings.Contains(finalOut.Output, "async_hello_world") {
		t.Fatalf("unexpected task completion: %+v", finalOut)
	}

	// Long task can be stopped
	longCmd := "sleep 20"
	if runtime.GOOS == "windows" {
		longCmd = "ping -n 21 127.0.0.1 >nul"
	}
	startLong := mcp.CallToolRequest{}
	startLong.Params.Arguments = map[string]any{"command": longCmd}
	longRes, err := s.GetTool("start_task").Handler(context.Background(), startLong)
	if err != nil || longRes.IsError {
		t.Fatalf("start long task failed: %v %+v", err, longRes)
	}
	longID := longRes.StructuredContent.(StartTaskOutput).TaskID

	stopReq := mcp.CallToolRequest{}
	stopReq.Params.Arguments = map[string]any{"task_id": longID}
	stopRes, err := s.GetTool("stop_task").Handler(context.Background(), stopReq)
	if err != nil || stopRes.IsError {
		t.Fatalf("stop_task failed: %v %+v", err, stopRes)
	}
	if stopRes.StructuredContent.(StopTaskOutput).Status != "cancelled" {
		t.Fatalf("expected cancelled status, got %+v", stopRes.StructuredContent)
	}
}
