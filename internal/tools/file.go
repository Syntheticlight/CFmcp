package tools

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/security"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const (
	MaxReadFileBytes  = 10 * 1024 * 1024 // 10 MB limit for single file read
	MaxListDirEntries = 2000             // bound directory listing output and memory
)

// RegisterFileTools registers read_file, write_file, and list_dir tools to MCP server.
func RegisterFileTools(s *server.MCPServer, workspaceRoot string) {
	// 1. read_file
	readTool := mcp.NewTool("read_file",
		mcp.WithDescription("Read file contents from workspace, optionally sliced by 1-based inclusive start_line and end_line."),
		mcp.WithString("path", mcp.Required(), mcp.Description("File path relative to workspace root")),
		mcp.WithNumber("start_line", mcp.Description("Optional 1-based inclusive starting line number")),
		mcp.WithNumber("end_line", mcp.Description("Optional 1-based inclusive ending line number")),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithOutputSchema[ReadFileOutput](),
	)

	s.AddTool(readTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		relPath, err := request.RequireString("path")
		if err != nil || relPath == "" {
			return mcp.NewToolResultError("argument 'path' is required"), nil
		}

		startLine, hasStart, err := parseOptionalLineArg(request, "start_line")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		endLine, hasEnd, err := parseOptionalLineArg(request, "end_line")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if hasStart && hasEnd && endLine < startLine {
			return mcp.NewToolResultError("end_line must be greater than or equal to start_line"), nil
		}

		root, targetPath, err := security.OpenWorkspacePath(workspaceRoot, relPath)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("security violation: %v", err)), nil
		}
		defer root.Close()

		file, err := root.Open(targetPath)
		if err != nil {
			if os.IsNotExist(err) {
				return mcp.NewToolResultError(fmt.Sprintf("file not found: %s", relPath)), nil
			}
			return mcp.NewToolResultError(fmt.Sprintf("failed to open file '%s': permission denied or read error", relPath)), nil
		}
		defer file.Close()

		info, err := file.Stat()
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to stat file: %s", relPath)), nil
		}
		if info.IsDir() {
			return mcp.NewToolResultError("target path is a directory, not a file"), nil
		}
		if info.Size() > MaxReadFileBytes {
			return mcp.NewToolResultError(fmt.Sprintf("file size (%d bytes) exceeds max read limit (%d bytes)", info.Size(), MaxReadFileBytes)), nil
		}

		// Bounded read closes the Stat -> ReadAll growth race.
		content, err := io.ReadAll(io.LimitReader(file, int64(MaxReadFileBytes)+1))
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to read file '%s': permission denied or read error", relPath)), nil
		}
		if len(content) > MaxReadFileBytes {
			return mcp.NewToolResultError(fmt.Sprintf("file exceeded max read limit (%d bytes) while being read", MaxReadFileBytes)), nil
		}

		text := string(content)
		result := ReadFileOutput{
			Success: true,
			Path:    relPath,
			Content: text,
			Size:    len(content),
		}

		if hasStart || hasEnd {
			sliced, totalLines, actualStart, actualEnd, truncated := sliceLines(text, startLine, hasStart, endLine, hasEnd)
			result.Content = sliced
			result.Size = len(sliced)
			result.TotalLines = totalLines
			result.StartLine = actualStart
			result.EndLine = actualEnd
			result.Truncated = truncated
			return mcp.NewToolResultStructured(result, sliced), nil
		}

		return mcp.NewToolResultStructured(result, text), nil
	})

	// 2. write_file
	writeTool := mcp.NewTool("write_file",
		mcp.WithDescription("Write or replace file content in workspace"),
		mcp.WithString("path", mcp.Required(), mcp.Description("File path relative to workspace root")),
		mcp.WithString("content", mcp.Required(), mcp.Description("Content to write into the file")),
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(true),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithOutputSchema[WriteFileOutput](),
	)

	s.AddTool(writeTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		relPath, err := request.RequireString("path")
		if err != nil || relPath == "" {
			return mcp.NewToolResultError("argument 'path' is required"), nil
		}

		content, err := request.RequireString("content")
		if err != nil {
			return mcp.NewToolResultError("argument 'content' is required"), nil
		}

		root, targetPath, err := security.OpenWorkspacePath(workspaceRoot, relPath)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("security violation: %v", err)), nil
		}
		defer root.Close()

		parentDir := filepath.Dir(targetPath)
		if err := root.MkdirAll(parentDir, 0755); err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to create directory structure for '%s'", relPath)), nil
		}

		if err := root.WriteFile(targetPath, []byte(content), 0644); err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to write file '%s': permission denied or disk error", relPath)), nil
		}

		result := WriteFileOutput{
			Success:      true,
			Path:         relPath,
			BytesWritten: len(content),
		}
		return mcp.NewToolResultStructured(result, fmt.Sprintf("successfully wrote %d bytes to %s", len(content), relPath)), nil
	})

	// 3. list_dir
	listTool := mcp.NewTool("list_dir",
		mcp.WithDescription("List contents of a directory within workspace (directories first, sorted alphabetically)"),
		mcp.WithString("path", mcp.Description("Directory path relative to workspace root (defaults to workspace root if empty)")),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithOutputSchema[ListDirOutput](),
	)

	s.AddTool(listTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		relPath := request.GetString("path", "")

		root, targetPath, err := security.OpenWorkspacePath(workspaceRoot, relPath)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("security violation: %v", err)), nil
		}
		defer root.Close()

		dir, err := root.Open(targetPath)
		if err != nil {
			if os.IsNotExist(err) {
				return mcp.NewToolResultError(fmt.Sprintf("directory not found: %s", relPath)), nil
			}
			return mcp.NewToolResultError(fmt.Sprintf("failed to open directory: %s", relPath)), nil
		}
		defer dir.Close()

		entries, err := dir.ReadDir(MaxListDirEntries + 1)
		if err != nil && err != io.EOF {
			return mcp.NewToolResultError(fmt.Sprintf("failed to read directory: %s", relPath)), nil
		}
		truncated := len(entries) > MaxListDirEntries
		if truncated {
			entries = entries[:MaxListDirEntries]
		}

		sort.Slice(entries, func(i, j int) bool {
			di, dj := entries[i].IsDir(), entries[j].IsDir()
			if di != dj {
				return di
			}
			li, lj := strings.ToLower(entries[i].Name()), strings.ToLower(entries[j].Name())
			if li != lj {
				return li < lj
			}
			return entries[i].Name() < entries[j].Name()
		})

		structuredEntries := make([]DirectoryEntry, 0, len(entries))

		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Directory listing for: %s\n\n", relPath))
		sb.WriteString(fmt.Sprintf("%-30s %-10s %-12s %s\n", "NAME", "TYPE", "SIZE", "MODIFIED"))
		sb.WriteString(strings.Repeat("-", 70) + "\n")

		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil {
				continue
			}

			entryType := "FILE"
			entrySize := info.Size()
			sizeStr := fmt.Sprintf("%d B", entrySize)
			if entry.IsDir() {
				entryType = "DIR"
				entrySize = 0
				sizeStr = "-"
			}

			modified := info.ModTime().UTC().Format(time.RFC3339)
			structuredEntries = append(structuredEntries, DirectoryEntry{
				Name:     entry.Name(),
				Type:     entryType,
				Size:     entrySize,
				Modified: modified,
			})

			sb.WriteString(fmt.Sprintf("%-30s %-10s %-12s %s\n",
				entry.Name(), entryType, sizeStr, info.ModTime().Format("2006-01-02 15:04:05")))
		}
		if truncated {
			sb.WriteString(fmt.Sprintf("\n... [listing truncated after %d entries]\n", MaxListDirEntries))
		}

		result := ListDirOutput{
			Success:   true,
			Path:      relPath,
			Entries:   structuredEntries,
			Count:     len(structuredEntries),
			Truncated: truncated,
		}
		return mcp.NewToolResultStructured(result, sb.String()), nil
	})
}

