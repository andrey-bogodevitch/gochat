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

const validYAML = `
server:
  addr: ":9090"
  read_header_timeout: 3s
  web_root: web/dist
  public_url: http://localhost:9090
  secure_cookies: false
database:
  path: data/gochat.db
auth:
  session_ttl: 720h
  invite_ttl: 168h
storage:
  uploads_dir: data/uploads
  max_files_per_message: 5
  max_file_size: 10MiB
  user_quota: 1GiB
chat:
  socket_buffer_size: 512
  message_buffer_size: 64
  max_message_size: 2048
  page_size: 50
  typing_timeout: 5s
`

func TestLoad(t *testing.T) {
	cfg, err := Load(writeConfig(t, validYAML))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Addr != ":9090" || cfg.Server.PublicURL != "http://localhost:9090" {
		t.Fatalf("server = %+v", cfg.Server)
	}
	if time.Duration(cfg.Server.ReadHeaderTimeout) != 3*time.Second {
		t.Fatalf("timeout = %v", cfg.Server.ReadHeaderTimeout)
	}
	if cfg.Database.Path != "data/gochat.db" {
		t.Fatalf("database = %+v", cfg.Database)
	}
	if time.Duration(cfg.Auth.SessionTTL) != 30*24*time.Hour || time.Duration(cfg.Auth.InviteTTL) != 7*24*time.Hour {
		t.Fatalf("auth = %+v", cfg.Auth)
	}
	if cfg.Storage.MaxFilesPerMessage != 5 || cfg.Storage.MaxFileSize != 10*1024*1024 || cfg.Storage.UserQuota != 1024*1024*1024 {
		t.Fatalf("storage = %+v", cfg.Storage)
	}
	if cfg.Chat.PageSize != 50 || time.Duration(cfg.Chat.TypingTimeout) != 5*time.Second || cfg.Chat.MaxMessageSize != 2048 {
		t.Fatalf("chat = %+v", cfg.Chat)
	}
}

func TestLoadRejectsInvalidTeamChatConfig(t *testing.T) {
	tests := map[string]string{
		"missing addr": `
server:
  read_header_timeout: 3s
  web_root: dist
  public_url: http://localhost
`,
		"bad duration": `
server:
  addr: ":9090"
  read_header_timeout: five
  web_root: dist
  public_url: http://localhost
`,
		"bad byte size": `
database:
  path: db
auth:
  session_ttl: 1h
  invite_ttl: 1h
storage:
  uploads_dir: uploads
  max_files_per_message: 5
  max_file_size: huge
  user_quota: 1GiB
server:
  addr: ":9090"
  read_header_timeout: 3s
  web_root: web/dist
  public_url: http://localhost
chat:
  page_size: 50
  typing_timeout: 5s
`,
		"zero page size": `
database:
  path: db
auth:
  session_ttl: 1h
  invite_ttl: 1h
storage:
  uploads_dir: uploads
  max_files_per_message: 5
  max_file_size: 10MiB
  user_quota: 1GiB
server:
  addr: ":9090"
  read_header_timeout: 3s
  web_root: web/dist
  public_url: http://localhost
chat:
  page_size: 0
  typing_timeout: 5s
`,
		"invalid public url": `
database:
  path: db
auth:
  session_ttl: 1h
  invite_ttl: 1h
storage:
  uploads_dir: uploads
  max_files_per_message: 5
  max_file_size: 10MiB
  user_quota: 1GiB
server:
  addr: ":9090"
  read_header_timeout: 3s
  web_root: web/dist
  public_url: not-a-url
chat:
  page_size: 50
  typing_timeout: 5s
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
