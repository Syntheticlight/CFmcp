package tools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os/exec"
	"sort"
	"sync"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/security"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const (
	defaultTaskTimeout = 1800 * time.Second
	maxRetainedTasks   = 64
	defaultTaskLimit   = 65536
)

type asyncTask struct {
	id         string
	startedAt  time.Time
	finishedAt time.Time
	status     string // running, completed, failed, timed_out, cancelled
	exitCode   int
	output     *cappedBuffer
	cancel     context.CancelFunc
}

// TaskManager manages asynchronous background shell commands to bypass
// Cloudflare's 100-second HTTP response timeout.
type TaskManager struct {
	mu    sync.Mutex
	tasks map[string]*asyncTask
}

// NewTaskManager creates a new TaskManager.
func NewTaskManager() *TaskManager {
	return &TaskManager{tasks: make(map[string]*asyncTask)}
}

// Shutdown cancels all currently running background tasks.
func (m *TaskManager) Shutdown() {
	if m == nil {
		return
	}
	m.mu.Lock()
	var cancels []context.CancelFunc
	for _, t := range m.tasks {
		if t.status == "running" && t.cancel != nil {
			t.status = "cancelled"
			cancels = append(cancels, t.cancel)
		}
	}
	m.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (m *TaskManager) pruneLocked() {
	if len(m.tasks) < maxRetainedTasks {
		return
	}
	var finished []*asyncTask
	for _, t := range m.tasks {
		if t.status != "running" {
			finished = append(finished, t)
		}
	}
	sort.Slice(finished, func(i, j int) bool {
		return finished[i].startedAt.Before(finished[j].startedAt)
	})
	for len(m.tasks) >= maxRetainedTasks && len(finished) > 0 {
		delete(m.tasks, finished[0].id)
		finished = finished[1:]
	}
}

func generateTaskID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "task_" + hex.EncodeToString(b)
}

