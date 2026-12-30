package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/cf"
)

func runCFSetup(args []string) {
	loadDotEnv(".env", "../.env")

	fs := flag.NewFlagSet("cf-setup", flag.ExitOnError)
	hostname := fs.String("hostname", "", "Public hostname to publish, e.g. mcp.example.com (required)")
	service := fs.String("service", fmt.Sprintf("http://127.0.0.1:%d", getEnvInt("PORT", 2232)), "Local origin service URL")
	accountID := fs.String("account-id", os.Getenv("CF_ACCOUNT_ID"), "Cloudflare account ID (auto-detected if only one)")
	tunnelID := fs.String("tunnel-id", os.Getenv("CF_TUNNEL_ID"), "Cloudflare tunnel ID (auto-detected if only one)")
	apiBase := fs.String("api-base", os.Getenv("CF_API_BASE"), "Optional Cloudflare API base URL override")
	dryRun := fs.Bool("dry-run", false, "Preview ingress and DNS changes without mutating Cloudflare")
	asJSON := fs.Bool("json", false, "Print result as JSON")
	_ = fs.Parse(args)

	if strings.TrimSpace(*hostname) == "" {
		log.Fatal("[FATAL] --hostname is required (e.g. --hostname mcp.example.com)")
	}
	apiToken := strings.TrimSpace(os.Getenv("CF_API_TOKEN"))
	if apiToken == "" {
		log.Fatal("[FATAL] CF_API_TOKEN environment variable is required (needs Tunnel Edit + DNS Edit permissions)")
	}

	client, err := cf.NewClient(apiToken, *apiBase)
	if err != nil {
		log.Fatalf("[FATAL] %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := client.VerifyToken(ctx); err != nil {
		log.Fatalf("[FATAL] Cloudflare token verification failed: %v", err)
	}

	res, err := client.SetupRoute(ctx, cf.SetupRouteOptions{
		AccountID: *accountID,
		TunnelID:  *tunnelID,
		Hostname:  *hostname,
		Service:   *service,
		DryRun:    *dryRun,
	})
	if err != nil {
		log.Fatalf("[FATAL] Cloudflare setup failed: %v", err)
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
		return
	}

	action := "Configured"
	if res.DryRun {
		action = "Planned (dry-run)"
	}
	fmt.Printf("%s Cloudflare Tunnel route:\n", action)
	fmt.Printf("  Account ID:   %s\n", res.AccountID)
	fmt.Printf("  Tunnel ID:    %s\n", res.TunnelID)
	fmt.Printf("  Zone:         %s (%s)\n", res.ZoneName, res.ZoneID)
	fmt.Printf("  Hostname:     https://%s\n", res.Hostname)
	fmt.Printf("  Origin:       %s\n", res.Service)
	fmt.Printf("  DNS CNAME:    %s -> %s (%s)\n", res.Hostname, res.CNAMETarget, res.DNSAction)
	fmt.Printf("  Total Rules:  %d (catch-all preserved)\n", len(res.Ingress))
}
