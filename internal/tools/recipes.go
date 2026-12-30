package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/security"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"gopkg.in/yaml.v3"
)

// RecipeFile defines declarative custom MCP tools loaded from YAML/JSON.
type RecipeFile struct {
	Tools []RecipeTool `yaml:"tools" json:"tools"`
}

// RecipeTool defines a single declarative custom MCP tool.
type RecipeTool struct {
	Name           string      `yaml:"name" json:"name"`
	Description    string      `yaml:"description" json:"description"`
	Command        string      `yaml:"command" json:"command"`
	WorkDir        string      `yaml:"work_dir" json:"work_dir"`
	Shell          string      `yaml:"shell" json:"shell"`
	ReadOnly       bool        `yaml:"read_only" json:"read_only"`
	TimeoutSeconds int         `yaml:"timeout_seconds" json:"timeout_seconds"`
	Args           []RecipeArg `yaml:"args" json:"args"`
}

// RecipeArg defines a validated placeholder argument for a RecipeTool.
type RecipeArg struct {
	Name            string `yaml:"name" json:"name"`
	Description     string `yaml:"description" json:"description"`
	Required        bool   `yaml:"required" json:"required"`
	Default         string `yaml:"default" json:"default"`
	Pattern         string `yaml:"pattern" json:"pattern"`
	AllowShellChars bool   `yaml:"allow_shell_chars" json:"allow_shell_chars"`
}

var (
	recipeNameRe     = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
	builtinToolNames = map[string]bool{
		"check_update":    true,
		"edit_file":       true,
		"execute_command": true,
		"grep_text":       true,
		"list_dir":        true,
		"list_tasks":      true,
		"read_file":       true,
		"search_files":    true,
		"start_task":      true,
		"stop_task":       true,
		"system_info":     true,
		"system_status":   true,
		"task_status":     true,
		"write_file":      true,
	}
)

const disallowedShellChars = ";|&`$()<>\r\n"

// LoadRecipes parses and validates a YAML or JSON custom tools file.
func LoadRecipes(path string) (*RecipeFile, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read tools config %q: %w", path, err)
	}
	var rf RecipeFile
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		if err := json.Unmarshal(data, &rf); err != nil {
			return nil, fmt.Errorf("parse JSON tools config %q: %w", path, err)
		}
	default:
		if err := yaml.Unmarshal(data, &rf); err != nil {
			return nil, fmt.Errorf("parse YAML tools config %q: %w", path, err)
		}
	}

	seen := make(map[string]bool, len(rf.Tools))
	for i := range rf.Tools {
		rt := &rf.Tools[i]
		rt.Name = strings.TrimSpace(rt.Name)
		if !recipeNameRe.MatchString(rt.Name) {
			return nil, fmt.Errorf("recipe tool name %q is invalid (use [a-zA-Z][a-zA-Z0-9_-]*)", rt.Name)
		}
		if builtinToolNames[rt.Name] {
			return nil, fmt.Errorf("recipe tool name %q collides with built-in tool", rt.Name)
		}
		if seen[rt.Name] {
			return nil, fmt.Errorf("duplicate recipe tool name %q", rt.Name)
		}
		seen[rt.Name] = true
		if strings.TrimSpace(rt.Command) == "" {
			return nil, fmt.Errorf("recipe tool %q must define a non-empty command", rt.Name)
		}
		argSeen := make(map[string]bool, len(rt.Args))
		for _, a := range rt.Args {
			if !recipeNameRe.MatchString(strings.TrimSpace(a.Name)) {
				return nil, fmt.Errorf("recipe tool %q has invalid arg name %q", rt.Name, a.Name)
			}
			if argSeen[a.Name] {
				return nil, fmt.Errorf("recipe tool %q has duplicate arg %q", rt.Name, a.Name)
			}
			argSeen[a.Name] = true
			if a.Pattern != "" {
				if _, err := regexp.Compile(a.Pattern); err != nil {
					return nil, fmt.Errorf("recipe tool %q arg %q has invalid regex %q: %w", rt.Name, a.Name, a.Pattern, err)
				}
			}
		}
	}
	return &rf, nil
}

