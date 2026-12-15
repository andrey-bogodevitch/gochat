package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"gochat/internal/auth"
	"gochat/internal/chat"
	"gochat/internal/config"
	"gochat/internal/store"
)

type App struct {
	Handler http.Handler
	DB      *store.DB
	Hub     *chat.Hub
	Files   *chat.LocalFileStore
}

func (a *App) Close() error {
	if a == nil || a.DB == nil {
		return nil
	}
	return a.DB.Close()
}

func NewApp(ctx context.Context, cfg config.Config) (*App, error) {
	db, err := store.Open(ctx, cfg.Database.Path)
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	files, err := chat.NewLocalFileStore(cfg.Storage.UploadsDir, int64(cfg.Storage.MaxFileSize))
	if err != nil {
		db.Close()
		return nil, err
	}
	authRepo := store.NewAuthRepo(db)
	chatRepo := store.NewChatRepo(db)
	limits := chat.Limits{
		PageSize:           cfg.Chat.PageSize,
		MaxMessageBytes:    int(cfg.Chat.MaxMessageSize),
		MaxFilesPerMessage: cfg.Storage.MaxFilesPerMessage,
		MaxFileSize:        int64(cfg.Storage.MaxFileSize),
		UserQuota:          int64(cfg.Storage.UserQuota),
		TypingTimeout:      time.Duration(cfg.Chat.TypingTimeout),
	}
	chatService := chat.NewService(chatRepo, nil, files, limits)
	hub := chat.NewHub(chatService, cfg.Chat.MessageBufferSize, cfg.Chat.MaxMessageSize, cfg.Server.PublicURL)
	authService := auth.NewService(authRepo, hub, auth.ServiceConfig{
		SessionTTL: time.Duration(cfg.Auth.SessionTTL),
		InviteTTL:  time.Duration(cfg.Auth.InviteTTL),
	})
	hub.SetSessionValidator(func(ctx context.Context, rawToken string) error {
		_, err := authService.Authenticate(ctx, rawToken)
		return err
	})
	if err := chatService.CleanupAttachments(ctx); err != nil {
		db.Close()
		return nil, err
	}
	authHandler := auth.NewHandler(authService, cfg.Server.PublicURL, cfg.Server.SecureCookies)
	chatHandler := chat.NewHandler(chatService, files, 1<<20, cfg.Server.PublicURL)

	mux := http.NewServeMux()
	authRoutes := authHandler.Routes()
	mux.Handle("/api/auth/", authRoutes)
	mux.Handle("/api/admin/", authRoutes)
	chatHandler.Register(mux, authHandler.RequireUser)
	mux.Handle("/ws", authHandler.RequireUser(http.HandlerFunc(hub.ServeWS)))
	spa := spaHandler(cfg.Server.WebRoot)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/uploads/") {
			http.NotFound(w, r)
			return
		}
		spa.ServeHTTP(w, r)
	})
	return &App{Handler: mux, DB: db, Hub: hub, Files: files}, nil
}

func spaHandler(webRoot string) http.Handler {
	root, err := filepath.Abs(webRoot)
	if err != nil {
		root = webRoot
	}
	indexPath := filepath.Join(root, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		clean := path.Clean("/" + r.URL.Path)
		if clean != "/" {
			name := strings.TrimPrefix(clean, "/")
			filePath := filepath.Join(root, filepath.FromSlash(name))
			rel, relErr := filepath.Rel(root, filePath)
			if relErr == nil && !strings.HasPrefix(rel, "..") {
				if info, statErr := os.Stat(filePath); statErr == nil && !info.IsDir() {
					http.ServeFile(w, r, filePath)
					return
				}
			}
		}
		http.ServeFile(w, r, indexPath)
	})
}

func Run(ctx context.Context, cfg config.Config) error {
	app, err := NewApp(ctx, cfg)
	if err != nil {
		return err
	}
	defer app.Close()

	srv := &http.Server{
		Addr:              cfg.Server.Addr,
		ReadHeaderTimeout: time.Duration(cfg.Server.ReadHeaderTimeout),
		Handler:           app.Handler,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Printf("Starting web server on %s", cfg.Server.Addr)
		err := srv.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errCh <- err
	}()

	hubCtx, cancelHub := context.WithCancel(ctx)
	defer cancelHub()
	hubDone := make(chan struct{})
	go func() {
		_ = app.Hub.Run(hubCtx)
		close(hubDone)
	}()

	select {
	case <-ctx.Done():
		cancelHub()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		select {
		case <-hubDone:
		case <-time.After(2 * time.Second):
		}
		return nil
	case err := <-errCh:
		cancelHub()
		return err
	}
}
