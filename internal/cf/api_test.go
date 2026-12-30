package cf

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSetupRouteMergesIngressAndUpsertsDNS(t *testing.T) {
	var ingressPUTs int
	var dnsPOSTs int
	var dnsPUTs int
	var existingDNS []DNSRecord
	var savedIngress []IngressRule

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-cf-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10000,"message":"auth error"}]}`))
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []Account{{ID: "acc-1", Name: "main"}}})
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/acc-1/cfd_tunnel":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []Tunnel{{ID: "tun-1", Name: "home", Status: "healthy"}}})
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/acc-1/cfd_tunnel/tun-1/configurations":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": map[string]any{
					"config": map[string]any{
						"ingress": []IngressRule{
							{Hostname: "other.example.com", Service: "http://localhost:8080"},
							{Service: "http_status:404"},
						},
					},
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/acc-1/cfd_tunnel/tun-1/configurations":
			ingressPUTs++
			var cfg TunnelConfig
			_ = json.NewDecoder(r.Body).Decode(&cfg)
			savedIngress = cfg.Config.Ingress
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []Zone{{ID: "z-1", Name: "example.com"}}})
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z-1/dns_records":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": existingDNS})
		case r.Method == http.MethodPost && r.URL.Path == "/zones/z-1/dns_records":
			dnsPOSTs++
			var rec DNSRecord
			_ = json.NewDecoder(r.Body).Decode(&rec)
			rec.ID = "rec-1"
			existingDNS = []DNSRecord{rec}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": rec})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/zones/z-1/dns_records/"):
			dnsPUTs++
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client, err := NewClient("test-cf-token", srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	// DryRun must not mutate anything
	dry, err := client.SetupRoute(context.Background(), SetupRouteOptions{
		Hostname: "mcp.example.com",
		Service:  "http://127.0.0.1:2232",
		DryRun:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !dry.DryRun || dry.DNSAction != "planned" || ingressPUTs != 0 || dnsPOSTs != 0 {
		t.Fatalf("dry run mutated or returned unexpected state: %+v puts=%d posts=%d", dry, ingressPUTs, dnsPOSTs)
	}
	if len(dry.Ingress) != 3 || dry.Ingress[0].Hostname != "mcp.example.com" || dry.Ingress[2].Service != "http_status:404" {
		t.Fatalf("unexpected merged ingress: %+v", dry.Ingress)
	}

	// Real apply creates CNAME and updates ingress preserving other.example.com & catch-all
	applied, err := client.SetupRoute(context.Background(), SetupRouteOptions{
		Hostname: "mcp.example.com",
		Service:  "http://127.0.0.1:2232",
	})
	if err != nil {
		t.Fatal(err)
	}
	if applied.DNSAction != "created" || ingressPUTs != 1 || dnsPOSTs != 1 {
		t.Fatalf("unexpected apply result: %+v puts=%d posts=%d", applied, ingressPUTs, dnsPOSTs)
	}
	if len(savedIngress) != 3 || savedIngress[1].Hostname != "other.example.com" || savedIngress[2].Service != "http_status:404" {
		t.Fatalf("existing ingress routes not preserved: %+v", savedIngress)
	}

	// Re-run is idempotent (unchanged DNS)
	again, err := client.SetupRoute(context.Background(), SetupRouteOptions{
		Hostname: "mcp.example.com",
		Service:  "http://127.0.0.1:2232",
	})
	if err != nil || again.DNSAction != "unchanged" || dnsPUTs != 0 {
		t.Fatalf("expected idempotent unchanged DNS, got %+v err=%v puts=%d", again, err, dnsPUTs)
	}
}
