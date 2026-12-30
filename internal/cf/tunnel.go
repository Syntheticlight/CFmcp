package cf

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	quickTunnelURLRe = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)
	haConnsMetricRe  = regexp.MustCompile(`(?m)^cloudflared_tunnel_ha_connections(?:\{[^}]*\})?\s+([0-9.]+)`)
)

// ExtractQuickTunnelURL extracts a trycloudflare.com URL from cloudflared output.
func ExtractQuickTunnelURL(line string) string {
	return quickTunnelURLRe.FindString(line)
}

// StartQuickTunnel starts a temporary Cloudflare Quick Tunnel forwarding to
// localURL and waits up to 30 seconds for the generated *.trycloudflare.com URL.
func StartQuickTunnel(ctx context.Context, localURL string, logWriter io.Writer) (string, func(), error) {
	bin, err := exec.LookPath("cloudflared")
	if err != nil {
		return "", nil, errors.New("cloudflared not found in PATH; install it from https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/")
	}

	cmdCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(cmdCtx, bin, "tunnel", "--no-autoupdate", "--url", localURL)

	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return "", nil, fmt.Errorf("open cloudflared stderr: %w", err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return "", nil, fmt.Errorf("start cloudflared: %w", err)
	}

	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			cancel()
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			_ = cmd.Wait()
		})
	}

	urlCh := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stderr)
		found := false
		for scanner.Scan() {
			line := scanner.Text()
			if logWriter != nil {
				_, _ = io.WriteString(logWriter, line+"\n")
			}
			if !found {
				if u := ExtractQuickTunnelURL(line); u != "" {
					found = true
					urlCh <- u
				}
			}
		}
		if !found {
			close(urlCh)
		}
	}()

	waitTimer := time.NewTimer(30 * time.Second)
	defer waitTimer.Stop()

	select {
	case u, ok := <-urlCh:
		if !ok || u == "" {
			stop()
			return "", nil, errors.New("cloudflared exited before printing a trycloudflare.com URL")
		}
		return u, stop, nil
	case <-waitTimer.C:
		stop()
		return "", nil, errors.New("timed out waiting for Cloudflare Quick Tunnel URL")
	case <-ctx.Done():
		stop()
		return "", nil, ctx.Err()
	}
}

// LocalTunnelStatus describes a running local cloudflared daemon probe.
type LocalTunnelStatus struct {
	MetricsAddr   string `json:"metrics_addr"`
	Reachable     bool   `json:"reachable"`
	Ready         bool   `json:"ready"`
	ReadyStatus   int    `json:"ready_status,omitempty"`
	HAConnections int    `json:"ha_connections"`
	Error         string `json:"error,omitempty"`
}

// ProbeLocalCloudflared checks a local cloudflared metrics endpoint (/ready and /metrics).
func ProbeLocalCloudflared(ctx context.Context, metricsAddr string) LocalTunnelStatus {
	addr := strings.TrimSpace(metricsAddr)
	if addr == "" {
		addr = "127.0.0.1:20241"
	}
	addr = strings.TrimPrefix(addr, "http://")
	addr = strings.TrimPrefix(addr, "https://")
	addr = strings.TrimRight(addr, "/")

	status := LocalTunnelStatus{MetricsAddr: addr}
	client := &http.Client{Timeout: 3 * time.Second}

	readyReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/ready", nil)
	if err != nil {
		status.Error = err.Error()
		return status
	}
	readyResp, err := client.Do(readyReq)
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Reachable = true
	status.ReadyStatus = readyResp.StatusCode
	status.Ready = readyResp.StatusCode == http.StatusOK
	_, _ = io.Copy(io.Discard, readyResp.Body)
	_ = readyResp.Body.Close()

	metricsReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/metrics", nil)
	if err != nil {
		return status
	}
	metricsResp, err := client.Do(metricsReq)
	if err != nil {
		return status
	}
	defer metricsResp.Body.Close()
	if metricsResp.StatusCode == http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(metricsResp.Body, 512*1024))
		if m := haConnsMetricRe.FindSubmatch(body); len(m) == 2 {
			if f, err := strconv.ParseFloat(string(m[1]), 64); err == nil {
				status.HAConnections = int(f)
			}
		}
	}
	return status
}
