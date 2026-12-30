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

	"github.com/Syntheticlight/CFmcp/internal/audit"
	"github.com/Syntheticlight/CFmcp/internal/auth"
	"github.com/Syntheticlight/CFmcp/internal/cf"
	"github.com/Syntheticlight/CFmcp/internal/tools"
	"github.com/Syntheticlight/CFmcp/internal/updater"
	"github.com/mark3labs/mcp-go/server"
)

// MaxRequestBodyBytes defines the hard cap for MCP POST request bodies.
const MaxRequestBodyBytes int64 = 16 * 1024 * 1024 // 16 MiB

// ServerConfig defines the server configuration parameters.
type ServerConfig struct {
	Host            string
	Port            int
	ServerName      string
	AuthToken       string
	ReadOnlyToken   string
	WorkspacePath   string
	ExecTimeout     time.Duration
	Mode            tools.PermissionMode
	CommandPolicy   tools.CommandPolicy
	AuditLogPath    string
	MaxLogBytes     int64
	ToolsConfigPath string
	AccessVerifier  *cf.AccessVerifier
	AccessRequired  bool
}

// Server holds the HTTP server, MCP server, and background lifecycle components.
type Server struct {
	config      ServerConfig
	serverName  string
	mode        tools.PermissionMode
	customCount int
	mcpServer   *server.MCPServer
	sseServer   *server.SSEServer
	taskMgr     *tools.TaskManager
	auditLogger *audit.Logger
	httpSrv     *http.Server
}

// NewServer creates and initializes the CFmcp Server.
func NewServer(cfg ServerConfig) (*Server, error) {
	if cfg.WorkspacePath == "" {
		return nil, fmt.Errorf("workspace path cannot be empty")
	}

	if err := os.MkdirAll(cfg.WorkspacePath, 0755); err != nil {
		log.Printf("[WARN] Failed to ensure workspace directory %s exists: %v", cfg.WorkspacePath, err)
	}

	mode := cfg.Mode
	if mode == "" {
		mode = tools.ModeFull
	}

	serverName := strings.TrimSpace(cfg.ServerName)
	if serverName == "" {
		serverName = "CFmcp"
	}
	version := strings.TrimPrefix(updater.CurrentVersion, "v")

	auditLogger, err := audit.New(cfg.AuditLogPath, cfg.MaxLogBytes)
	if err != nil {
		return nil, fmt.Errorf("initialize audit log: %w", err)
	}

	recipes, err := tools.LoadRecipes(cfg.ToolsConfigPath)
	if err != nil {
		_ = auditLogger.Close()
		return nil, fmt.Errorf("load custom tools config: %w", err)
	}

	mcpSrv := server.NewMCPServer(
		serverName,
		version,
		server.WithDescription("Lightweight remote MCP server for Linux, Windows, macOS, and Docker via Cloudflare Tunnel"),
		server.WithToolCapabilities(true),
		server.WithRecovery(),
		server.WithOutputSchemaValidation(),
	)

	taskMgr := tools.NewTaskManager()
	deps := tools.RuntimeDeps{
		Mode:            mode,
		CommandPolicy:   cfg.CommandPolicy,
		Audit:           auditLogger,
		ServerName:      serverName,
		CFAccessEnabled: cfg.AccessVerifier != nil,
	}

	customCount := tools.RegisterRecipes(mcpSrv, cfg.WorkspacePath, cfg.ExecTimeout, recipes, deps)
	deps.CustomToolsCount = customCount

	tools.RegisterFileTools(mcpSrv, cfg.WorkspacePath, deps)
	tools.RegisterTaskTools(mcpSrv, taskMgr, cfg.WorkspacePath, deps)
	if mode == tools.ModeFull {
		tools.RegisterCommandTool(mcpSrv, cfg.WorkspacePath, cfg.ExecTimeout, deps)
	}
	tools.RegisterSysInfoTool(mcpSrv, serverName, deps)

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
	mux.HandleFunc("/health", healthCheckHandler)
	mux.HandleFunc("/healthz", healthCheckHandler)

	mcpHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meta := auth.ResolveRequestMeta(r.Header)
		sanitizedURI := auth.SanitizeURL(r.URL.RequestURI(), cfg.AuthToken, cfg.ReadOnlyToken)
		if meta.CFIdentity != "" {
			log.Printf("[REQ] %s %s from %s [%s] role=%s cf=%s", r.Method, sanitizedURI, meta.ClientIP, meta.Country, meta.Role, meta.CFIdentity)
		} else {
			log.Printf("[REQ] %s %s from %s [%s] role=%s", r.Method, sanitizedURI, meta.ClientIP, meta.Country, meta.Role)
		}

		// Fast-path authenticated HEAD probes (used by clients such as Gemini)
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}

		cleanPath := strings.TrimRight(r.URL.Path, "/")
		if strings.HasPrefix(cleanPath, "/mcp/") {
			_, suffix, _ := strings.Cut(strings.TrimPrefix(cleanPath, "/mcp/"), "/")
			cleanPath = "/" + suffix
		}

		if cleanPath == "/sse" ||
			(r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/event-stream") && r.Header.Get("Mcp-Session-Id") == "" && (cleanPath == "" || cleanPath == "/" || cleanPath == "/mcp")) {
			sseSrv.SSEHandler().ServeHTTP(w, r)
			return
		}

		if cleanPath == "/message" || cleanPath == "/messages" {
			sseSrv.MessageHandler().ServeHTTP(w, r)
			return
		}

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

		streamableSrv.ServeHTTP(w, r)
	})

	mux.Handle("/", mcpHandler)

	authMW := auth.NewMiddlewareWithOptions(auth.Options{
		AdminToken:     cfg.AuthToken,
		ReadOnlyToken:  cfg.ReadOnlyToken,
		AccessVerifier: cfg.AccessVerifier,
		AccessRequired: cfg.AccessRequired,
	})
	limitedHandler := limitRequestBody(mux)
	authenticatedHandler := authMW.Authenticate(limitedHandler)

	listenAddr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           authenticatedHandler,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       300 * time.Second,
		WriteTimeout:      0,
		IdleTimeout:       600 * time.Second,
	}

	return &Server{
		config:      cfg,
		serverName:  serverName,
		mode:        mode,
		customCount: customCount,
		mcpServer:   mcpSrv,
		sseServer:   sseSrv,
		taskMgr:     taskMgr,
		auditLogger: auditLogger,
		httpSrv:     srv,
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
	_ = json.NewEncoder(w).Encode(HealthResponse{Status: "ok"})
}

// Start launches the HTTP server.
func (s *Server) Start() error {
	log.Printf("Starting %s (%s) on %s (mode=%s, custom_tools=%d, cf_access=%v)...",
		s.serverName, updater.CurrentVersion, s.httpSrv.Addr, s.mode, s.customCount, s.config.AccessVerifier != nil)
	log.Printf("Workspace root: %s", s.config.WorkspacePath)
	return s.httpSrv.ListenAndServe()
}

// Shutdown gracefully stops the HTTP server, background tasks, and audit logger.
func (s *Server) Shutdown(ctx context.Context) error {
	log.Printf("Shutting down %s gracefully...", s.serverName)
	s.taskMgr.Shutdown()
	err := s.httpSrv.Shutdown(ctx)
	_ = s.auditLogger.Close()
	return err
}
