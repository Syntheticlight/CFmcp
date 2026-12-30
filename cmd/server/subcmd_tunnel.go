package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/Syntheticlight/CFmcp/internal/cf"
)

func runTunnel(args []string) {
	if len(args) == 0 {
		log.Fatal("[FATAL] usage: CFmcp tunnel <quick|status> [flags]")
	}
	switch args[0] {
	case "quick":
		loadDotEnv(".env", "../.env")
		fs := flag.NewFlagSet("tunnel quick", flag.ExitOnError)
		port := fs.Int("port", getEnvInt("PORT", 2232), "Local CFmcp port to expose")
		targetURL := fs.String("url", "", "Optional explicit local URL override")
		_ = fs.Parse(args[1:])

		localURL := *targetURL
		if localURL == "" {
			localURL = fmt.Sprintf("http://127.0.0.1:%d", *port)
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		pubURL, stop, err := cf.StartQuickTunnel(ctx, localURL, nil)
		if err != nil {
			log.Fatalf("[FATAL] %v", err)
		}
		defer stop()

		fmt.Printf("Quick Tunnel active:\n")
		fmt.Printf("  Public URL:  %s\n", pubURL)
		fmt.Printf("  Origin URL:  %s\n", localURL)
		fmt.Printf("  MCP Path:    %s/mcp/<AUTH_TOKEN>\n", pubURL)
		fmt.Println("Press Ctrl+C to stop.")

		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig

	case "status":
		fs := flag.NewFlagSet("tunnel status", flag.ExitOnError)
		metrics := fs.String("metrics", "127.0.0.1:20241", "Local cloudflared metrics address")
		asJSON := fs.Bool("json", false, "Print status as JSON")
		_ = fs.Parse(args[1:])

		st := cf.ProbeLocalCloudflared(context.Background(), *metrics)
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(st)
			return
		}
		fmt.Printf("cloudflared metrics: %s\n", st.MetricsAddr)
		fmt.Printf("  Reachable:      %v\n", st.Reachable)
		fmt.Printf("  Ready:          %v (HTTP %d)\n", st.Ready, st.ReadyStatus)
		fmt.Printf("  HA Connections: %d\n", st.HAConnections)
		if st.Error != "" {
			fmt.Printf("  Error:          %s\n", st.Error)
		}
	default:
		log.Fatalf("[FATAL] unknown tunnel subcommand %q (expected quick or status)", args[0])
	}
}
