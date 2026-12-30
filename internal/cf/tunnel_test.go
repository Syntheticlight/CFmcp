package cf

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtractQuickTunnelURL(t *testing.T) {
	line := "2026-12-31T00:00:00Z INF |  https://fast-blue-cloud-42.trycloudflare.com  |"
	if got := ExtractQuickTunnelURL(line); got != "https://fast-blue-cloud-42.trycloudflare.com" {
		t.Fatalf("unexpected URL extracted: %q", got)
	}
	if got := ExtractQuickTunnelURL("no url here"); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}
}

func TestProbeLocalCloudflared(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ready":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":200}`))
		case "/metrics":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("# TYPE cloudflared_tunnel_ha_connections gauge\ncloudflared_tunnel_ha_connections 4\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	st := ProbeLocalCloudflared(context.Background(), addr)
	if !st.Reachable || !st.Ready || st.HAConnections != 4 {
		t.Fatalf("unexpected probe status: %+v", st)
	}
}
