package main

import (
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/Syntheticlight/CFmcp/internal/tools"
)

func runInit(args []string) {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	envPath := fs.String("env", ".env", "Output .env path")
	host := fs.String("host", "127.0.0.1", "Bind address")
	port := fs.Int("port", 2232, "Listening port")
	name := fs.String("name", defaultNodeName(), "MCP server display name")
	workspace := fs.String("workspace", "./workspace", "Workspace directory")
	mode := fs.String("mode", "full", "Permission mode: readonly, workspace, or full")
	domain := fs.String("domain", "", "Optional public domain (e.g. mcp.example.com) to print client snippets")
	withReadOnly := fs.Bool("with-readonly-token", false, "Also generate a separate READONLY_TOKEN")
	force := fs.Bool("force", false, "Overwrite existing .env file")
	_ = fs.Parse(args)

	parsedMode, err := tools.ParsePermissionMode(*mode)
	if err != nil {
		log.Fatalf("[FATAL] %v", err)
	}

	if _, err := os.Stat(*envPath); err == nil && !*force {
		log.Fatalf("[FATAL] %s already exists (pass --force to overwrite)", *envPath)
	}

	adminToken, err := randomHexToken(32)
	if err != nil {
		log.Fatalf("[FATAL] %v", err)
	}
	roToken := ""
	if *withReadOnly {
		roToken, err = randomHexToken(32)
		if err != nil {
			log.Fatalf("[FATAL] %v", err)
		}
	}

	if err := os.MkdirAll(*workspace, 0700); err != nil {
		log.Fatalf("[FATAL] create workspace %s: %v", *workspace, err)
	}
	absWS, err := filepath.Abs(*workspace)
	if err != nil {
		absWS = *workspace
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("HOST=%s\n", *host))
	b.WriteString(fmt.Sprintf("PORT=%d\n", *port))
	b.WriteString(fmt.Sprintf("SERVER_NAME=%s\n", *name))
	b.WriteString(fmt.Sprintf("PERMISSION_MODE=%s\n", parsedMode))
	b.WriteString(fmt.Sprintf("AUTH_TOKEN=%s\n", adminToken))
	if roToken != "" {
		b.WriteString(fmt.Sprintf("READONLY_TOKEN=%s\n", roToken))
	}
	b.WriteString(fmt.Sprintf("WORKSPACE_PATH=%s\n", absWS))
	b.WriteString("EXEC_TIMEOUT=120\n")
	b.WriteString("MAX_LOG_BYTES=10485760\n")

	if err := os.WriteFile(*envPath, []byte(b.String()), 0600); err != nil {
		log.Fatalf("[FATAL] write %s: %v", *envPath, err)
	}

	publicBase := strings.TrimRight(strings.TrimSpace(*domain), "/")
	if publicBase == "" {
		publicBase = "https://your-domain.example.com"
	} else if !strings.HasPrefix(publicBase, "http") {
		publicBase = "https://" + publicBase
	}

	fmt.Printf("Created %s (mode 0600) and workspace %s\n\n", *envPath, absWS)
	fmt.Println("Next steps:")
	fmt.Println("  1. Start CFmcp:               CFmcp")
	fmt.Printf("  2. Quick trial (no domain):   CFmcp --quick-tunnel\n")
	fmt.Printf("  3. Bind your CF domain:       CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:%d\n", *port)
	fmt.Println("  4. Install auto-start:        CFmcp service install")
	fmt.Println("\nClient connection URL (keep AUTH_TOKEN private):")
	fmt.Printf("  Gemini Connected Apps (?hl=en): %s/mcp/<AUTH_TOKEN_FROM_.env>\n", publicBase)
	fmt.Printf("  ChatGPT Web (SSE):              %s/mcp/<AUTH_TOKEN_FROM_.env>/sse\n", publicBase)
	fmt.Printf("  Header Auth (Bearer/X-API-Key): %s/mcp\n", publicBase)
}

func randomHexToken(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func defaultNodeName() string {
	h, err := os.Hostname()
	if err != nil || strings.TrimSpace(h) == "" {
		return "CFmcp"
	}
	return "CFmcp-" + strings.TrimSpace(h)
}
