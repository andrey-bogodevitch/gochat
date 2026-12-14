package config

import (
	"errors"
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server Server `yaml:"server"`
	Chat   Chat   `yaml:"chat"`
}

type Server struct {
	Addr              string   `yaml:"addr"`
	ReadHeaderTimeout Duration `yaml:"read_header_timeout"`
	Template          string   `yaml:"template"`
}

type Chat struct {
	SocketBufferSize  int   `yaml:"socket_buffer_size"`
	MessageBufferSize int   `yaml:"message_buffer_size"`
	HistoryLimit      int   `yaml:"history_limit"`
	MaxMessageSize    int64 `yaml:"max_message_size"`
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
	case c.Chat.SocketBufferSize <= 0:
		return errors.New("chat.socket_buffer_size must be positive")
	case c.Chat.MessageBufferSize <= 0:
		return errors.New("chat.message_buffer_size must be positive")
	case c.Chat.HistoryLimit <= 0:
		return errors.New("chat.history_limit must be positive")
	case c.Chat.MaxMessageSize <= 0:
		return errors.New("chat.max_message_size must be positive")
	}
	return nil
}
