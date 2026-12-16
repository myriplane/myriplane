// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package static

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/myriplane/config"
)

func TestNewStaticHandler_ValidConfig(t *testing.T) {
	// Create a temp directory for testing
	tmpDir := t.TempDir()

	// Create an index.html file
	indexPath := filepath.Join(tmpDir, "index.html")
	if err := os.WriteFile(indexPath, []byte("<html>test</html>"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   tmpDir,
			SPA:    false,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	if len(handler.hosts) != 1 {
		t.Errorf("expected 1 host, got %d", len(handler.hosts))
	}

	hosts := handler.Hosts()
	if len(hosts) != 1 || hosts[0] != "test.example.com" {
		t.Errorf("unexpected hosts: %v", hosts)
	}
}

func TestNewStaticHandler_MissingServer(t *testing.T) {
	tmpDir := t.TempDir()

	configs := []*config.StaticHostConfig{
		{
			Server: "",
			Root:   tmpDir,
		},
	}

	_, err := NewStaticHandler(configs, 0)
	if err == nil {
		t.Error("expected error for missing server field")
	}
}

func TestNewStaticHandler_MissingRoot(t *testing.T) {
	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   "",
		},
	}

	_, err := NewStaticHandler(configs, 0)
	if err == nil {
		t.Error("expected error for missing root field")
	}
}

func TestNewStaticHandler_NonExistentRoot(t *testing.T) {
	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   "/nonexistent/path/that/should/not/exist",
		},
	}

	_, err := NewStaticHandler(configs, 0)
	if err == nil {
		t.Error("expected error for non-existent root path")
	}
}

func TestNewStaticHandler_RootNotDirectory(t *testing.T) {
	// Create a temp file (not directory)
	tmpFile, err := os.CreateTemp("", "static_test")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	_ = tmpFile.Close()
	defer func() { _ = os.Remove(tmpFile.Name()) }()

	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   tmpFile.Name(),
		},
	}

	_, err = NewStaticHandler(configs, 0)
	if err == nil {
		t.Error("expected error for root path that is not a directory")
	}
}

func TestNewStaticHandler_DuplicateHostname(t *testing.T) {
	tmpDir1 := t.TempDir()
	tmpDir2 := t.TempDir()

	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   tmpDir1,
		},
		{
			Server: "test.example.com", // Duplicate hostname
			Root:   tmpDir2,
		},
	}

	_, err := NewStaticHandler(configs, 0)
	if err == nil {
		t.Fatal("expected error for duplicate hostname configuration")
	}

	// Verify error message mentions the duplicate hostname
	errMsg := err.Error()
	if !strings.Contains(errMsg, "duplicate") {
		t.Errorf("error message should mention 'duplicate', got: %v", err)
	}
	if !strings.Contains(errMsg, "test.example.com") {
		t.Errorf("error message should mention the hostname 'test.example.com', got: %v", err)
	}
}

