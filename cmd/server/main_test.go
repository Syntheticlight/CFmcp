package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadDotEnvPreservesExistingEnvironment(t *testing.T) {
	tmp := t.TempDir()
	envFile := filepath.Join(tmp, ".env")
	if err := os.WriteFile(envFile, []byte("AUTH_TOKEN=from-file\nONLY_IN_FILE=loaded\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUTH_TOKEN", "from-process")
	_ = os.Unsetenv("ONLY_IN_FILE")
	t.Cleanup(func() { _ = os.Unsetenv("ONLY_IN_FILE") })

	if loadDotEnv(envFile) == "" {
		t.Fatal("expected resolved env path")
	}
	if got := os.Getenv("AUTH_TOKEN"); got != "from-process" {
		t.Fatalf("process env must win, got %q", got)
	}
	if got := os.Getenv("ONLY_IN_FILE"); got != "loaded" {
		t.Fatalf("expected loaded, got %q", got)
	}
}

func TestLoadDotEnvHandlesBOMAndCRLF(t *testing.T) {
	tmp := t.TempDir()
	envFile := filepath.Join(tmp, ".env")
	if err := os.WriteFile(envFile, []byte("\xef\xbb\xbfCFMCP_TEST_BOM=ok\r\nCFMCP_TEST_CRLF=\"value\"\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_ = os.Unsetenv("CFMCP_TEST_BOM")
	_ = os.Unsetenv("CFMCP_TEST_CRLF")
	t.Cleanup(func() {
		_ = os.Unsetenv("CFMCP_TEST_BOM")
		_ = os.Unsetenv("CFMCP_TEST_CRLF")
	})
	loadDotEnv(envFile)
	if os.Getenv("CFMCP_TEST_BOM") != "ok" || os.Getenv("CFMCP_TEST_CRLF") != "value" {
		t.Fatalf("BOM/CRLF env parsing failed")
	}
}

func TestLoadDotEnvTightensFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows permissions use ACLs")
	}
	tmp := t.TempDir()
	envFile := filepath.Join(tmp, ".env")
	if err := os.WriteFile(envFile, []byte("PERMISSION_TEST=value\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_ = os.Unsetenv("PERMISSION_TEST")
	t.Cleanup(func() { _ = os.Unsetenv("PERMISSION_TEST") })
	loadDotEnv(envFile)
	info, err := os.Stat(envFile)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600, got %04o", info.Mode().Perm())
	}
}

func TestValidateSecurityConfig(t *testing.T) {
	if err := validateSecurityConfig("", "", false, false); err == nil {
		t.Fatal("expected error when no auth configured")
	}
	if err := validateSecurityConfig("tok", "", false, true); err == nil {
		t.Fatal("expected error when CF_ACCESS_REQUIRED=true without verifier")
	}
	if err := validateSecurityConfig("tok", "", false, false); err != nil {
		t.Fatalf("admin token should be accepted: %v", err)
	}
	if err := validateSecurityConfig("", "ro", false, false); err != nil {
		t.Fatalf("readonly token should be accepted: %v", err)
	}
	if err := validateSecurityConfig("", "", true, true); err != nil {
		t.Fatalf("CF Access verifier alone should be accepted: %v", err)
	}
}
