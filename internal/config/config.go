package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server   Server   `yaml:"server"`
	Database Database `yaml:"database"`
	Auth     Auth     `yaml:"auth"`
	Storage  Storage  `yaml:"storage"`
	Chat     Chat     `yaml:"chat"`
}

type Server struct {
	Addr              string   `yaml:"addr"`
	ReadHeaderTimeout Duration `yaml:"read_header_timeout"`
	Template          string   `yaml:"template"`
	WebRoot           string   `yaml:"web_root"`
	PublicURL         string   `yaml:"public_url"`
	SecureCookies     bool     `yaml:"secure_cookies"`
}

type Database struct {
	Path string `yaml:"path"`
}

type Auth struct {
	SessionTTL Duration `yaml:"session_ttl"`
	InviteTTL  Duration `yaml:"invite_ttl"`
}

type Storage struct {
	UploadsDir         string   `yaml:"uploads_dir"`
	MaxFilesPerMessage int      `yaml:"max_files_per_message"`
	MaxFileSize        ByteSize `yaml:"max_file_size"`
	UserQuota          ByteSize `yaml:"user_quota"`
}

type Chat struct {
	SocketBufferSize  int      `yaml:"socket_buffer_size"`
	MessageBufferSize int      `yaml:"message_buffer_size"`
	HistoryLimit      int      `yaml:"history_limit"`
	MaxMessageSize    int64    `yaml:"max_message_size"`
	PageSize          int      `yaml:"page_size"`
	TypingTimeout     Duration `yaml:"typing_timeout"`
}

// Duration lets the YAML use values like "5s" instead of nanoseconds.
type Duration time.Duration

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	v, err := time.ParseDuration(value.Value)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// ByteSize parses human-readable sizes such as 10MiB or 1GiB.
type ByteSize int64

func (b *ByteSize) UnmarshalYAML(value *yaml.Node) error {
	s := strings.TrimSpace(value.Value)
	units := []struct {
		suffix string
		mult   int64
	}{
		{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10},
		{"GB", 1_000_000_000}, {"MB", 1_000_000}, {"KB", 1_000},
		{"B", 1},
	}
	upper := strings.ToUpper(s)
	for _, unit := range units {
		suffix := strings.ToUpper(unit.suffix)
		if strings.HasSuffix(upper, suffix) {
			number := strings.TrimSpace(s[:len(s)-len(unit.suffix)])
			n, err := strconv.ParseInt(number, 10, 64)
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid byte size %q", s)
			}
			*b = ByteSize(n * unit.mult)
			return nil
		}
	}
	return fmt.Errorf("invalid byte size %q", s)
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

func (c Config) Validate() error {
	switch {
	case c.Server.Addr == "":
		return errors.New("server.addr is required")
	case c.Server.ReadHeaderTimeout <= 0:
		return errors.New("server.read_header_timeout must be positive")
	case c.Server.Template == "":
		return errors.New("server.template is required")
	case c.Server.WebRoot == "":
		return errors.New("server.web_root is required")
	case c.Server.PublicURL == "":
		return errors.New("server.public_url is required")
	case !validURL(c.Server.PublicURL):
		return errors.New("server.public_url must be an absolute http(s) URL")
	case c.Database.Path == "":
		return errors.New("database.path is required")
	case c.Auth.SessionTTL <= 0:
		return errors.New("auth.session_ttl must be positive")
	case c.Auth.InviteTTL <= 0:
		return errors.New("auth.invite_ttl must be positive")
	case c.Storage.UploadsDir == "":
		return errors.New("storage.uploads_dir is required")
	case c.Storage.MaxFilesPerMessage <= 0:
		return errors.New("storage.max_files_per_message must be positive")
	case c.Storage.MaxFileSize <= 0:
		return errors.New("storage.max_file_size must be positive")
	case c.Storage.UserQuota <= 0:
		return errors.New("storage.user_quota must be positive")
	case c.Chat.SocketBufferSize <= 0:
		return errors.New("chat.socket_buffer_size must be positive")
	case c.Chat.MessageBufferSize <= 0:
		return errors.New("chat.message_buffer_size must be positive")
	case c.Chat.HistoryLimit <= 0:
		return errors.New("chat.history_limit must be positive")
	case c.Chat.MaxMessageSize <= 0:
		return errors.New("chat.max_message_size must be positive")
	case c.Chat.PageSize <= 0:
		return errors.New("chat.page_size must be positive")
	case c.Chat.TypingTimeout <= 0:
		return errors.New("chat.typing_timeout must be positive")
	}
	return nil
}

func validURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
