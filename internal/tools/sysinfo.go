package tools

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/updater"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

var startTime = time.Now()

// RegisterSysInfoTool registers system_status, system_info, and check_update tools.
func RegisterSysInfoTool(s *server.MCPServer, serverName string, opts ...RuntimeDeps) {
	deps := resolveDeps(opts)
	resolvedName := strings.TrimSpace(serverName)
	if resolvedName == "" {
		resolvedName = deps.ServerName
	}

	statusHandler := func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)

		uptime := time.Since(startTime).Truncate(time.Second)
		upInfo := updater.GetInfo()
		hostname, _ := os.Hostname()

		var sb strings.Builder
		sb.WriteString("=== Server & Version Information ===\n")
		sb.WriteString(fmt.Sprintf("Server Name:       %s\n", resolvedName))
		if hostname != "" {
			sb.WriteString(fmt.Sprintf("Hostname:          %s\n", hostname))
		}
		sb.WriteString(fmt.Sprintf("Server Version:    %s\n", updater.CurrentVersion))
		sb.WriteString(fmt.Sprintf("Permission Mode:   %s\n", deps.Mode))
		sb.WriteString(fmt.Sprintf("Cloudflare Access: %v\n", deps.CFAccessEnabled))
		if deps.CustomToolsCount > 0 {
			sb.WriteString(fmt.Sprintf("Custom Recipes:    %d\n", deps.CustomToolsCount))
		}
		if upInfo.HasUpdate {
			sb.WriteString(fmt.Sprintf("Update Available:  YES (%s)\n", upInfo.LatestVersion))
			sb.WriteString(fmt.Sprintf("Release URL:       %s\n\n", upInfo.ReleaseURL))
		} else {
			sb.WriteString("Update Available:  Up to date\n\n")
		}

		sb.WriteString("=== System & Runtime Information ===\n")
		sb.WriteString(fmt.Sprintf("OS / Architecture: %s / %s\n", runtime.GOOS, runtime.GOARCH))
		sb.WriteString(fmt.Sprintf("Logical CPUs:      %d\n", runtime.NumCPU()))
		sb.WriteString(fmt.Sprintf("Active Goroutines: %d\n", runtime.NumGoroutine()))
		sb.WriteString(fmt.Sprintf("Server Uptime:     %s\n\n", uptime))

		sb.WriteString("=== Memory Metrics (Process) ===\n")
		sb.WriteString(fmt.Sprintf("Allocated RAM:     %.2f MB\n", float64(m.Alloc)/1024/1024))
		sb.WriteString(fmt.Sprintf("Go Runtime Sys:    %.2f MB\n", float64(m.Sys)/1024/1024))
		sb.WriteString(fmt.Sprintf("Heap Allocated:    %.2f MB\n", float64(m.HeapAlloc)/1024/1024))
		sb.WriteString(fmt.Sprintf("GC Cycles:         %d\n", m.NumGC))

		result := SystemStatusOutput{
			ServerName:       resolvedName,
			Hostname:         hostname,
			Version:          updater.CurrentVersion,
			LatestVersion:    upInfo.LatestVersion,
			UpdateAvailable:  upInfo.HasUpdate,
			ReleaseURL:       upInfo.ReleaseURL,
			PermissionMode:   string(deps.Mode),
			CloudflareAccess: deps.CFAccessEnabled,
			CustomToolsCount: deps.CustomToolsCount,
			OS:               runtime.GOOS,
			Architecture:     runtime.GOARCH,
			LogicalCPUs:      runtime.NumCPU(),
			Goroutines:       runtime.NumGoroutine(),
			UptimeSeconds:    int64(uptime / time.Second),
			AllocatedRAMMB:   float64(m.Alloc) / 1024 / 1024,
			RuntimeSysMB:     float64(m.Sys) / 1024 / 1024,
			HeapAllocatedMB:  float64(m.HeapAlloc) / 1024 / 1024,
			GCCycles:         m.NumGC,
		}

		return mcp.NewToolResultStructured(result, sb.String()), nil
	}

	toolStatus := mcp.NewTool("system_status",
		mcp.WithDescription("Get server name, hostname, permission mode, Cloudflare Access status, OS/architecture, CPU, Go process memory/runtime metrics, and version update information. Read-only tool."),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithOutputSchema[SystemStatusOutput](),
	)
	s.AddTool(toolStatus, statusHandler)

	toolInfo := mcp.NewTool("system_info",
		mcp.WithDescription("Alias for system_status"),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithOutputSchema[SystemStatusOutput](),
	)
	s.AddTool(toolInfo, statusHandler)

	checkUpdateTool := mcp.NewTool("check_update",
		mcp.WithDescription("Check GitHub for the latest CFmcp release and compare with current version. Read-only tool."),
		mcp.WithBoolean("force", mcp.Description("Optional. Set true to bypass cache and check GitHub API immediately")),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(true),
		mcp.WithOutputSchema[CheckUpdateOutput](),
	)
	s.AddTool(checkUpdateTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		force := request.GetBool("force", false)
		info := updater.Check(ctx, force)

		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Current Version: %s\n", info.CurrentVersion))
		sb.WriteString(fmt.Sprintf("Latest Release:  %s\n", info.LatestVersion))
		if info.HasUpdate {
			sb.WriteString(fmt.Sprintf("Status: New CFmcp version available!\nRelease URL: %s\n", info.ReleaseURL))
			sb.WriteString("To update on Linux/macOS, run: ./scripts/daemon.sh update (or re-run scripts/install.sh / scripts/install.ps1)\n")
		} else {
			sb.WriteString("Status: You are running the latest CFmcp version.\n")
		}
		if info.CheckError != "" {
			sb.WriteString(fmt.Sprintf("Notice: %s\n", info.CheckError))
		}
		result := CheckUpdateOutput{
			CurrentVersion: info.CurrentVersion,
			LatestVersion:  info.LatestVersion,
			HasUpdate:      info.HasUpdate,
			ReleaseURL:     info.ReleaseURL,
			ReleaseName:    info.ReleaseName,
			CheckError:     info.CheckError,
		}
		if !info.PublishedAt.IsZero() {
			result.PublishedAt = info.PublishedAt.UTC().Format(time.RFC3339)
		}
		if !info.CheckedAt.IsZero() {
			result.CheckedAt = info.CheckedAt.UTC().Format(time.RFC3339)
		}
		return mcp.NewToolResultStructured(result, sb.String()), nil
	})
}
