package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/cf"
	"github.com/Syntheticlight/CFmcp/internal/server"
	"github.com/Syntheticlight/CFmcp/internal/tools"
	"github.com/Syntheticlight/CFmcp/internal/updater"
)

func init() {
	// Auto-inject Termux user bin into PATH on Android / Linux edge devices if present
	termuxBin := "/data/data/com.termux/files/usr/bin"
	if _, err := os.Stat(termuxBin); err == nil {
		path := os.Getenv("PATH")
		if !strings.Contains(path, termuxBin) {
			_ = os.Setenv("PATH", termuxBin+":"+path)
		}
	}
}

func main() {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		switch os.Args[1] {
		case "serve":
			runServe(os.Args[2:])
			return
		case "init":
			runInit(os.Args[2:])
			return
		case "cf-setup":
			runCFSetup(os.Args[2:])
			return
		case "tunnel":
			runTunnel(os.Args[2:])
			return
		case "service":
			runService(os.Args[2:])
			return
		case "version":
			fmt.Printf("CFmcp %s (%s/%s)\n", updater.CurrentVersion, runtime.GOOS, runtime.GOARCH)
			return
		case "help":
			printUsage()
			return
		}
	}
	runServe(os.Args[1:])
}

func printUsage() {
	fmt.Printf(`CFmcp %s — Lightweight remote MCP server native to Cloudflare Tunnel

Usage:
  CFmcp [serve] [flags]      Start the MCP server (default)
  CFmcp init [flags]         Generate .env with a high-entropy token and client setup hints
  CFmcp cf-setup [flags]     Configure Cloudflare Tunnel ingress + proxied DNS CNAME via API
  CFmcp tunnel <quick|status> Manage temporary Quick Tunnel or probe local cloudflared
  CFmcp service <install|uninstall|status>  Manage auto-start service (systemd/Windows/launchd/runit)
  CFmcp version              Print version and platform
`, updater.CurrentVersion)
}

