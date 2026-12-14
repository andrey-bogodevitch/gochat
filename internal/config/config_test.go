package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	path := writeConfig(t, `
server:
  addr: ":9090"
  read_header_timeout: 3s
  template: web/templates/chat.html
chat:
  socket_buffer_size: 512
  message_buffer_size: 64
  history_limit: 10
  max_message_size: 2048
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Addr != ":9090" || cfg.Server.Template != "web/templates/chat.html" {
		t.Fatalf("server = %+v", cfg.Server)
	}
	if time.Duration(cfg.Server.ReadHeaderTimeout) != 3*time.Second {
		t.Fatalf("timeout = %v", cfg.Server.ReadHeaderTimeout)
	}
	want := Chat{SocketBufferSize: 512, MessageBufferSize: 64, HistoryLimit: 10, MaxMessageSize: 2048}
	if cfg.Chat != want {
		t.Fatalf("chat = %+v, want %+v", cfg.Chat, want)
	}
}

func TestLoadRejectsInvalid(t *testing.T) {
	tests := map[string]string{
		"missing addr": `
server:
  read_header_timeout: 3s
  template: chat.html
`,
		"bad duration": `
server:
  addr: ":9090"
  read_header_timeout: five
  template: chat.html
`,
		"zero limit": `
server:
  addr: ":9090"
  read_header_timeout: 3s
  template: chat.html
chat:
  socket_buffer_size: 512
  message_buffer_size: 64
  history_limit: 0
  max_message_size: 2048
`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeConfig(t, body)); err == nil {
				t.Fatal("want error")
			}
		})
	}
}
