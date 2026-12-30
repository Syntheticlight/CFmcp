package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/auth"
	"github.com/Syntheticlight/CFmcp/internal/tools"
	"github.com/Syntheticlight/CFmcp/internal/updater"
	"github.com/mark3labs/mcp-go/server"
)

// MaxRequestBodyBytes defines the hard cap for MCP POST request bodies.
const MaxRequestBodyBytes int64 = 16 * 1024 * 1024 // 16 MiB

// ServerConfig defines the server configuration parameters.
type ServerConfig struct {
	Host          string
	Port          int
	ServerName    string
	AuthToken     string
	WorkspacePath string
	ExecTimeout   time.Duration
}

// Server holds the HTTP server and MCP server components.
type Server struct {
	config     ServerConfig
	serverName string
	mcpServer  *server.MCPServer
	sseServer  *server.SSEServer
	httpSrv    *http.Server
}

// NewServer creates and initializes the CFmcp Server.
func NewServer(cfg ServerConfig) (*Server, error) {
	if cfg.WorkspacePath == "" {
		return nil, fmt.Errorf("workspace path cannot be empty")
	}

	if err := os.MkdirAll(cfg.WorkspacePath, 0755); err != nil {
		log.Printf("[WARN] Failed to ensure workspace directory %s exists: %v", cfg.WorkspacePath, err)
	}

	serverName := strings.TrimSpace(cfg.ServerName)
	if serverName == "" {
		serverName = "CFmcp"
	}
	version := strings.TrimPrefix(updater.CurrentVersion, "v")

	mcpSrv := server.NewMCPServer(
		serverName,
		version,
		server.WithDescription("Lightweight, high-security remote MCP server for Cloudflare Tunnel and edge devices"),
		server.WithToolCapabilities(true),
		server.WithRecovery(),
		server.WithOutputSchemaValidation(),
	)

	// Register the 7 core tools (plain token authentication, no 2FA gate)
	tools.RegisterCommandTool(mcpSrv, cfg.WorkspacePath, cfg.ExecTimeout)
	tools.RegisterFileTools(mcpSrv, cfg.WorkspacePath)
	tools.RegisterSysInfoTool(mcpSrv, serverName)

	// Create SSE Server with dynamic base path and query preservation
	sseSrv := server.NewSSEServer(
		mcpSrv,
		server.WithSSEDisableLocalhostProtection(true),
		server.WithAppendQueryToMessageEndpoint(),
		server.WithSSECORS(
			server.WithCORSAllowedOrigins("*"),
			server.WithCORSAllowedMethods("GET", "POST", "OPTIONS", "DELETE", "HEAD"),
			server.WithCORSAllowedHeaders("*"),
			server.WithCORSExposedHeaders("*"),
		),
		server.WithDynamicBasePath(func(r *http.Request, sessionID string) string {
			if strings.HasPrefix(r.URL.Path, "/mcp/") {
				parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/mcp/"), "/")
				if len(parts) > 0 && parts[0] != "" {
					return "/mcp/" + parts[0]
				}
			}
			return ""
		}),
	)

	// Create Streamable HTTP Server with 30s heartbeat to keep CF Tunnel streams alive
	streamableSrv := server.NewStreamableHTTPServer(
		mcpSrv,
		server.WithDisableLocalhostProtection(true),
		server.WithHeartbeatInterval(30*time.Second),
		server.WithStreamableHTTPCORS(
			server.WithCORSAllowedOrigins("*"),
			server.WithCORSAllowedMethods("GET", "POST", "OPTIONS", "DELETE", "HEAD"),
			server.WithCORSAllowedHeaders("*"),
			server.WithCORSExposedHeaders("*"),
		),
	)

	mux := http.NewServeMux()

	// Public Health Check Endpoint (Zero-Leakage Policy: strictly {"status":"ok"})
	mux.HandleFunc("/health", healthCheckHandler)
	mux.HandleFunc("/healthz", healthCheckHandler)

	// MCP endpoints handler wrapper
	mcpHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clientIP, country := auth.ResolveClientIP(r)
		sanitizedURI := auth.SanitizeURL(r.URL.RequestURI(), cfg.AuthToken)
		log.Printf("[REQ] %s %s from %s [%s]", r.Method, sanitizedURI, clientIP, country)

		// Fast-path authenticated HEAD probes (used by clients like Gemini)
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}

		cleanPath := strings.TrimRight(r.URL.Path, "/")
		if strings.HasPrefix(cleanPath, "/mcp/") {
			_, suffix, _ := strings.Cut(strings.TrimPrefix(cleanPath, "/mcp/"), "/")
			cleanPath = "/" + suffix
		}

		// Direct routing for SSE stream:
		// Handles: /sse, /sse/, /mcp/<TOKEN>/sse, /mcp/<TOKEN>/sse/
		// Or any GET request requesting text/event-stream without a Streamable HTTP session ID
		if cleanPath == "/sse" ||
			(r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/event-stream") && r.Header.Get("Mcp-Session-Id") == "" && (cleanPath == "" || cleanPath == "/" || cleanPath == "/mcp")) {
			sseSrv.SSEHandler().ServeHTTP(w, r)
			return
		}

		// Direct routing for SSE Message endpoint
		if cleanPath == "/message" || cleanPath == "/messages" {
			sseSrv.MessageHandler().ServeHTTP(w, r)
			return
		}

		// Handle /mcp/<TOKEN>/... prefix rewriting for Streamable HTTP clients
		if strings.HasPrefix(r.URL.Path, "/mcp/") {
			trimmedPath := strings.TrimPrefix(r.URL.Path, "/mcp/")
			if idx := strings.Index(trimmedPath, "/"); idx != -1 {
				r.URL.Path = trimmedPath[idx:]
			} else {
				r.URL.Path = "/"
			}
			if r.URL.RawPath != "" {
				r.URL.RawPath = r.URL.Path
			}
		}

		// Fallback to Streamable HTTP transport
		streamableSrv.ServeHTTP(w, r)
	})

	// Route all other requests through MCP handler
	mux.Handle("/", mcpHandler)

	// Wrap the entire application with authentication first, then a global
	// request-body cap. Unauthorized callers are rejected without reading bodies.
	authMW := auth.NewMiddleware(cfg.AuthToken)
	limitedHandler := limitRequestBody(mux)
	authenticatedHandler := authMW.Authenticate(limitedHandler)

	listenAddr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           authenticatedHandler,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       300 * time.Second,
		// SSE responses are intentionally long-lived. A global WriteTimeout
		// would terminate healthy event streams after the timeout interval.
		WriteTimeout: 0,
		IdleTimeout:  600 * time.Second,
	}

	return &Server{
		config:     cfg,
		serverName: serverName,
		mcpServer:  mcpSrv,
		sseServer:  sseSrv,
		httpSrv:    srv,
	}, nil
}

func limitRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch) && r.Body != nil {
			if r.ContentLength > MaxRequestBodyBytes {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				_, _ = w.Write([]byte(`{"error":"request body too large"}`))
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBodyBytes)
		}
		next.ServeHTTP(w, r)
	})
}

// HealthResponse represents the zero-leak health check output.
type HealthResponse struct {
	Status string `json:"status"`
}

func healthCheckHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_ = json.NewEncoder(w).Encode(HealthResponse{
		Status: "ok",
	})
}

// Start launches the HTTP server.
func (s *Server) Start() error {
	log.Printf("Starting %s (%s) on %s...", s.serverName, updater.CurrentVersion, s.httpSrv.Addr)
	log.Printf("Workspace root: %s", s.config.WorkspacePath)
	log.Printf("Auth mode: Token Auth (Zero-Leakage)")
	return s.httpSrv.ListenAndServe()
}

// Shutdown gracefully stops the server.
func (s *Server) Shutdown(ctx context.Context) error {
	log.Printf("Shutting down %s gracefully...", s.serverName)
	return s.httpSrv.Shutdown(ctx)
}