// RegisterRecipes registers validated custom recipe tools respecting Mode and RBAC.
// Returns the number of registered custom tools.
func RegisterRecipes(s *server.MCPServer, workspaceRoot string, defaultTimeout time.Duration, recipes *RecipeFile, deps RuntimeDeps) int {
	if recipes == nil || len(recipes.Tools) == 0 {
		return 0
	}
	if defaultTimeout <= 0 {
		defaultTimeout = DefaultExecTimeout
	}

	registered := 0
	for _, rt := range recipes.Tools {
		if deps.Mode == ModeReadOnly && !rt.ReadOnly {
			continue
		}
		recipe := rt
		opts := []mcp.ToolOption{
			mcp.WithDescription(recipe.Description),
			mcp.WithReadOnlyHintAnnotation(recipe.ReadOnly),
			mcp.WithDestructiveHintAnnotation(!recipe.ReadOnly),
			mcp.WithIdempotentHintAnnotation(recipe.ReadOnly),
			mcp.WithOpenWorldHintAnnotation(true),
			mcp.WithOutputSchema[CommandOutput](),
		}
		compiledPatterns := make(map[string]*regexp.Regexp, len(recipe.Args))
		for _, a := range recipe.Args {
			if a.Pattern != "" {
				compiledPatterns[a.Name] = regexp.MustCompile(a.Pattern)
			}
			strOpts := []mcp.PropertyOption{mcp.Description(a.Description)}
			if a.Required {
				strOpts = append(strOpts, mcp.Required())
			}
			opts = append(opts, mcp.WithString(a.Name, strOpts...))
		}

		tool := mcp.NewTool(recipe.Name, opts...)
		s.AddTool(tool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			start := time.Now()
			meta, roleErr := requireRole(request.Header, !recipe.ReadOnly)
			if roleErr != nil {
				recordAudit(deps.Audit, recipe.Name, meta, start, "denied", roleErr.Error())
				return mcp.NewToolResultError(roleErr.Error()), nil
			}

			rendered := recipe.Command
			for _, a := range recipe.Args {
				val := request.GetString(a.Name, a.Default)
				if a.Required && val == "" {
					return mcp.NewToolResultError(fmt.Sprintf("argument %q is required", a.Name)), nil
				}
				if !a.AllowShellChars && strings.ContainsAny(val, disallowedShellChars) {
					recordAudit(deps.Audit, recipe.Name, meta, start, "denied", "disallowed shell characters")
					return mcp.NewToolResultError(fmt.Sprintf("argument %q contains disallowed shell metacharacters", a.Name)), nil
				}
				if re, ok := compiledPatterns[a.Name]; ok && val != "" && !re.MatchString(val) {
					recordAudit(deps.Audit, recipe.Name, meta, start, "denied", "pattern validation failed")
					return mcp.NewToolResultError(fmt.Sprintf("argument %q does not match required pattern", a.Name)), nil
				}
				rendered = strings.ReplaceAll(rendered, "{{"+a.Name+"}}", val)
			}

			execDir, err := security.SafePath(workspaceRoot, recipe.WorkDir)
			if err != nil {
				recordAudit(deps.Audit, recipe.Name, meta, start, "error", "invalid work_dir")
				return mcp.NewToolResultError(fmt.Sprintf("security violation for work_dir: %v", err)), nil
			}

			timeout := defaultTimeout
			if recipe.TimeoutSeconds > 0 {
				timeout = time.Duration(recipe.TimeoutSeconds) * time.Second
			} else if recipe.TimeoutSeconds < 0 {
				timeout = 0
			}

			shellBin, shellArgs, err := resolveCommandInvocation(recipe.Shell, rendered)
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
			stdoutStr, stderrStr := rawStdout, rawStderr
			if stdoutBuf.Truncated() {
				stdoutStr += "\n... [stdout truncated at 4MB]"
			}
			if stderrBuf.Truncated() {
				stderrStr += "\n... [stderr truncated at 4MB]"
			}

			output := fmt.Sprintf("=== STDOUT ===\n%s\n=== STDERR ===\n%s", stdoutStr, stderrStr)
			result := CommandOutput{
				Success:         cmdErr == nil,
				Stdout:          rawStdout,
				Stderr:          rawStderr,
				DurationMs:      time.Since(start).Milliseconds(),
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
			recordAudit(deps.Audit, recipe.Name, meta, start, status, auditErr)
			res := mcp.NewToolResultStructured(result, output)
			res.IsError = result.TimedOut || execCtx.Err() == context.Canceled
			return res, nil
		})
		registered++
	}
	return registered
}
