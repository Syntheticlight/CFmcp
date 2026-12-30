package cf

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultAPIBase = "https://api.cloudflare.com/client/v4"

// Client is a minimal Cloudflare API v4 client implemented with Go stdlib only.
type Client struct {
	token      string
	baseURL    string
	httpClient *http.Client
}

// NewClient creates a Cloudflare API client using an API bearer token.
func NewClient(apiToken string, baseURL string) (*Client, error) {
	tok := strings.TrimSpace(apiToken)
	if tok == "" {
		return nil, fmt.Errorf("CF_API_TOKEN is required")
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = defaultAPIBase
	}
	return &Client{
		token:      tok,
		baseURL:    base,
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}, nil
}

type apiEnvelope struct {
	Success bool            `json:"success"`
	Errors  []apiError      `json:"errors"`
	Result  json.RawMessage `json:"result"`
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *Client) doJSON(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return err
	}
	var env apiEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("cloudflare API %s %s returned HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if !env.Success || resp.StatusCode >= 400 {
		if len(env.Errors) > 0 {
			return fmt.Errorf("cloudflare API error %d: %s", env.Errors[0].Code, env.Errors[0].Message)
		}
		return fmt.Errorf("cloudflare API %s %s failed (HTTP %d)", method, path, resp.StatusCode)
	}
	if out != nil && len(env.Result) > 0 {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return fmt.Errorf("decode cloudflare API result for %s: %w", path, err)
		}
	}
	return nil
}

// Account describes a Cloudflare account.
type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Tunnel describes a Cloudflare Tunnel.
type Tunnel struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// IngressRule represents a single published application ingress entry.
type IngressRule struct {
	Hostname      string         `json:"hostname,omitempty"`
	Path          string         `json:"path,omitempty"`
	Service       string         `json:"service"`
	OriginRequest map[string]any `json:"originRequest,omitempty"`
}

// TunnelConfig holds the remote configuration payload of a Cloudflare Tunnel.
type TunnelConfig struct {
	Config struct {
		Ingress       []IngressRule  `json:"ingress"`
		WarpRouting   map[string]any `json:"warp-routing,omitempty"`
		OriginRequest map[string]any `json:"originRequest,omitempty"`
	} `json:"config"`
}

// Zone describes a Cloudflare DNS zone.
type Zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// DNSRecord describes a DNS record in a Cloudflare zone.
type DNSRecord struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
}

