package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/server"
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
	// Auto-load .env if present and set env vars not yet configured in OS
	loadDotEnv(".env", "../.env")

	// Parse non-secret CLI flags. AUTH_TOKEN is intentionally accepted only
	// through the process environment/.env so it never appears in argv.
	hostFlag := flag.String("host", getEnvStr("HOST", ""), "Server bind address (e.g. 127.0.0.1; empty binds all interfaces)")
	portFlag := flag.Int("port", getEnvInt("PORT", 2232), "Server listening port")
	nameFlag := flag.String("name", getEnvStr("SERVER_NAME", "CFmcp"), "MCP server display name reported during initialize and system_status")
	workspaceFlag := flag.String("workspace", getEnvStr("WORKSPACE_PATH", "."), "Allowed workspace directory")
	timeoutFlag := flag.Int("timeout", getEnvInt("EXEC_TIMEOUT", 120), "Default execution timeout in seconds")

	flag.Parse()

	authToken := os.Getenv("AUTH_TOKEN")
	if err := validateSecurityConfig(authToken); err != nil {
		log.Fatalf("[FATAL] %v", err)
	}

	serverName := strings.TrimSpace(*nameFlag)
	if serverName == "" {
		serverName = "CFmcp"
	}

	cfg := server.ServerConfig{
		Host:          strings.TrimSpace(*hostFlag),
		Port:          *portFlag,
		ServerName:    serverName,
		AuthToken:     authToken,
		WorkspacePath: *workspaceFlag,
		ExecTimeout:   time.Duration(*timeoutFlag) * time.Second,
	}

	srv, err := server.NewServer(cfg)
	if err != nil {
		log.Fatalf("[FATAL] Failed to initialize CFmcp Server: %v", err)
	}

	// Channel for signal handling
	stopChan := make(chan os.Signal, 1)
	signal.Notify(stopChan, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stopChan)

	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- srv.Start()
	}()

	// Cancellable non-blocking auto-check for updates from GitHub Releases
	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	updater.StartBackgroundChecker(bgCtx)

	listenDisplay := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	healthHost := cfg.Host
	if healthHost == "" || healthHost == "0.0.0.0" || healthHost == "::" {
		healthHost = "127.0.0.1"
	}

	fmt.Println("==========================================================================")
	fmt.Println("                 CFmcp - Go Remote MCP Server                             ")
	fmt.Println("==========================================================================")
	fmt.Printf(" Server Name:     %s\n", serverName)
	fmt.Printf(" Version:         %s\n", updater.CurrentVersion)
	fmt.Printf(" Listen Address:  %s\n", listenDisplay)
	fmt.Printf(" Workspace Path:  %s\n", cfg.WorkspacePath)
	fmt.Printf(" Health Endpoint: http://%s:%d/health\n", healthHost, cfg.Port)
	fmt.Println(" Auth Mode:       Token Auth (Zero-Leakage)")
	fmt.Println("==========================================================================")

	select {
	case err := <-serverErrors:
		bgCancel()
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("[FATAL] HTTP server failed: %v", err)
		}
		return
	case <-stopChan:
	}
	log.Println("[INFO] Interrupt signal received, initiating graceful shutdown...")
	bgCancel()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[ERROR] Shutdown error: %v", err)
	} else {
		log.Println("[INFO] CFmcp Server stopped cleanly.")
	}
}

func validateSecurityConfig(authToken string) error {
	if strings.TrimSpace(authToken) == "" {
		return fmt.Errorf("AUTH_TOKEN must be set via environment or .env")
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

func loadDotEnv(paths ...string) string {
	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil {
			// Best-effort secret hardening for multi-user hosts. On Unix-like
			// systems this removes group/other access from an existing .env.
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
				// Explicit process environment wins over .env.
				if _, exists := os.LookupEnv(k); !exists {
					_ = os.Setenv(k, v)
				}
			}
			return p
		}
	}
	return ".env"
}