func TestServeIfMatch_MatchingHost(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a test file
	testContent := "Hello, World!"
	if err := os.WriteFile(filepath.Join(tmpDir, "test.txt"), []byte(testContent), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   tmpDir,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/test.txt", nil)
	req.Host = "test.example.com"
	rec := httptest.NewRecorder()

	matched := handler.ServeIfMatch(rec, req)

	if !matched {
		t.Error("expected ServeIfMatch to return true for matching host")
	}

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	if rec.Body.String() != testContent {
		t.Errorf("expected body %q, got %q", testContent, rec.Body.String())
	}
}

func TestServeIfMatch_NonMatchingHost(t *testing.T) {
	tmpDir := t.TempDir()

	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   tmpDir,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/test.txt", nil)
	req.Host = "other.example.com"
	rec := httptest.NewRecorder()

	matched := handler.ServeIfMatch(rec, req)

	if matched {
		t.Error("expected ServeIfMatch to return false for non-matching host")
	}
}

func TestServeIfMatch_HostWithPort(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a test file
	if err := os.WriteFile(filepath.Join(tmpDir, "test.txt"), []byte("test"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   tmpDir,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/test.txt", nil)
	req.Host = "test.example.com:8443"
	rec := httptest.NewRecorder()

	matched := handler.ServeIfMatch(rec, req)

	if !matched {
		t.Error("expected ServeIfMatch to return true when host includes port")
	}
}

func TestServeIfMatch_IPv6Addresses(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a test file
	testContent := "IPv6 test content"
	if err := os.WriteFile(filepath.Join(tmpDir, "test.txt"), []byte(testContent), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	// Test with IPv6 loopback address
	configs := []*config.StaticHostConfig{
		{
			Server: "::1",
			Root:   tmpDir,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	tests := []struct {
		name     string
		host     string
		expected bool
	}{
		{
			name:     "IPv6 with brackets and port",
			host:     "[::1]:8443",
			expected: true,
		},
		{
			name:     "IPv6 without brackets or port",
			host:     "::1",
			expected: true,
		},
		{
			name:     "IPv6 with brackets no port",
			host:     "[::1]",
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test.txt", nil)
			req.Host = tt.host
			rec := httptest.NewRecorder()

			matched := handler.ServeIfMatch(rec, req)

			if matched != tt.expected {
				t.Errorf("expected ServeIfMatch to return %v for host %q, got %v", tt.expected, tt.host, matched)
			}

			if matched && rec.Code == http.StatusOK {
				if rec.Body.String() != testContent {
					t.Errorf("expected body %q, got %q", testContent, rec.Body.String())
				}
			}
		})
	}
}

func TestServeIfMatch_IPv6FullAddress(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a test file
	testContent := "IPv6 full address test"
	if err := os.WriteFile(filepath.Join(tmpDir, "test.txt"), []byte(testContent), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	// Test with full IPv6 address
	configs := []*config.StaticHostConfig{
		{
			Server: "2001:db8::1",
			Root:   tmpDir,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	tests := []struct {
		name     string
		host     string
		expected bool
	}{
		{
			name:     "IPv6 full address with brackets and port",
			host:     "[2001:db8::1]:8080",
			expected: true,
		},
		{
			name:     "IPv6 full address without brackets or port",
			host:     "2001:db8::1",
			expected: true,
		},
		{
			name:     "IPv6 full address with brackets no port",
			host:     "[2001:db8::1]",
			expected: true,
		},
		{
			name:     "Different IPv6 address should not match",
			host:     "[2001:db8::2]:8080",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test.txt", nil)
			req.Host = tt.host
			rec := httptest.NewRecorder()

			matched := handler.ServeIfMatch(rec, req)

			if matched != tt.expected {
				t.Errorf("expected ServeIfMatch to return %v for host %q, got %v", tt.expected, tt.host, matched)
			}

			if matched && tt.expected && rec.Code == http.StatusOK {
				if rec.Body.String() != testContent {
					t.Errorf("expected body %q, got %q", testContent, rec.Body.String())
				}
			}
		})
	}
}

func TestHostMatches(t *testing.T) {
	tmpDir := t.TempDir()

	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   tmpDir,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	if !handler.HostMatches("test.example.com") {
		t.Error("expected HostMatches to return true for configured host")
	}

	if handler.HostMatches("other.example.com") {
		t.Error("expected HostMatches to return false for non-configured host")
	}
}

func TestSPAMode(t *testing.T) {
	tmpDir := t.TempDir()

	// Create an index.html file
	indexContent := "<html>SPA index</html>"
	if err := os.WriteFile(filepath.Join(tmpDir, "index.html"), []byte(indexContent), 0644); err != nil {
		t.Fatalf("failed to create index.html: %v", err)
	}

	// Create another file that should be served directly
	cssContent := "body { color: red; }"
	if err := os.WriteFile(filepath.Join(tmpDir, "styles.css"), []byte(cssContent), 0644); err != nil {
		t.Fatalf("failed to create styles.css: %v", err)
	}

	configs := []*config.StaticHostConfig{
		{
			Server: "spa.example.com",
			Root:   tmpDir,
			SPA:    true,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	// Test that a non-existent path returns index.html in SPA mode
	req := httptest.NewRequest(http.MethodGet, "/some/route/that/doesnt/exist", nil)
	req.Host = "spa.example.com"
	rec := httptest.NewRecorder()

	matched := handler.ServeIfMatch(rec, req)
	if !matched {
		t.Error("expected ServeIfMatch to return true")
	}

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200 for SPA route, got %d", rec.Code)
	}

	if rec.Body.String() != indexContent {
		t.Errorf("expected index.html content, got %q", rec.Body.String())
	}

	// Test that existing files are still served directly
	req2 := httptest.NewRequest(http.MethodGet, "/styles.css", nil)
	req2.Host = "spa.example.com"
	rec2 := httptest.NewRecorder()

	handler.ServeIfMatch(rec2, req2)

	if rec2.Body.String() != cssContent {
		t.Errorf("expected CSS content, got %q", rec2.Body.String())
	}
}

func TestMIMETypeHandling(t *testing.T) {
	tmpDir := t.TempDir()

	// Create test files with various extensions
	files := map[string]string{
		"script.js":  "console.log('test');",
		"styles.css": "body {}",
		"data.json":  "{}",
		"font.woff2": "fake-font-data",
		"app.wasm":   "fake-wasm-data",
		"image.svg":  "<svg></svg>",
		"index.html": "<html></html>",
	}

	for name, content := range files {
		if err := os.WriteFile(filepath.Join(tmpDir, name), []byte(content), 0644); err != nil {
			t.Fatalf("failed to create %s: %v", name, err)
		}
	}

	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   tmpDir,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	expectedMIME := map[string]string{
		"/script.js":  "application/javascript",
		"/styles.css": "text/css",
		"/data.json":  "application/json",
		"/font.woff2": "font/woff2",
		"/app.wasm":   "application/wasm",
		"/image.svg":  "image/svg+xml",
		"/index.html": "text/html",
	}

	for path, expectedType := range expectedMIME {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "test.example.com"
		rec := httptest.NewRecorder()

		handler.ServeIfMatch(rec, req)

		contentType := rec.Header().Get("Content-Type")
		if contentType != expectedType {
			t.Errorf("for %s: expected Content-Type %q, got %q", path, expectedType, contentType)
		}
	}
}

func TestMIMEOverrides(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a test file
	if err := os.WriteFile(filepath.Join(tmpDir, "custom.xyz"), []byte("data"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   tmpDir,
			MimeOverrides: []map[string]string{
				{".xyz": "application/custom-type"},
			},
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/custom.xyz", nil)
	req.Host = "test.example.com"
	rec := httptest.NewRecorder()

	handler.ServeIfMatch(rec, req)

	contentType := rec.Header().Get("Content-Type")
	if contentType != "application/custom-type" {
		t.Errorf("expected Content-Type %q, got %q", "application/custom-type", contentType)
	}
}

func TestGetHostCertificates_NoCerts(t *testing.T) {
	tmpDir := t.TempDir()

	configs := []*config.StaticHostConfig{
		{
			Server: "test.example.com",
			Root:   tmpDir,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	certs := handler.GetHostCertificates()
	if len(certs) != 0 {
		t.Errorf("expected no certificates, got %d", len(certs))
	}
}

func TestMultipleHosts(t *testing.T) {
	tmpDir1 := t.TempDir()
	tmpDir2 := t.TempDir()

	// Create different content in each directory
	if err := os.WriteFile(filepath.Join(tmpDir1, "test.txt"), []byte("host1"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir2, "test.txt"), []byte("host2"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	configs := []*config.StaticHostConfig{
		{
			Server: "host1.example.com",
			Root:   tmpDir1,
		},
		{
			Server: "host2.example.com",
			Root:   tmpDir2,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	hosts := handler.Hosts()
	if len(hosts) != 2 {
		t.Errorf("expected 2 hosts, got %d", len(hosts))
	}

	// Test host1
	req1 := httptest.NewRequest(http.MethodGet, "/test.txt", nil)
	req1.Host = "host1.example.com"
	rec1 := httptest.NewRecorder()
	handler.ServeIfMatch(rec1, req1)

	if rec1.Body.String() != "host1" {
		t.Errorf("expected 'host1', got %q", rec1.Body.String())
	}

	// Test host2
	req2 := httptest.NewRequest(http.MethodGet, "/test.txt", nil)
	req2.Host = "host2.example.com"
	rec2 := httptest.NewRecorder()
	handler.ServeIfMatch(rec2, req2)

	if rec2.Body.String() != "host2" {
		t.Errorf("expected 'host2', got %q", rec2.Body.String())
	}
}

func TestNewStaticHandler_TLSConfigValidation(t *testing.T) {
	tmpDir := t.TempDir()

	tests := []struct {
		name        string
		tlsCert     string
		tlsKey      string
		expectError bool
		errorMsg    string
	}{
		{
			name:        "only TLSCert provided",
			tlsCert:     "/path/to/cert.pem",
			tlsKey:      "",
			expectError: true,
			errorMsg:    "both tls_cert and tls_key must be provided together",
		},
		{
			name:        "only TLSKey provided",
			tlsCert:     "",
			tlsKey:      "/path/to/key.pem",
			expectError: true,
			errorMsg:    "both tls_cert and tls_key must be provided together",
		},
		{
			name:        "neither TLSCert nor TLSKey provided",
			tlsCert:     "",
			tlsKey:      "",
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configs := []*config.StaticHostConfig{
				{
					Server:  "test.example.com",
					Root:    tmpDir,
					TLSCert: tt.tlsCert,
					TLSKey:  tt.tlsKey,
				},
			}

			_, err := NewStaticHandler(configs, 0)
			if tt.expectError {
				if err == nil {
					t.Errorf("expected error containing %q, got nil", tt.errorMsg)
				} else if !strings.Contains(err.Error(), tt.errorMsg) {
					t.Errorf("expected error containing %q, got %q", tt.errorMsg, err.Error())
				}
			} else {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
			}
		})
	}
}

// TestSPAPathTraversalPrevention tests that path traversal attacks are prevented in SPA mode
func TestSPAPathTraversalPrevention(t *testing.T) {
	// Create a temp directory structure
	tmpDir := t.TempDir()

	// Create index.html in the root
	indexContent := "<html>SPA index</html>"
	if err := os.WriteFile(filepath.Join(tmpDir, "index.html"), []byte(indexContent), 0644); err != nil {
		t.Fatalf("failed to create index.html: %v", err)
	}

	// Create a sensitive file outside the web root that should NOT be accessible
	parentDir := filepath.Dir(tmpDir)
	sensitiveFile := filepath.Join(parentDir, "sensitive.txt")
	sensitiveContent := "SENSITIVE DATA"
	if err := os.WriteFile(sensitiveFile, []byte(sensitiveContent), 0644); err != nil {
		t.Fatalf("failed to create sensitive file: %v", err)
	}
	defer func() { _ = os.Remove(sensitiveFile) }()

	configs := []*config.StaticHostConfig{
		{
			Server: "spa.example.com",
			Root:   tmpDir,
			SPA:    true,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	// Test various path traversal attempts
	// Note: URL-encoded paths like /%2e%2e are automatically decoded by Go's HTTP stack
	// before reaching our handler, so they're tested as their decoded form
	traversalPaths := []string{
		"/../sensitive.txt",
		"/../../../sensitive.txt",
		"/./../../sensitive.txt",
		"/subdir/../../../sensitive.txt",
	}

	for _, path := range traversalPaths {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "spa.example.com"
		rec := httptest.NewRecorder()

		handler.ServeIfMatch(rec, req)

		// Should either serve index.html (SPA fallback) or 404, but NEVER the sensitive file
		body := rec.Body.String()
		if body == sensitiveContent {
			t.Errorf("path %q leaked sensitive file content!", path)
		}

		// For SPA mode, should serve index.html for non-existent/escaped paths
		if rec.Code == http.StatusOK && body != indexContent {
			t.Errorf("path %q returned unexpected content: %q", path, body)
		}
	}
}

// TestSPAAbsolutePathHandling tests that absolute paths in URLs are handled correctly
func TestSPAAbsolutePathHandling(t *testing.T) {
	tmpDir := t.TempDir()

	// Create index.html
	indexContent := "<html>index</html>"
	if err := os.WriteFile(filepath.Join(tmpDir, "index.html"), []byte(indexContent), 0644); err != nil {
		t.Fatalf("failed to create index.html: %v", err)
	}

	// Create a valid file
	validContent := "valid file"
	if err := os.WriteFile(filepath.Join(tmpDir, "valid.txt"), []byte(validContent), 0644); err != nil {
		t.Fatalf("failed to create valid.txt: %v", err)
	}

	configs := []*config.StaticHostConfig{
		{
			Server: "spa.example.com",
			Root:   tmpDir,
			SPA:    true,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	// Test that normal absolute URL paths work correctly
	req := httptest.NewRequest(http.MethodGet, "/valid.txt", nil)
	req.Host = "spa.example.com"
	rec := httptest.NewRecorder()

	handler.ServeIfMatch(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	if rec.Body.String() != validContent {
		t.Errorf("expected valid file content, got %q", rec.Body.String())
	}
}

// TestSPANestedPaths tests that nested paths work correctly in SPA mode
func TestSPANestedPaths(t *testing.T) {
	tmpDir := t.TempDir()

	// Create index.html
	indexContent := "<html>index</html>"
	if err := os.WriteFile(filepath.Join(tmpDir, "index.html"), []byte(indexContent), 0644); err != nil {
		t.Fatalf("failed to create index.html: %v", err)
	}

	// Create a nested directory structure
	nestedDir := filepath.Join(tmpDir, "assets", "js")
	if err := os.MkdirAll(nestedDir, 0755); err != nil {
		t.Fatalf("failed to create nested dir: %v", err)
	}

	nestedContent := "nested file content"
	if err := os.WriteFile(filepath.Join(nestedDir, "app.js"), []byte(nestedContent), 0644); err != nil {
		t.Fatalf("failed to create nested file: %v", err)
	}

	configs := []*config.StaticHostConfig{
		{
			Server: "spa.example.com",
			Root:   tmpDir,
			SPA:    true,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	// Test that nested paths work correctly
	req := httptest.NewRequest(http.MethodGet, "/assets/js/app.js", nil)
	req.Host = "spa.example.com"
	rec := httptest.NewRecorder()

	handler.ServeIfMatch(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	if rec.Body.String() != nestedContent {
		t.Errorf("expected nested file content, got %q", rec.Body.String())
	}

	// Test that non-existent nested paths return index.html
	req2 := httptest.NewRequest(http.MethodGet, "/assets/nonexistent/route", nil)
	req2.Host = "spa.example.com"
	rec2 := httptest.NewRecorder()

	handler.ServeIfMatch(rec2, req2)

	if rec2.Code != http.StatusOK {
		t.Errorf("expected status 200 for SPA fallback, got %d", rec2.Code)
	}

	if rec2.Body.String() != indexContent {
		t.Errorf("expected index.html for non-existent nested path, got %q", rec2.Body.String())
	}
}

// TestSPASimilarRootNames tests that paths don't escape to similarly-named directories
func TestSPASimilarRootNames(t *testing.T) {
	// Create two temp directories with similar names
	parentDir := t.TempDir()
	rootDir := filepath.Join(parentDir, "root")
	siblingDir := filepath.Join(parentDir, "root123")

	if err := os.Mkdir(rootDir, 0755); err != nil {
		t.Fatalf("failed to create root dir: %v", err)
	}
	if err := os.Mkdir(siblingDir, 0755); err != nil {
		t.Fatalf("failed to create sibling dir: %v", err)
	}

	// Create index.html in root
	indexContent := "<html>index</html>"
	if err := os.WriteFile(filepath.Join(rootDir, "index.html"), []byte(indexContent), 0644); err != nil {
		t.Fatalf("failed to create index.html: %v", err)
	}

	// Create a file in the sibling directory that should NOT be accessible
	siblingContent := "sibling data"
	if err := os.WriteFile(filepath.Join(siblingDir, "data.txt"), []byte(siblingContent), 0644); err != nil {
		t.Fatalf("failed to create sibling file: %v", err)
	}

	configs := []*config.StaticHostConfig{
		{
			Server: "spa.example.com",
			Root:   rootDir,
			SPA:    true,
		},
	}

	handler, err := NewStaticHandler(configs, 0)
	if err != nil {
		t.Fatalf("NewStaticHandler failed: %v", err)
	}

	// Try to access the sibling directory via path traversal
	req := httptest.NewRequest(http.MethodGet, "/../root123/data.txt", nil)
	req.Host = "spa.example.com"
	rec := httptest.NewRecorder()

	handler.ServeIfMatch(rec, req)

	// Should NOT return sibling content
	if rec.Body.String() == siblingContent {
		t.Error("path traversal allowed access to sibling directory!")
	}

	// Should serve index.html instead (SPA fallback)
	if rec.Code == http.StatusOK && rec.Body.String() != indexContent {
		t.Errorf("expected index.html, got %q", rec.Body.String())
	}
}