// VerifyToken checks whether the Cloudflare API token is active.
func (c *Client) VerifyToken(ctx context.Context) error {
	var res struct {
		Status string `json:"status"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/user/tokens/verify", nil, &res); err != nil {
		return err
	}
	if res.Status != "" && res.Status != "active" {
		return fmt.Errorf("cloudflare API token status is %q", res.Status)
	}
	return nil
}

// ListAccounts returns accounts accessible by the API token.
func (c *Client) ListAccounts(ctx context.Context) ([]Account, error) {
	var out []Account
	if err := c.doJSON(ctx, http.MethodGet, "/accounts?per_page=50", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListTunnels returns active (non-deleted) tunnels in an account.
func (c *Client) ListTunnels(ctx context.Context, accountID string) ([]Tunnel, error) {
	var out []Tunnel
	path := fmt.Sprintf("/accounts/%s/cfd_tunnel?is_deleted=false&per_page=100", url.PathEscape(accountID))
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetTunnelConfig fetches the remote ingress configuration of a tunnel.
func (c *Client) GetTunnelConfig(ctx context.Context, accountID, tunnelID string) (*TunnelConfig, error) {
	var cfg TunnelConfig
	path := fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations", url.PathEscape(accountID), url.PathEscape(tunnelID))
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// MergeIngressRule inserts or updates hostname -> service while preserving all
// existing rules and guaranteeing a catch-all rule stays last.
func MergeIngressRule(existing []IngressRule, hostname, service string) []IngressRule {
	host := strings.ToLower(strings.TrimSpace(hostname))
	svc := strings.TrimSpace(service)

	var named []IngressRule
	var catchAll *IngressRule
	updated := false

	for _, rule := range existing {
		if strings.TrimSpace(rule.Hostname) == "" && strings.TrimSpace(rule.Path) == "" {
			cp := rule
			catchAll = &cp
			continue
		}
		if strings.ToLower(strings.TrimSpace(rule.Hostname)) == host && strings.TrimSpace(rule.Path) == "" {
			rule.Hostname = host
			rule.Service = svc
			updated = true
		}
		named = append(named, rule)
	}

	if !updated {
		named = append([]IngressRule{{Hostname: host, Service: svc}}, named...)
	}
	if catchAll == nil {
		catchAll = &IngressRule{Service: "http_status:404"}
	}
	return append(named, *catchAll)
}

// UpsertIngressRule merges hostname -> service into the tunnel's remote configuration.
func (c *Client) UpsertIngressRule(ctx context.Context, accountID, tunnelID, hostname, service string) ([]IngressRule, error) {
	cfg, err := c.GetTunnelConfig(ctx, accountID, tunnelID)
	if err != nil {
		return nil, err
	}
	merged := MergeIngressRule(cfg.Config.Ingress, hostname, service)
	cfg.Config.Ingress = merged

	path := fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations", url.PathEscape(accountID), url.PathEscape(tunnelID))
	if err := c.doJSON(ctx, http.MethodPut, path, cfg, nil); err != nil {
		return nil, err
	}
	return merged, nil
}

// FindZoneForHostname locates the longest matching Cloudflare zone for hostname.
func (c *Client) FindZoneForHostname(ctx context.Context, hostname string) (*Zone, error) {
	var zones []Zone
	if err := c.doJSON(ctx, http.MethodGet, "/zones?per_page=100", nil, &zones); err != nil {
		return nil, err
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(hostname), "."))
	var best *Zone
	for i := range zones {
		zn := strings.ToLower(strings.TrimSuffix(zones[i].Name, "."))
		if host == zn || strings.HasSuffix(host, "."+zn) {
			if best == nil || len(zn) > len(best.Name) {
				z := zones[i]
				best = &z
			}
		}
	}
	if best == nil {
		return nil, fmt.Errorf("no matching Cloudflare zone found for hostname %q", hostname)
	}
	return best, nil
}

// UpsertTunnelCNAME creates or updates a proxied CNAME pointing hostname to <tunnelID>.cfargotunnel.com.
func (c *Client) UpsertTunnelCNAME(ctx context.Context, zoneID, hostname, tunnelID string) (string, error) {
	host := strings.ToLower(strings.TrimSpace(hostname))
	target := strings.TrimSpace(tunnelID) + ".cfargotunnel.com"

	var records []DNSRecord
	query := fmt.Sprintf("/zones/%s/dns_records?name=%s", url.PathEscape(zoneID), url.QueryEscape(host))
	if err := c.doJSON(ctx, http.MethodGet, query, nil, &records); err != nil {
		return "", err
	}

	payload := map[string]any{
		"type":    "CNAME",
		"name":    host,
		"content": target,
		"proxied": true,
		"ttl":     1,
	}

	if len(records) > 0 {
		rec := records[0]
		if strings.EqualFold(rec.Type, "CNAME") && strings.EqualFold(rec.Content, target) && rec.Proxied {
			return "unchanged", nil
		}
		putPath := fmt.Sprintf("/zones/%s/dns_records/%s", url.PathEscape(zoneID), url.PathEscape(rec.ID))
		if err := c.doJSON(ctx, http.MethodPut, putPath, payload, nil); err != nil {
			return "", err
		}
		return "updated", nil
	}

	postPath := fmt.Sprintf("/zones/%s/dns_records", url.PathEscape(zoneID))
	if err := c.doJSON(ctx, http.MethodPost, postPath, payload, nil); err != nil {
		return "", err
	}
	return "created", nil
}

// SetupRouteOptions configures end-to-end tunnel ingress + DNS CNAME setup.
type SetupRouteOptions struct {
	AccountID string
	TunnelID  string
	Hostname  string
	Service   string
	DryRun    bool
}

// SetupRouteResult summarizes the changes performed (or planned in DryRun mode).
type SetupRouteResult struct {
	AccountID   string        `json:"account_id"`
	TunnelID    string        `json:"tunnel_id"`
	ZoneID      string        `json:"zone_id"`
	ZoneName    string        `json:"zone_name"`
	Hostname    string        `json:"hostname"`
	Service     string        `json:"service"`
	CNAMETarget string        `json:"cname_target"`
	DNSAction   string        `json:"dns_action"`
	DryRun      bool          `json:"dry_run"`
	Ingress     []IngressRule `json:"ingress"`
}

// SetupRoute resolves missing account/tunnel IDs when unambiguous, updates the
// tunnel ingress rules, and creates/updates the proxied CNAME DNS record.
func (c *Client) SetupRoute(ctx context.Context, opts SetupRouteOptions) (*SetupRouteResult, error) {
	hostname := strings.ToLower(strings.TrimSpace(opts.Hostname))
	service := strings.TrimSpace(opts.Service)
	if hostname == "" {
		return nil, fmt.Errorf("hostname is required")
	}
	if service == "" {
		return nil, fmt.Errorf("service URL is required")
	}

	accountID := strings.TrimSpace(opts.AccountID)
	if accountID == "" {
		accounts, err := c.ListAccounts(ctx)
		if err != nil {
			return nil, err
		}
		if len(accounts) != 1 {
			return nil, fmt.Errorf("found %d accounts; specify --account-id explicitly", len(accounts))
		}
		accountID = accounts[0].ID
	}

	tunnelID := strings.TrimSpace(opts.TunnelID)
	if tunnelID == "" {
		tunnels, err := c.ListTunnels(ctx, accountID)
		if err != nil {
			return nil, err
		}
		if len(tunnels) != 1 {
			return nil, fmt.Errorf("found %d tunnels in account %s; specify --tunnel-id explicitly", len(tunnels), accountID)
		}
		tunnelID = tunnels[0].ID
	}

	zone, err := c.FindZoneForHostname(ctx, hostname)
	if err != nil {
		return nil, err
	}

	cfg, err := c.GetTunnelConfig(ctx, accountID, tunnelID)
	if err != nil {
		return nil, err
	}
	merged := MergeIngressRule(cfg.Config.Ingress, hostname, service)

	res := &SetupRouteResult{
		AccountID:   accountID,
		TunnelID:    tunnelID,
		ZoneID:      zone.ID,
		ZoneName:    zone.Name,
		Hostname:    hostname,
		Service:     service,
		CNAMETarget: tunnelID + ".cfargotunnel.com",
		DryRun:      opts.DryRun,
		Ingress:     merged,
	}

	if opts.DryRun {
		res.DNSAction = "planned"
		return res, nil
	}

	if _, err := c.UpsertIngressRule(ctx, accountID, tunnelID, hostname, service); err != nil {
		return nil, err
	}
	dnsAction, err := c.UpsertTunnelCNAME(ctx, zone.ID, hostname, tunnelID)
	if err != nil {
		return nil, err
	}
	res.DNSAction = dnsAction
	return res, nil
}
