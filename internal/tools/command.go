package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/security"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const (
	DefaultExecTimeout = 120 * time.Second
	MaxExecTimeout     = 7 * 24 * time.Hour
	MaxOutputBytes     = 4 * 1024 * 1024 // 4 MB limit (protects LLM context window & RAM)
)

// RegisterCommandTool registers execute_command tool to MCP server.
func RegisterCommandTool(s *server.MCPServer, workspaceRoot string, defaultTimeout time.Duration, opts ...RuntimeDeps) {
	if defaultTimeout <= 0 {
		defaultTimeout = DefaultExecTimeout
	}
	deps := resolveDeps(opts)

	tool := mcp.NewTool("execute_command",
		mcp.WithDescription("Execute a shell command starting in the workspace with strict timeout and bounded captured output. The shell inherits the server process OS permissions and is not a filesystem sandbox."),
		mcp.WithString("command", mcp.Required(), mcp.Description("The shell command to execute")),
		mcp.WithString("work_dir", mcp.Description("Optional sub-directory relative to workspace root")),
		mcp.WithString("shell", mcp.Description("Optional shell override: 'cmd' or 'powershell' on Windows; 'sh' or 'bash' on Unix")),
		mcp.WithNumber("timeout_seconds", mcp.Description("Optional execution timeout in seconds (e.g. 600 or 1800 for long tasks/downloads). Positive values are capped at 7 days; set -1 for unlimited")),
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(true),
		mcp.WithIdempotentHintAnnotation(false),
		mcp.WithOpenWorldHintAnnotation(true),
		mcp.WithOutputSchema[CommandOutput](),
	)

	s.AddTool(tool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		start := time.Now()
		meta, roleErr := requireRole(request.Header, true)
		if roleErr != nil {
			recordAudit(deps.Audit, "execute_command", meta, start, "denied", roleErr.Error())
			return mcp.NewToolResultError(roleErr.Error()), nil
		}

		command, err := request.RequireString("command")
		if err != nil || command == "" {
			return mcp.NewToolResultError("argument 'command' is required and must be a non-empty string"), nil
		}

		if err := deps.CommandPolicy.Check(command); err != nil {
			recordAudit(deps.Audit, "execute_command", meta, start, "denied", err.Error())
			return mcp.NewToolResultError(err.Error()), nil
		}

		workDirStr := request.GetString("work_dir", "")
		execDir, err := security.SafePath(workspaceRoot, workDirStr)
		if err != nil {
			recordAudit(deps.Audit, "execute_command", meta, start, "error", "invalid work_dir")
			return mcp.NewToolResultError(fmt.Sprintf("security violation for work_dir: %v", err)), nil
		}

		timeout := defaultTimeout
		tSec := request.GetFloat("timeout_seconds", 0)
		if tSec > 0 {
			if tSec > MaxExecTimeout.Seconds() {
				return mcp.NewToolResultError(fmt.Sprintf("timeout_seconds exceeds maximum positive timeout of %.0f seconds (7 days); use -1 for unlimited", MaxExecTimeout.Seconds())), nil
			}
			timeout = time.Duration(tSec * float64(time.Second))
		} else if tSec < 0 {
			timeout = 0
		}

		shellBin, shellArgs, err := resolveCommandInvocation(request.GetString("shell", ""), command)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		var execCtx context.Context
		var cancel context.CancelFunc
		if timeout > 0 {
			execCtx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		} else {
			execCtx = ctx
		}

		cmd := exec.CommandContext(execCtx, shellBin, shellArgs...)
		configureCommandCancellation(cmd)
		cmd.Dir = execDir

		stdoutBuf := newCappedBuffer(MaxOutputBytes)
		stderrBuf := newCappedBuffer(MaxOutputBytes)
		cmd.Stdout = stdoutBuf
		cmd.Stderr = stderrBuf

		cmdErr := cmd.Run()

		rawStdout := stdoutBuf.DecodedString()
		rawStderr := stderrBuf.DecodedString()
		stdoutStr := rawStdout
		stderrStr := rawStderr
		if stdoutBuf.Truncated() {
			stdoutStr += "\n... [stdout truncated at 4MB while command was running. Tip: use start_task or redirect output to a file]"
		}
		if stderrBuf.Truncated() {
			stderrStr += "\n... [stderr truncated at 4MB while command was running]"
		}

		output := fmt.Sprintf("=== STDOUT ===\n%s\n=== STDERR ===\n%s", stdoutStr, stderrStr)
		duration := time.Since(start).Milliseconds()

		result := CommandOutput{
			Success:         cmdErr == nil,
			Stdout:          rawStdout,
			Stderr:          rawStderr,
			DurationMs:      duration,
			TimedOut:        execCtx.Err() == context.DeadlineExceeded,
			StdoutTruncated: stdoutBuf.Truncated(),
			StderrTruncated: stderrBuf.Truncated(),
		}
		status, auditErr := "ok", ""
		if cmdErr != nil {
			result.ExitCode = -1
			if cmd.ProcessState != nil {
				result.ExitCode = cmd.ProcessState.ExitCode()
			}
			status, auditErr = "error", fmt.Sprintf("exit %d", result.ExitCode)
			output = fmt.Sprintf("Command exited with status error: %v\n%s", cmdErr, output)
		}
		if result.TimedOut {
			result.Success = false
			status, auditErr = "timeout", "timed out"
			output = fmt.Sprintf("command timed out after %v\nPartial Output:\n%s", timeout, output)
		}

		recordAudit(deps.Audit, "execute_command", meta, start, status, auditErr)
		response := mcp.NewToolResultStructured(result, output)
		response.IsError = result.TimedOut || execCtx.Err() == context.Canceled
		return response, nil
	})
}

