package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gochat/internal/auth"
	"gochat/internal/config"
	"gochat/internal/store"
)

func TestCreateAdminBootstrap(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := config.Config{
		Database: config.Database{Path: filepath.Join(dir, "chat.db")},
		Auth:     config.Auth{SessionTTL: config.Duration(time.Hour), InviteTTL: config.Duration(time.Hour)},
	}
	var out bytes.Buffer
	input := "admin\nAdmin\ncorrect horse battery\ncorrect horse battery\n"
	if err := createAdmin(ctx, cfg, strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "created") {
		t.Fatalf("output = %q", out.String())
	}
	if err := createAdmin(ctx, cfg, strings.NewReader(input), &out); err == nil {
		t.Fatal("second bootstrap should fail")
	}
	db, err := store.Open(ctx, cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	user, hash, err := store.NewAuthRepo(db).UserByLogin(ctx, "admin")
	if err != nil || user.Role != auth.RoleAdmin || len(hash) == 0 {
		t.Fatalf("admin user = %+v hash=%d err=%v", user, len(hash), err)
	}
}
