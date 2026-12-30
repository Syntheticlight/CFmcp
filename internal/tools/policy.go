package tools

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/audit"
	"github.com/Syntheticlight/CFmcp/internal/auth"
)

// PermissionMode controls which tools a CFmcp server instance exposes.
type PermissionMode string

const (
	ModeReadOnly  PermissionMode = "readonly"
	ModeWorkspace PermissionMode = "workspace"
	ModeFull      PermissionMode = "full"
)

// ParsePermissionMode validates and normalizes a permission mode string.
func ParsePermissionMode(raw string) (PermissionMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(ModeFull):
		return ModeFull, nil
	case string(ModeWorkspace):
		return ModeWorkspace, nil
	case string(ModeReadOnly), "read-only", "read_only":
		return ModeReadOnly, nil
	default:
		return "", fmt.Errorf("invalid permission mode %q (allowed: readonly, workspace, full)", raw)
	}
}

// CommandPolicy applies optional allowlist/denylist guards to shell execution.
type CommandPolicy struct {
	AllowCommands []string
	DenyPatterns  []string
}

// Check evaluates command against AllowCommands and DenyPatterns.
func (p CommandPolicy) Check(command string) error {
	trimmed := strings.TrimSpace(command)
	lower := strings.ToLower(trimmed)
	for _, pat := range p.DenyPatterns {
		d := strings.ToLower(strings.TrimSpace(pat))
		if d != "" && strings.Contains(lower, d) {
			return fmt.Errorf("command denied by DENY_PATTERNS policy")
		}
	}
	if len(p.AllowCommands) > 0 {
		allowed := false
		fields := strings.Fields(trimmed)
		first := ""
		if len(fields) > 0 {
			first = fields[0]
		}
		for _, entry := range p.AllowCommands {
			e := strings.TrimSpace(entry)
			if e == "" {
				continue
			}
			if strings.EqualFold(first, e) || strings.HasPrefix(trimmed, e+" ") || trimmed == e {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("command %q is not allowed by ALLOW_COMMANDS policy", first)
		}
	}
	return nil
}

// RuntimeDeps carries optional runtime dependencies shared across tools.
type RuntimeDeps struct {
	Mode             PermissionMode
	CommandPolicy    CommandPolicy
	Audit            *audit.Logger
	ServerName       string
	CFAccessEnabled  bool
	CustomToolsCount int
}

func resolveDeps(opts []RuntimeDeps) RuntimeDeps {
	if len(opts) > 0 {
		d := opts[0]
		if d.Mode == "" {
			d.Mode = ModeFull
		}
		if d.ServerName == "" {
			d.ServerName = "CFmcp"
		}
		return d
	}
	return RuntimeDeps{Mode: ModeFull, ServerName: "CFmcp"}
}

func requireRole(header http.Header, needsWrite bool) (auth.RequestMeta, error) {
	meta := auth.ResolveRequestMeta(header)
	if needsWrite && meta.Role == auth.RoleReadOnly {
		return meta, fmt.Errorf("forbidden: read-only token cannot invoke this tool")
	}
	return meta, nil
}

func recordAudit(logger *audit.Logger, tool string, meta auth.RequestMeta, start time.Time, status, errMsg string) {
	if logger == nil {
		return
	}
	logger.Log(audit.Entry{
		Timestamp:  time.Now().UTC(),
		Tool:       tool,
		Role:       meta.Role,
		ClientIP:   meta.ClientIP,
		Country:    meta.Country,
		CFRay:      meta.CFRay,
		CFIdentity: meta.CFIdentity,
		DurationMs: time.Since(start).Milliseconds(),
		Status:     status,
		Error:      errMsg,
	})
}

// SplitCSVList parses a comma-separated environment value into trimmed non-empty entries.
func SplitCSVList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