func resolveCommandInvocation(requestedShell, command string) (string, []string, error) {
	req := strings.ToLower(strings.TrimSpace(requestedShell))
	if req == "" {
		shellBin, shellArg := resolveShell()
		if runtime.GOOS == "windows" && strings.EqualFold(filepath.Base(shellBin), "cmd.exe") {
			return shellBin, []string{"/d", shellArg, command}, nil
		}
		return shellBin, []string{shellArg, command}, nil
	}

	if runtime.GOOS == "windows" {
		switch req {
		case "cmd", "cmd.exe":
			return "cmd.exe", []string{"/d", "/c", command}, nil
		case "powershell", "powershell.exe", "pwsh":
			return "powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command", command}, nil
		default:
			return "", nil, fmt.Errorf("unsupported shell %q on windows (allowed: cmd, powershell)", requestedShell)
		}
	}

	switch req {
	case "sh":
		for _, cand := range []string{"/data/data/com.termux/files/usr/bin/sh", "/bin/sh", "/usr/bin/sh", "/system/bin/sh"} {
			if _, err := os.Stat(cand); err == nil {
				return cand, []string{"-c", command}, nil
			}
		}
		return "sh", []string{"-c", command}, nil
	case "bash":
		for _, cand := range []string{"/data/data/com.termux/files/usr/bin/bash", "/bin/bash", "/usr/bin/bash"} {
			if _, err := os.Stat(cand); err == nil {
				return cand, []string{"-c", command}, nil
			}
		}
		return "bash", []string{"-c", command}, nil
	default:
		return "", nil, fmt.Errorf("unsupported shell %q on %s (allowed: sh, bash)", requestedShell, runtime.GOOS)
	}
}

// cappedBuffer is a mutex-protected bounded buffer safe for streaming task reads.
type cappedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func newCappedBuffer(limit int) *cappedBuffer {
	return &cappedBuffer{limit: limit}
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	originalLen := len(p)
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.limit <= 0 {
		b.truncated = b.truncated || originalLen > 0
		return originalLen, nil
	}

	remaining := b.limit - b.buf.Len()
	if remaining > 0 {
		n := originalLen
		if n > remaining {
			n = remaining
		}
		if _, err := b.buf.Write(p[:n]); err != nil {
			return 0, err
		}
	}
	if originalLen > remaining {
		b.truncated = true
	}
	return originalLen, nil
}

func (b *cappedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *cappedBuffer) DecodedString() string {
	b.mu.Lock()
	cp := append([]byte(nil), b.buf.Bytes()...)
	b.mu.Unlock()
	return decodeCommandOutput(cp)
}

func (b *cappedBuffer) DecodedSlice(offset, limit int) (text string, total int, nextOffset int, hasMore bool, truncated bool) {
	b.mu.Lock()
	cp := append([]byte(nil), b.buf.Bytes()...)
	truncated = b.truncated
	b.mu.Unlock()

	decoded := decodeCommandOutput(cp)
	raw := []byte(decoded)
	total = len(raw)
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	if limit <= 0 {
		limit = 65536
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return string(raw[offset:end]), total, end, end < total, truncated
}

func (b *cappedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

// resolveShell returns the shell executable and argument flag appropriate for the host platform.
// It prioritizes absolute paths on Unix/Android to avoid LookPath issues under Termux seccomp.
func resolveShell() (string, string) {
	if runtime.GOOS == "windows" {
		return "cmd.exe", "/c"
	}

	if envShell := os.Getenv("SHELL"); strings.HasPrefix(envShell, "/") {
		if _, err := os.Stat(envShell); err == nil {
			return envShell, "-c"
		}
	}

	if termuxPrefix := os.Getenv("PREFIX"); termuxPrefix != "" {
		for _, sub := range []string{"bin/bash", "bin/sh"} {
			p := filepath.Join(termuxPrefix, sub)
			if _, err := os.Stat(p); err == nil {
				return p, "-c"
			}
		}
	}

	candidates := []string{
		"/data/data/com.termux/files/usr/bin/bash",
		"/data/data/com.termux/files/usr/bin/sh",
		"/bin/bash",
		"/bin/sh",
		"/usr/bin/bash",
		"/usr/bin/sh",
		"/system/bin/sh",
	}

	for _, cand := range candidates {
		if _, err := os.Stat(cand); err == nil {
			return cand, "-c"
		}
	}

	return "sh", "-c"
}
