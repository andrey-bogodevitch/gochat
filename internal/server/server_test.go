package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gochat/internal/config"
)

func testConfig(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	webRoot := filepath.Join(dir, "dist")
	if err := os.MkdirAll(webRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webRoot, "index.html"), []byte("<html><body>SPA_INDEX</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	return config.Config{
		Server: config.Server{
			Addr: "127.0.0.1:0", ReadHeaderTimeout: config.Duration(5 * time.Second),
			WebRoot: webRoot, PublicURL: "http://example.com",
		},
		Database: config.Database{Path: filepath.Join(dir, "chat.db")},
		Auth: config.Auth{
			SessionTTL: config.Duration(time.Hour), InviteTTL: config.Duration(time.Hour),
		},
		Storage: config.Storage{
			UploadsDir: filepath.Join(dir, "uploads"), MaxFilesPerMessage: 5,
			MaxFileSize: config.ByteSize(10 << 20), UserQuota: config.ByteSize(1 << 30),
		},
		Chat: config.Chat{
			SocketBufferSize: 1024, MessageBufferSize: 256, MaxMessageSize: 4096,
			PageSize: 50, TypingTimeout: config.Duration(5 * time.Second),
		},
	}
}

func TestServerRoutesAndSPAFallback(t *testing.T) {
	ctx := context.Background()
	cfg := testConfig(t)
	if err := os.MkdirAll(cfg.Storage.UploadsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	tempUpload := filepath.Join(cfg.Storage.UploadsDir, ".upload-stale")
	if err := os.WriteFile(tempUpload, []byte("temp"), 0o600); err != nil {
		t.Fatal(err)
	}
	app, err := NewApp(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err := os.Stat(tempUpload); !os.IsNotExist(err) {
		t.Fatalf("stale temp upload was not cleaned: %v", err)
	}
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/chat/direct/42")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "SPA_INDEX") {
		t.Fatalf("spa fallback = %d %s", resp.StatusCode, body)
	}

	resp, err = http.Get(srv.URL + "/api/does-not-exist")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || strings.Contains(string(body), "SPA_INDEX") {
		t.Fatalf("unknown api = %d %s", resp.StatusCode, body)
	}

	resp, err = http.Get(srv.URL + "/api/auth/me")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || strings.Contains(string(body), "SPA_INDEX") {
		t.Fatalf("auth api = %d %s", resp.StatusCode, body)
	}

	resp, err = http.Get(srv.URL + "/uploads/secret")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || strings.Contains(string(body), "SPA_INDEX") {
		t.Fatalf("uploads path = %d %s", resp.StatusCode, body)
	}
}

func TestServerGracefulShutdown(t *testing.T) {
	cfg := testConfig(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	cfg.Server.Addr = addr
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg) }()

	var resp *http.Response
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		resp, err = http.Get("http://" + addr + "/")
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	resp.Body.Close()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not shut down")
	}
}