// RegisterTaskTools registers task_status and list_tasks in all modes, and
// start_task / stop_task only when Mode == ModeFull.
func RegisterTaskTools(s *server.MCPServer, mgr *TaskManager, workspaceRoot string, opts ...RuntimeDeps) {
	if mgr == nil {
		mgr = NewTaskManager()
	}
	deps := resolveDeps(opts)

	// task_status (always available so read-only operators can monitor tasks)
	statusTool := mcp.NewTool("task_status",
		mcp.WithDescription("Read the status and paginated combined stdout/stderr output of an async background task started by start_task."),
		mcp.WithString("task_id", mcp.Required(), mcp.Description("Task ID returned by start_task")),
		mcp.WithNumber("offset", mcp.Description("Byte offset into decoded output (default 0)")),
		mcp.WithNumber("limit", mcp.Description("Max bytes to return (default 65536)")),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithOutputSchema[TaskStatusOutput](),
	)

	s.AddTool(statusTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		taskID, err := request.RequireString("task_id")
		if err != nil || taskID == "" {
			return mcp.NewToolResultError("argument 'task_id' is required"), nil
		}
		offset := int(request.GetFloat("offset", 0))
		limit := int(request.GetFloat("limit", defaultTaskLimit))
		if limit <= 0 || limit > MaxOutputBytes {
			limit = defaultTaskLimit
		}

		mgr.mu.Lock()
		t := mgr.tasks[taskID]
		if t == nil {
			mgr.mu.Unlock()
			return mcp.NewToolResultError(fmt.Sprintf("task not found: %s", taskID)), nil
		}
		status := t.status
		exitCode := t.exitCode
		startedAt := t.startedAt
		finishedAt := t.finishedAt
		buf := t.output
		mgr.mu.Unlock()

		text, total, nextOffset, hasMore, truncated := buf.DecodedSlice(offset, limit)
		end := finishedAt
		if end.IsZero() {
			end = time.Now()
		}
		out := TaskStatusOutput{
			Success:    true,
			TaskID:     taskID,
			Status:     status,
			ExitCode:   exitCode,
			StartedAt:  startedAt.UTC().Format(time.RFC3339),
			DurationMs: end.Sub(startedAt).Milliseconds(),
			Output:     text,
			Offset:     offset,
			NextOffset: nextOffset,
			TotalBytes: total,
			HasMore:    hasMore,
			Truncated:  truncated,
		}
		if !finishedAt.IsZero() {
			out.FinishedAt = finishedAt.UTC().Format(time.RFC3339)
		}
		summary := fmt.Sprintf("Task %s | status=%s | exit=%d | duration=%dms | bytes=%d-%d/%d\n%s",
			taskID, status, exitCode, out.DurationMs, offset, nextOffset, total, text)
		return mcp.NewToolResultStructured(out, summary), nil
	})

	// list_tasks (read-only)
	listTool := mcp.NewTool("list_tasks",
		mcp.WithDescription("List running and recent background tasks started by start_task."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithOutputSchema[ListTasksOutput](),
	)

	s.AddTool(listTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		mgr.mu.Lock()
		items := make([]TaskSummary, 0, len(mgr.tasks))
		now := time.Now()
		for _, t := range mgr.tasks {
			end := t.finishedAt
			if end.IsZero() {
				end = now
			}
			ts := TaskSummary{
				TaskID:     t.id,
				Status:     t.status,
				ExitCode:   t.exitCode,
				StartedAt:  t.startedAt.UTC().Format(time.RFC3339),
				DurationMs: end.Sub(t.startedAt).Milliseconds(),
			}
			if !t.finishedAt.IsZero() {
				ts.FinishedAt = t.finishedAt.UTC().Format(time.RFC3339)
			}
			items = append(items, ts)
		}
		mgr.mu.Unlock()

		sort.Slice(items, func(i, j int) bool {
			return items[i].StartedAt > items[j].StartedAt
		})
		summary := fmt.Sprintf("%d task(s) tracked", len(items))
		return mcp.NewToolResultStructured(ListTasksOutput{
			Success: true,
			Tasks:   items,
			Count:   len(items),
		}, summary), nil
	})

	if deps.Mode != ModeFull {
		return
	}

	// start_task (ModeFull only, admin role only)
	startTool := mcp.NewTool("start_task",
		mcp.WithDescription("Start a long-running shell command asynchronously to avoid Cloudflare's 100-second HTTP timeout. Poll output with task_status."),
		mcp.WithString("command", mcp.Required(), mcp.Description("The shell command to run in the background")),
		mcp.WithString("work_dir", mcp.Description("Optional sub-directory relative to workspace root")),
		mcp.WithString("shell", mcp.Description("Optional shell override: 'cmd' or 'powershell' on Windows; 'sh' or 'bash' on Unix")),
		mcp.WithNumber("timeout_seconds", mcp.Description("Optional timeout in seconds (default 1800, max 7 days, -1 for unlimited)")),
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(true),
		mcp.WithIdempotentHintAnnotation(false),
		mcp.WithOpenWorldHintAnnotation(true),
		mcp.WithOutputSchema[StartTaskOutput](),
	)

	s.AddTool(startTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		start := time.Now()
		meta, roleErr := requireRole(request.Header, true)
		if roleErr != nil {
			recordAudit(deps.Audit, "start_task", meta, start, "denied", roleErr.Error())
			return mcp.NewToolResultError(roleErr.Error()), nil
		}

		command, err := request.RequireString("command")
		if err != nil || command == "" {
			return mcp.NewToolResultError("argument 'command' is required"), nil
		}
		if err := deps.CommandPolicy.Check(command); err != nil {
			recordAudit(deps.Audit, "start_task", meta, start, "denied", err.Error())
			return mcp.NewToolResultError(err.Error()), nil
		}

		execDir, err := security.SafePath(workspaceRoot, request.GetString("work_dir", ""))
		if err != nil {
			recordAudit(deps.Audit, "start_task", meta, start, "error", "invalid work_dir")
			return mcp.NewToolResultError(fmt.Sprintf("security violation for work_dir: %v", err)), nil
		}

		timeout := defaultTaskTimeout
		tSec := request.GetFloat("timeout_seconds", 0)
		if tSec > 0 {
			if tSec > MaxExecTimeout.Seconds() {
				return mcp.NewToolResultError(fmt.Sprintf("timeout_seconds exceeds maximum of %.0f seconds", MaxExecTimeout.Seconds())), nil
			}
			timeout = time.Duration(tSec * float64(time.Second))
		} else if tSec < 0 {
			timeout = 0
		}

		shellBin, shellArgs, err := resolveCommandInvocation(request.GetString("shell", ""), command)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		var taskCtx context.Context
		var cancel context.CancelFunc
		if timeout > 0 {
			taskCtx, cancel = context.WithTimeout(context.Background(), timeout)
		} else {
			taskCtx, cancel = context.WithCancel(context.Background())
		}

		cmd := exec.CommandContext(taskCtx, shellBin, shellArgs...)
		configureCommandCancellation(cmd)
		cmd.Dir = execDir
		buf := newCappedBuffer(MaxOutputBytes)
		cmd.Stdout = buf
		cmd.Stderr = buf

		if err := cmd.Start(); err != nil {
			cancel()
			recordAudit(deps.Audit, "start_task", meta, start, "error", err.Error())
			return mcp.NewToolResultError(fmt.Sprintf("failed to start task: %v", err)), nil
		}

		task := &asyncTask{
			id:        generateTaskID(),
			startedAt: time.Now(),
			status:    "running",
			output:    buf,
			cancel:    cancel,
		}

		mgr.mu.Lock()
		mgr.pruneLocked()
		mgr.tasks[task.id] = task
		mgr.mu.Unlock()

		go func() {
			err := cmd.Wait()
			ctxErr := taskCtx.Err()
			cancel()

			mgr.mu.Lock()
			defer mgr.mu.Unlock()
			task.finishedAt = time.Now()
			if task.status == "cancelled" || ctxErr == context.Canceled {
				task.status = "cancelled"
				if cmd.ProcessState != nil {
					task.exitCode = cmd.ProcessState.ExitCode()
				}
				return
			}
			if ctxErr == context.DeadlineExceeded {
				task.status = "timed_out"
				if cmd.ProcessState != nil {
					task.exitCode = cmd.ProcessState.ExitCode()
				}
				return
			}
			if err != nil {
				task.status = "failed"
				task.exitCode = -1
				if cmd.ProcessState != nil {
					task.exitCode = cmd.ProcessState.ExitCode()
				}
				return
			}
			task.status = "completed"
			task.exitCode = 0
		}()

		recordAudit(deps.Audit, "start_task", meta, start, "ok", "")
		startedStr := task.startedAt.UTC().Format(time.RFC3339)
		return mcp.NewToolResultStructured(StartTaskOutput{
			Success:   true,
			TaskID:    task.id,
			Status:    "running",
			StartedAt: startedStr,
		}, fmt.Sprintf("Started background task %s at %s", task.id, startedStr)), nil
	})

	// stop_task (ModeFull only, admin role only)
	stopTool := mcp.NewTool("stop_task",
		mcp.WithDescription("Stop a running background task and terminate its process tree."),
		mcp.WithString("task_id", mcp.Required(), mcp.Description("Task ID returned by start_task")),
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(true),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithOutputSchema[StopTaskOutput](),
	)

	s.AddTool(stopTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		start := time.Now()
		meta, roleErr := requireRole(request.Header, true)
		if roleErr != nil {
			recordAudit(deps.Audit, "stop_task", meta, start, "denied", roleErr.Error())
			return mcp.NewToolResultError(roleErr.Error()), nil
		}
		taskID, err := request.RequireString("task_id")
		if err != nil || taskID == "" {
			return mcp.NewToolResultError("argument 'task_id' is required"), nil
		}

		mgr.mu.Lock()
		t := mgr.tasks[taskID]
		if t == nil {
			mgr.mu.Unlock()
			return mcp.NewToolResultError(fmt.Sprintf("task not found: %s", taskID)), nil
		}
		alreadyDone := t.status != "running"
		var cancel context.CancelFunc
		if !alreadyDone {
			t.status = "cancelled"
			cancel = t.cancel
		}
		status := t.status
		mgr.mu.Unlock()

		if cancel != nil {
			cancel()
		}
		recordAudit(deps.Audit, "stop_task", meta, start, "ok", "")
		msg := fmt.Sprintf("task %s cancellation requested", taskID)
		if alreadyDone {
			msg = fmt.Sprintf("task %s already finished with status %s", taskID, status)
		}
		return mcp.NewToolResultStructured(StopTaskOutput{
			Success: true,
			TaskID:  taskID,
			Status:  status,
			Message: msg,
		}, msg), nil
	})
}
