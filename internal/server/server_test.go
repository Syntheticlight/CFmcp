package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/tools"
)

func doMCPPost(handler http.Handler, path, sessionID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestHealthCheckZeroLeakage(t *testing.T) {
	tmpDir := t.TempDir()
	srv, err := NewServer(ServerConfig{
		Port:          2232,
		AuthToken:     "secret-token-xyz-999",
		WorkspacePath: tmpDir,
		ExecTimeout:   120 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	srv.httpSrv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp HealthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Status != "ok" {
		t.Fatalf("unexpected health response: %s %v", rec.Body.String(), err)
	}
	if strings.Contains(rec.Body.String(), "secret-token-xyz-999") || strings.Contains(rec.Body.String(), tmpDir) {
		t.Fatal("health response leaked secret/path")
	}
}

func TestPermissionModesToolSets(t *testing.T) {
	for _, tc := range []struct {
		mode      tools.PermissionMode
		wantCount int
		wantCmd   bool
		wantWrite bool
	}{
		{tools.ModeReadOnly, 9, false, false},
		{tools.ModeWorkspace, 11, false, true},
		{tools.ModeFull, 14, true, true},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			srv, err := NewServer(ServerConfig{
				AuthToken:     "tok",
				WorkspacePath: t.TempDir(),
				Mode:          tc.mode,
			})
			if err != nil {
				t.Fatal(err)
			}
			initRec := doMCPPost(srv.httpSrv.Handler, "/mcp/tok", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
			sid := initRec.Header().Get("Mcp-Session-Id")
			listRec := doMCPPost(srv.httpSrv.Handler, "/mcp/tok", sid, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
			var listResp struct {
				Result struct {
					Tools []struct{ Name string } `json:"tools"`
				} `json:"result"`
			}
			if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
				t.Fatalf("parse tools/list: %v %s", err, listRec.Body.String())
			}
			if len(listResp.Result.Tools) != tc.wantCount {
				t.Fatalf("mode %s: got %d tools, want %d (%+v)", tc.mode, len(listResp.Result.Tools), tc.wantCount, listResp.Result.Tools)
			}
			names := map[string]bool{}
			for _, item := range listResp.Result.Tools {
				names[item.Name] = true
			}
			if names["execute_command"] != tc.wantCmd || names["write_file"] != tc.wantWrite {
				t.Fatalf("mode %s: unexpected tool visibility: %+v", tc.mode, names)
			}
		})
	}
}

func TestReadOnlyTokenEnforcedThroughServer(t *testing.T) {
	srv, err := NewServer(ServerConfig{
		AuthToken:     "admin-token",
		ReadOnlyToken: "ro-token",
		WorkspacePath: t.TempDir(),
		Mode:          tools.ModeFull,
	})
	if err != nil {
		t.Fatal(err)
	}
	initRec := doMCPPost(srv.httpSrv.Handler, "/mcp/ro-token", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	sid := initRec.Header().Get("Mcp-Session-Id")
	writeRec := doMCPPost(srv.httpSrv.Handler, "/mcp/ro-token", sid, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"write_file","arguments":{"path":"a.txt","content":"no"}}}`)
	if !strings.Contains(writeRec.Body.String(), `"isError":true`) {
		t.Fatalf("expected readonly token write_file denied, got: %s", writeRec.Body.String())
	}
}

func TestCustomServerNameHostAndHeadProbe(t *testing.T) {
	srv, err := NewServer(ServerConfig{
		Host:          "127.0.0.1",
		Port:          2232,
		ServerName:    "CFmcp-TY",
		AuthToken:     "node-token",
		WorkspacePath: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if srv.httpSrv.Addr != "127.0.0.1:2232" {
		t.Fatalf("unexpected addr %q", srv.httpSrv.Addr)
	}
	headBad := httptest.NewRequest(http.MethodHead, "/mcp/bad", nil)
	recBad := httptest.NewRecorder()
	srv.httpSrv.Handler.ServeHTTP(recBad, headBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad HEAD, got %d", recBad.Code)
	}
	headOK := httptest.NewRequest(http.MethodHead, "/mcp/node-token", nil)
	recOK := httptest.NewRecorder()
	srv.httpSrv.Handler.ServeHTTP(recOK, headOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on good HEAD, got %d", recOK.Code)
	}
	initRec := doMCPPost(srv.httpSrv.Handler, "/mcp/node-token", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	if initRec.Code != http.StatusOK || !strings.Contains(initRec.Body.String(), `"name":"CFmcp-TY"`) {
		t.Fatalf("unexpected initialize body: %d %s", initRec.Code, initRec.Body.String())
	}
}

func TestStreamableRoutingAndSSERouting(t *testing.T) {
	token := "sse"
	srv, err := NewServer(ServerConfig{AuthToken: token, WorkspacePath: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	initRec := doMCPPost(srv.httpSrv.Handler, "/mcp/"+token, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	if initRec.Code != http.StatusOK || !strings.Contains(initRec.Body.String(), "serverInfo") {
		t.Fatalf("credential changed routing: %d %s", initRec.Code, initRec.Body.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/mcp/"+token+"/sse", nil)
	req.RemoteAddr = "127.0.0.1:45678"
	req.Host = "mcp.example.com"
	ctx, cancel := context.WithTimeout(req.Context(), 100*time.Millisecond)
	defer cancel()
	rec := httptest.NewRecorder()
	srv.httpSrv.Handler.ServeHTTP(rec, req.WithContext(ctx))
	if rec.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("expected SSE stream, got %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestOversizedMCPRequestRejectedAndTimeouts(t *testing.T) {
	srv, err := NewServer(ServerConfig{AuthToken: "t", WorkspacePath: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	body := bytes.NewReader(make([]byte, MaxRequestBodyBytes+1))
	req := httptest.NewRequest(http.MethodPost, "/mcp/t", body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.httpSrv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d", rec.Code)
	}
	if srv.httpSrv.WriteTimeout != 0 || srv.httpSrv.ReadHeaderTimeout != 15*time.Second {
		t.Fatalf("unexpected timeouts: write=%s header=%s", srv.httpSrv.WriteTimeout, srv.httpSrv.ReadHeaderTimeout)
	}
}