func parseOptionalLineArg(request mcp.CallToolRequest, name string) (int, bool, error) {
	args := request.GetArguments()
	raw, exists := args[name]
	if !exists || raw == nil {
		return 0, false, nil
	}
	val, ok := raw.(float64)
	if !ok {
		return 0, false, fmt.Errorf("%s must be a positive integer", name)
	}
	if math.IsNaN(val) || math.IsInf(val, 0) || math.Trunc(val) != val || val < 0 {
		return 0, false, fmt.Errorf("%s must be a positive integer", name)
	}
	if val == 0 {
		return 0, false, nil
	}
	if val > float64(math.MaxInt32) {
		return 0, false, fmt.Errorf("%s exceeds supported range", name)
	}
	return int(val), true, nil
}

func sliceLines(text string, startLine int, hasStart bool, endLine int, hasEnd bool) (string, int, int, int, bool) {
	if text == "" {
		return "", 0, 0, 0, false
	}
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	total := len(lines)
	if total == 0 {
		return "", 0, 0, 0, false
	}

	start := 1
	if hasStart {
		start = startLine
	}
	end := total
	if hasEnd {
		end = endLine
	}
	if start > total {
		return "", total, start, 0, start > 1
	}
	truncated := start > 1 || end < total
	if end > total {
		end = total
	}
	return strings.Join(lines[start-1:end], "\n"), total, start, end, truncated
}