func runServe(args []string) {
	loadDotEnv(".env", "../.env")

	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	hostFlag := fs.String("host", getEnvStr("HOST", ""), "Server bind address (e.g. 127.0.0.1; empty binds all interfaces)")
	portFlag := fs.Int("port", getEnvInt("PORT", 2232), "Server listening port")
	nameFlag := fs.String("name", getEnvStr("SERVER_NAME", "CFmcp"), "MCP server display name reported during initialize and system_status")
	workspaceFlag := fs.String("workspace", getEnvStr("WORKSPACE_PATH", "."), "Allowed workspace directory")
	timeoutFlag := fs.Int("timeout", getEnvInt("EXEC_TIMEOUT", 120), "Default execution timeout in seconds")
	modeFlag := fs.String("mode", getEnvStr("PERMISSION_MODE", "full"), "Permission mode: readonly, workspace, or full")
	toolsFlag := fs.String("tools", getEnvStr("TOOLS_CONFIG", ""), "Optional path to declarative custom tools YAML/JSON file")
	auditFlag := fs.String("audit-log", getEnvStr("AUDIT_LOG_PATH", ""), "Optional path to JSONL audit log file")
	quickTunnelFlag := fs.Bool("quick-tunnel", false, "Auto-start a temporary Cloudflare Quick Tunnel (trycloudflare.com)")

	_ = fs.Parse(args)

	mode, err := tools.ParsePermissionMode(*modeFlag)
	if err != nil {
		log.Fatalf("[FATAL] %v", err)
	}

	authToken := strings.TrimSpace(os.Getenv("AUTH_TOKEN"))
	readOnlyToken := strings.TrimSpace(os.Getenv("READONLY_TOKEN"))
	cfTeam := strings.TrimSpace(os.Getenv("CF_ACCESS_TEAM_DOMAIN"))
	cfAud := strings.TrimSpace(os.Getenv("CF_ACCESS_AUD"))
	cfRequired := getEnvBool("CF_ACCESS_REQUIRED", false)

	var accessVerifier *cf.AccessVerifier
	if cfTeam != "" || cfAud != "" {
		accessVerifier, err = cf.NewAccessVerifier(cf.AccessConfig{
			TeamDomain: cfTeam,
			Audience:   cfAud,
		})
		if err != nil {
			log.Fatalf("[FATAL] Cloudflare Access configuration error: %v", err)
		}
	}

	if err := validateSecurityConfig(authToken, readOnlyToken, accessVerifier != nil, cfRequired); err != nil {
		log.Fatalf("[FATAL] %v", err)
	}

	serverName := strings.TrimSpace(*nameFlag)
	if serverName == "" {
		serverName = "CFmcp"
	}

	cfg := server.ServerConfig{
		Host:            strings.TrimSpace(*hostFlag),
		Port:            *portFlag,
		ServerName:      serverName,
		AuthToken:       authToken,
		ReadOnlyToken:   readOnlyToken,
		WorkspacePath:   *workspaceFlag,
		ExecTimeout:     time.Duration(*timeoutFlag) * time.Second,
		Mode:            mode,
		CommandPolicy:   tools.CommandPolicy{AllowCommands: tools.SplitCSVList(os.Getenv("ALLOW_COMMANDS")), DenyPatterns: tools.SplitCSVList(os.Getenv("DENY_PATTERNS"))},
		AuditLogPath:    strings.TrimSpace(*auditFlag),
		MaxLogBytes:     int64(getEnvInt("MAX_LOG_BYTES", 10485760)),
		ToolsConfigPath: strings.TrimSpace(*toolsFlag),
		AccessVerifier:  accessVerifier,
		AccessRequired:  cfRequired,
	}

	srv, err := server.NewServer(cfg)
	if err != nil {
		log.Fatalf("[FATAL] Failed to initialize CFmcp Server: %v", err)
	}

	stopChan := make(chan os.Signal, 1)
	signal.Notify(stopChan, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stopChan)

	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- srv.Start()
	}()

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	updater.StartBackgroundChecker(bgCtx)

	listenDisplay := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	healthHost := cfg.Host
	if healthHost == "" || healthHost == "0.0.0.0" || healthHost == "::" {
		healthHost = "127.0.0.1"
	}
	localHealthBase := fmt.Sprintf("http://%s:%d", healthHost, cfg.Port)

	var stopQuickTunnel func()
	quickURL := ""
	if *quickTunnelFlag {
		fmt.Println("[INFO] Starting temporary Cloudflare Quick Tunnel...")
		u, stopFn, qErr := cf.StartQuickTunnel(bgCtx, localHealthBase, nil)
		if qErr != nil {
			bgCancel()
			_ = srv.Shutdown(context.Background())
			log.Fatalf("[FATAL] Quick Tunnel failed: %v", qErr)
		}
		quickURL = u
		stopQuickTunnel = stopFn
	}

	fmt.Println("==========================================================================")
	fmt.Println("                 CFmcp - Go Remote MCP Server                             ")
	fmt.Println("==========================================================================")
	fmt.Printf(" Server Name:     %s\n", serverName)
	fmt.Printf(" Version:         %s\n", updater.CurrentVersion)
	fmt.Printf(" Permission Mode: %s\n", cfg.Mode)
	fmt.Printf(" Listen Address:  %s\n", listenDisplay)
	fmt.Printf(" Workspace Path:  %s\n", cfg.WorkspacePath)
	fmt.Printf(" Health Endpoint: %s/health\n", localHealthBase)
	fmt.Printf(" CF Access JWT:   %v (required=%v)\n", accessVerifier != nil, cfRequired)
	if cfg.ReadOnlyToken != "" {
		fmt.Println(" Read-Only Token: CONFIGURED")
	}
	if cfg.ToolsConfigPath != "" {
		fmt.Printf(" Custom Recipes:  %s\n", cfg.ToolsConfigPath)
	}
	if cfg.AuditLogPath != "" {
		fmt.Printf(" Audit Log:       %s\n", cfg.AuditLogPath)
	}
	if quickURL != "" {
		fmt.Printf(" Quick Tunnel:    %s\n", quickURL)
		fmt.Printf(" Quick MCP Path:  %s/mcp/<AUTH_TOKEN>\n", quickURL)
	}
	fmt.Println("==========================================================================")

	select {
	case err := <-serverErrors:
		bgCancel()
		if stopQuickTunnel != nil {
			stopQuickTunnel()
		}
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("[FATAL] HTTP server failed: %v", err)
		}
		return
	case <-stopChan:
	}
	log.Println("[INFO] Interrupt signal received, initiating graceful shutdown...")
	bgCancel()
	if stopQuickTunnel != nil {
		stopQuickTunnel()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[ERROR] Shutdown error: %v", err)
	} else {
		log.Println("[INFO] CFmcp Server stopped cleanly.")
	}
}

func validateSecurityConfig(authToken, readOnlyToken string, hasCFAccess, cfRequired bool) error {
	if cfRequired && !hasCFAccess {
		return fmt.Errorf("CF_ACCESS_REQUIRED=true requires CF_ACCESS_TEAM_DOMAIN and CF_ACCESS_AUD")
	}
	if authToken == "" && readOnlyToken == "" && !hasCFAccess {
		return fmt.Errorf("configure AUTH_TOKEN (recommended), READONLY_TOKEN, or Cloudflare Access (CF_ACCESS_TEAM_DOMAIN + CF_ACCESS_AUD)")
	}
	return nil
}

func getEnvStr(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		if i, err := strconv.Atoi(val); err == nil {
			return i
		}
	}
	return defaultVal
}

func getEnvBool(key string, defaultVal bool) bool {
	if val := os.Getenv(key); val != "" {
		switch strings.ToLower(strings.TrimSpace(val)) {
		case "true", "1", "yes", "on":
			return true
		}
	}
	return false
}

func loadDotEnv(paths ...string) string {
	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil {
			_ = os.Chmod(p, 0600)

			content := strings.TrimPrefix(string(data), "\xef\xbb\xbf")
			content = strings.ReplaceAll(content, "\r\n", "\n")
			content = strings.ReplaceAll(content, "\r", "\n")

			for _, line := range strings.Split(content, "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
					continue
				}
				parts := strings.SplitN(line, "=", 2)
				k := strings.TrimSpace(parts[0])
				v := strings.TrimSpace(parts[1])
				v = strings.Trim(v, "\"'")
				if _, exists := os.LookupEnv(k); !exists {
					_ = os.Setenv(k, v)
				}
			}
			return p
		}
	}
	return ".env"
}
