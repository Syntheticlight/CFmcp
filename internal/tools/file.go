package tools

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/security"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const (
	MaxReadFileBytes   = 10 * 1024 * 1024 // 10 MB limit for single file read
	MaxListDirEntries  = 2000             // bound directory listing output and memory
	MaxSearchResults   = 1000
	MaxGrepFileBytes   = 2 * 1024 * 1024
	DefaultGrepMatches = 100
	MaxGrepMatches     = 500
)

var defaultIgnoredDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
}

// RegisterFileTools registers workspace file tools according to permission mode.
// Read-only tools (read_file, list_dir, search_files, grep_text) are always registered.
// Mutating tools (write_file, edit_file) are skipped in ModeReadOnly.
func RegisterFileTools(s *server.MCPServer, workspaceRoot string, opts ...RuntimeDeps) {
	deps := resolveDeps(opts)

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
		start := time.Now()
		meta, _ := requireRole(request.Header, false)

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
			recordAudit(deps.Audit, "read_file", meta, start, "denied", "path outside workspace")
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

		recordAudit(deps.Audit, "read_file", meta, start, "ok", "")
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

	// 2. list_dir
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
		start := time.Now()
		meta, _ := requireRole(request.Header, false)
		relPath := request.GetString("path", "")

		root, targetPath, err := security.OpenWorkspacePath(workspaceRoot, relPath)
		if err != nil {
			recordAudit(deps.Audit, "list_dir", meta, start, "denied", "path outside workspace")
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

		recordAudit(deps.Audit, "list_dir", meta, start, "ok", "")
		result := ListDirOutput{
			Success:   true,
			Path:      relPath,
			Entries:   structuredEntries,
			Count:     len(structuredEntries),
			Truncated: truncated,
		}
		return mcp.NewToolResultStructured(result, sb.String()), nil
	})

	// 3. search_files
	searchTool := mcp.NewTool("search_files",
		mcp.WithDescription("Search files inside the workspace by glob pattern or case-insensitive substring (never follows symlinks; skips .git and node_modules)."),
		mcp.WithString("pattern", mcp.Required(), mcp.Description("Glob pattern (e.g. '*.go', '*.md') or substring to match against relative path")),
		mcp.WithString("path", mcp.Description("Optional sub-directory relative to workspace root")),
		mcp.WithNumber("max_results", mcp.Description("Optional max results (default 200, cap 1000)")),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithOutputSchema[SearchFilesOutput](),
	)

	s.AddTool(searchTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		start := time.Now()
		meta, _ := requireRole(request.Header, false)

		pattern, err := request.RequireString("pattern")
		if err != nil || strings.TrimSpace(pattern) == "" {
			return mcp.NewToolResultError("argument 'pattern' is required"), nil
		}
		pattern = strings.TrimSpace(pattern)
		baseRel := request.GetString("path", "")
		maxResults := int(request.GetFloat("max_results", 200))
		if maxResults <= 0 || maxResults > MaxSearchResults {
			maxResults = MaxSearchResults
		}

		root, startRel, err := security.OpenWorkspacePath(workspaceRoot, baseRel)
		if err != nil {
			recordAudit(deps.Audit, "search_files", meta, start, "denied", "path outside workspace")
			return mcp.NewToolResultError(fmt.Sprintf("security violation: %v", err)), nil
		}
		defer root.Close()

		var matches []string
		truncated := false
		isGlob := strings.ContainsAny(pattern, "*?[")
		lowerPattern := strings.ToLower(pattern)

		walkRootDir(root, startRel, func(relSlash string, _ os.DirEntry) bool {
			if ctx.Err() != nil {
				truncated = true
				return false
			}
			matched := false
			if isGlob {
				base := path.Base(relSlash)
				if ok, _ := path.Match(strings.ToLower(pattern), strings.ToLower(base)); ok {
					matched = true
				} else if ok, _ := path.Match(strings.ToLower(pattern), strings.ToLower(relSlash)); ok {
					matched = true
				}
			} else if strings.Contains(strings.ToLower(relSlash), lowerPattern) {
				matched = true
			}
			if matched {
				if len(matches) >= maxResults {
					truncated = true
					return false
				}
				matches = append(matches, relSlash)
			}
			return true
		})

		sort.Strings(matches)
		if matches == nil {
			matches = []string{}
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Found %d matching file(s) for %q\n", len(matches), pattern))
		for _, m := range matches {
			sb.WriteString(m + "\n")
		}
		if truncated {
			sb.WriteString("... [results truncated]\n")
		}

		recordAudit(deps.Audit, "search_files", meta, start, "ok", "")
		return mcp.NewToolResultStructured(SearchFilesOutput{
			Success:   true,
			Pattern:   pattern,
			Matches:   matches,
			Count:     len(matches),
			Truncated: truncated,
		}, sb.String()), nil
	})

	// 4. grep_text
	grepTool := mcp.NewTool("grep_text",
		mcp.WithDescription("Search text inside workspace files (literal or regex). Skips binary files, symlinks, .git, node_modules, and files >2MB."),
		mcp.WithString("query", mcp.Required(), mcp.Description("Literal text or regular expression (when regex=true)")),
		mcp.WithString("path", mcp.Description("Optional sub-directory relative to workspace root")),
		mcp.WithString("glob", mcp.Description("Optional filename glob filter, e.g. '*.go' or '*.txt'")),
		mcp.WithBoolean("regex", mcp.Description("Interpret query as a regular expression")),
		mcp.WithBoolean("case_sensitive", mcp.Description("Case-sensitive match (default false)")),
		mcp.WithNumber("max_matches", mcp.Description("Max matches to return (default 100, cap 500)")),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithOutputSchema[GrepTextOutput](),
	)

	s.AddTool(grepTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		start := time.Now()
		meta, _ := requireRole(request.Header, false)

		query, err := request.RequireString("query")
		if err != nil || query == "" {
			return mcp.NewToolResultError("argument 'query' is required"), nil
		}
		baseRel := request.GetString("path", "")
		globFilter := strings.TrimSpace(request.GetString("glob", ""))
		useRegex := request.GetBool("regex", false)
		caseSensitive := request.GetBool("case_sensitive", false)
		maxMatches := int(request.GetFloat("max_matches", DefaultGrepMatches))
		if maxMatches <= 0 || maxMatches > MaxGrepMatches {
			maxMatches = DefaultGrepMatches
		}

		var re *regexp.Regexp
		if useRegex {
			expr := query
			if !caseSensitive {
				expr = "(?i)" + expr
			}
			re, err = regexp.Compile(expr)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("invalid regex: %v", err)), nil
			}
		}
		lowerQuery := strings.ToLower(query)

		root, startRel, err := security.OpenWorkspacePath(workspaceRoot, baseRel)
		if err != nil {
			recordAudit(deps.Audit, "grep_text", meta, start, "denied", "path outside workspace")
			return mcp.NewToolResultError(fmt.Sprintf("security violation: %v", err)), nil
		}
		defer root.Close()

		matches := make([]GrepMatch, 0)
		truncated := false

		walkRootDir(root, startRel, func(relSlash string, _ os.DirEntry) bool {
			if ctx.Err() != nil {
				truncated = true
				return false
			}
			if globFilter != "" {
				if ok, _ := path.Match(strings.ToLower(globFilter), strings.ToLower(path.Base(relSlash))); !ok {
					return true
				}
			}
			fsPath := filepath.FromSlash(relSlash)
			f, err := root.Open(fsPath)
			if err != nil {
				return true
			}
			info, err := f.Stat()
			if err != nil || info.IsDir() || info.Size() > MaxGrepFileBytes {
				_ = f.Close()
				return true
			}
			data, err := io.ReadAll(io.LimitReader(f, MaxGrepFileBytes+1))
			_ = f.Close()
			if err != nil || len(data) > MaxGrepFileBytes || bytes.IndexByte(data, 0) != -1 {
				return true
			}

			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			for idx, line := range lines {
				hit := false
				if useRegex {
					hit = re.MatchString(line)
				} else if caseSensitive {
					hit = strings.Contains(line, query)
				} else {
					hit = strings.Contains(strings.ToLower(line), lowerQuery)
				}
				if hit {
					if len(matches) >= maxMatches {
						truncated = true
						return false
					}
					snippet := line
					if len(snippet) > 300 {
						snippet = snippet[:300] + "..."
					}
					matches = append(matches, GrepMatch{Path: relSlash, Line: idx + 1, Text: snippet})
				}
			}
			return true
		})

		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Found %d match(es) for %q\n", len(matches), query))
		for _, m := range matches {
			sb.WriteString(fmt.Sprintf("%s:%d: %s\n", m.Path, m.Line, m.Text))
		}
		if truncated {
			sb.WriteString("... [matches truncated]\n")
		}

		recordAudit(deps.Audit, "grep_text", meta, start, "ok", "")
		return mcp.NewToolResultStructured(GrepTextOutput{
			Success:   true,
			Query:     query,
			Matches:   matches,
			Count:     len(matches),
			Truncated: truncated,
		}, sb.String()), nil
	})

	if deps.Mode == ModeReadOnly {
		return
	}

	// 5. write_file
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
		start := time.Now()
		meta, roleErr := requireRole(request.Header, true)
		if roleErr != nil {
			recordAudit(deps.Audit, "write_file", meta, start, "denied", roleErr.Error())
			return mcp.NewToolResultError(roleErr.Error()), nil
		}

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
			recordAudit(deps.Audit, "write_file", meta, start, "denied", "path outside workspace")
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

		recordAudit(deps.Audit, "write_file", meta, start, "ok", "")
		return mcp.NewToolResultStructured(WriteFileOutput{
			Success:      true,
			Path:         relPath,
			BytesWritten: len(content),
		}, fmt.Sprintf("successfully wrote %d bytes to %s", len(content), relPath)), nil
	})

	// 6. edit_file
	editTool := mcp.NewTool("edit_file",
		mcp.WithDescription("Replace a unique substring (or all occurrences with replace_all=true) inside a workspace file without overwriting the entire file."),
		mcp.WithString("path", mcp.Required(), mcp.Description("File path relative to workspace root")),
		mcp.WithString("old_text", mcp.Required(), mcp.Description("Exact text to search for")),
		mcp.WithString("new_text", mcp.Required(), mcp.Description("Replacement text")),
		mcp.WithBoolean("replace_all", mcp.Description("Replace all occurrences instead of requiring a unique match (default false)")),
		mcp.WithReadOnlyHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(true),
		mcp.WithIdempotentHintAnnotation(false),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithOutputSchema[EditFileOutput](),
	)

	s.AddTool(editTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		start := time.Now()
		meta, roleErr := requireRole(request.Header, true)
		if roleErr != nil {
			recordAudit(deps.Audit, "edit_file", meta, start, "denied", roleErr.Error())
			return mcp.NewToolResultError(roleErr.Error()), nil
		}

		relPath, err := request.RequireString("path")
		if err != nil || relPath == "" {
			return mcp.NewToolResultError("argument 'path' is required"), nil
		}
		oldText, err := request.RequireString("old_text")
		if err != nil || oldText == "" {
			return mcp.NewToolResultError("argument 'old_text' must be a non-empty string"), nil
		}
		newText, err := request.RequireString("new_text")
		if err != nil {
			return mcp.NewToolResultError("argument 'new_text' is required"), nil
		}
		replaceAll := request.GetBool("replace_all", false)

		root, targetPath, err := security.OpenWorkspacePath(workspaceRoot, relPath)
		if err != nil {
			recordAudit(deps.Audit, "edit_file", meta, start, "denied", "path outside workspace")
			return mcp.NewToolResultError(fmt.Sprintf("security violation: %v", err)), nil
		}
		defer root.Close()

		f, err := root.Open(targetPath)
		if err != nil {
			if os.IsNotExist(err) {
				return mcp.NewToolResultError(fmt.Sprintf("file not found: %s", relPath)), nil
			}
			return mcp.NewToolResultError(fmt.Sprintf("failed to open file '%s'", relPath)), nil
		}
		info, err := f.Stat()
		if err != nil || info.IsDir() || info.Size() > MaxReadFileBytes {
			_ = f.Close()
			return mcp.NewToolResultError("target is a directory or exceeds max file size"), nil
		}
		raw, err := io.ReadAll(io.LimitReader(f, int64(MaxReadFileBytes)+1))
		_ = f.Close()
		if err != nil || len(raw) > MaxReadFileBytes {
			return mcp.NewToolResultError("failed to read file or file exceeds max size"), nil
		}

		src := string(raw)
		occurrences := strings.Count(src, oldText)
		if occurrences == 0 {
			return mcp.NewToolResultError("old_text was not found in file"), nil
		}
		if !replaceAll && occurrences > 1 {
			return mcp.NewToolResultError(fmt.Sprintf("old_text matched %d times; provide more context or set replace_all=true", occurrences)), nil
		}

		var updated string
		replacements := 1
		if replaceAll {
			updated = strings.ReplaceAll(src, oldText, newText)
			replacements = occurrences
		} else {
			updated = strings.Replace(src, oldText, newText, 1)
		}

		if err := root.WriteFile(targetPath, []byte(updated), info.Mode().Perm()); err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to write edited file '%s'", relPath)), nil
		}

		recordAudit(deps.Audit, "edit_file", meta, start, "ok", "")
		return mcp.NewToolResultStructured(EditFileOutput{
			Success:      true,
			Path:         relPath,
			Replacements: replacements,
			BytesWritten: len(updated),
		}, fmt.Sprintf("updated %s (%d replacement(s), %d bytes)", relPath, replacements, len(updated))), nil
	})
}

func walkRootDir(root *os.Root, startRel string, fn func(relSlash string, entry os.DirEntry) bool) {
	var visit func(dirRel string) bool
	visit = func(dirRel string) bool {
		dir, err := root.Open(dirRel)
		if err != nil {
			return true
		}
		entries, err := dir.ReadDir(-1)
		_ = dir.Close()
		if err != nil {
			return true
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := entry.Name()
			if entry.IsDir() {
				if defaultIgnoredDirs[name] {
					continue
				}
				sub := name
				if dirRel != "." && dirRel != "" {
					sub = filepath.Join(dirRel, name)
				}
				if !visit(sub) {
					return false
				}
				continue
			}
			rel := name
			if dirRel != "." && dirRel != "" {
				rel = filepath.Join(dirRel, name)
			}
			if !fn(filepath.ToSlash(rel), entry) {
				return false
			}
		}
		return true
	}
	visit(startRel)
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
