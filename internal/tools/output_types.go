package tools

// CommandOutput is the structured result returned by execute_command.
type CommandOutput struct {
	Success         bool   `json:"success"`
	Stdout          string `json:"stdout"`
	Stderr          string `json:"stderr"`
	ExitCode        int    `json:"exit_code"`
	DurationMs      int64  `json:"duration_ms"`
	TimedOut        bool   `json:"timed_out"`
	StdoutTruncated bool   `json:"stdout_truncated"`
	StderrTruncated bool   `json:"stderr_truncated"`
}

// ReadFileOutput is the structured result returned by read_file.
type ReadFileOutput struct {
	Success    bool   `json:"success"`
	Path       string `json:"path"`
	Content    string `json:"content"`
	Size       int    `json:"size"`
	TotalLines int    `json:"total_lines,omitempty"`
	StartLine  int    `json:"start_line,omitempty"`
	EndLine    int    `json:"end_line,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// WriteFileOutput is the structured result returned by write_file.
type WriteFileOutput struct {
	Success      bool   `json:"success"`
	Path         string `json:"path"`
	BytesWritten int    `json:"bytes_written"`
}

// EditFileOutput is the structured result returned by edit_file.
type EditFileOutput struct {
	Success      bool   `json:"success"`
	Path         string `json:"path"`
	Replacements int    `json:"replacements"`
	BytesWritten int    `json:"bytes_written"`
}

// DirectoryEntry describes one list_dir entry.
type DirectoryEntry struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

// ListDirOutput is the structured result returned by list_dir.
type ListDirOutput struct {
	Success   bool             `json:"success"`
	Path      string           `json:"path"`
	Entries   []DirectoryEntry `json:"entries"`
	Count     int              `json:"count"`
	Truncated bool             `json:"truncated"`
}

// SearchFilesOutput is the structured result returned by search_files.
type SearchFilesOutput struct {
	Success   bool     `json:"success"`
	Pattern   string   `json:"pattern"`
	Matches   []string `json:"matches"`
	Count     int      `json:"count"`
	Truncated bool     `json:"truncated"`
}

// GrepMatch represents one matching line returned by grep_text.
type GrepMatch struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// GrepTextOutput is the structured result returned by grep_text.
type GrepTextOutput struct {
	Success   bool        `json:"success"`
	Query     string      `json:"query"`
	Matches   []GrepMatch `json:"matches"`
	Count     int         `json:"count"`
	Truncated bool        `json:"truncated"`
}

// StartTaskOutput is the structured result returned by start_task.
type StartTaskOutput struct {
	Success   bool   `json:"success"`
	TaskID    string `json:"task_id"`
	Status    string `json:"status"`
	StartedAt string `json:"started_at"`
}

// TaskSummary summarizes an async background task for list_tasks.
type TaskSummary struct {
	TaskID     string `json:"task_id"`
	Status     string `json:"status"`
	ExitCode   int    `json:"exit_code"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// TaskStatusOutput is the structured result returned by task_status.
type TaskStatusOutput struct {
	Success    bool   `json:"success"`
	TaskID     string `json:"task_id"`
	Status     string `json:"status"`
	ExitCode   int    `json:"exit_code"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	DurationMs int64  `json:"duration_ms"`
	Output     string `json:"output"`
	Offset     int    `json:"offset"`
	NextOffset int    `json:"next_offset"`
	TotalBytes int    `json:"total_bytes"`
	HasMore    bool   `json:"has_more"`
	Truncated  bool   `json:"truncated"`
}

// ListTasksOutput is the structured result returned by list_tasks.
type ListTasksOutput struct {
	Success bool          `json:"success"`
	Tasks   []TaskSummary `json:"tasks"`
	Count   int           `json:"count"`
}

// StopTaskOutput is the structured result returned by stop_task.
type StopTaskOutput struct {
	Success bool   `json:"success"`
	TaskID  string `json:"task_id"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// SystemStatusOutput is the structured result returned by system_status/system_info.
type SystemStatusOutput struct {
	ServerName       string  `json:"server_name,omitempty"`
	Hostname         string  `json:"hostname,omitempty"`
	Version          string  `json:"version"`
	LatestVersion    string  `json:"latest_version"`
	UpdateAvailable  bool    `json:"update_available"`
	ReleaseURL       string  `json:"release_url,omitempty"`
	PermissionMode   string  `json:"permission_mode,omitempty"`
	CloudflareAccess bool    `json:"cloudflare_access"`
	CustomToolsCount int     `json:"custom_tools_count"`
	OS               string  `json:"os"`
	Architecture     string  `json:"architecture"`
	LogicalCPUs      int     `json:"logical_cpus"`
	Goroutines       int     `json:"goroutines"`
	UptimeSeconds    int64   `json:"uptime_seconds"`
	AllocatedRAMMB   float64 `json:"allocated_ram_mb"`
	RuntimeSysMB     float64 `json:"runtime_sys_mb"`
	HeapAllocatedMB  float64 `json:"heap_allocated_mb"`
	GCCycles         uint32  `json:"gc_cycles"`
}

// CheckUpdateOutput is the structured result returned by check_update.
type CheckUpdateOutput struct {
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	HasUpdate      bool   `json:"has_update"`
	ReleaseURL     string `json:"release_url,omitempty"`
	ReleaseName    string `json:"release_name,omitempty"`
	PublishedAt    string `json:"published_at,omitempty"`
	CheckedAt      string `json:"checked_at,omitempty"`
	CheckError     string `json:"check_error,omitempty"`
}
