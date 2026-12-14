package server

import (
	"html/template"
	"log"
	"net/http"
	"time"

	"gochat/internal/chat"
	"gochat/internal/config"
)

func Run(cfg config.Config) error {
	templ, err := template.ParseFiles(cfg.Server.Template)
	if err != nil {
		return err
	}
	r := chat.NewRoom(cfg.Chat)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, req *http.Request) {
		if err := templ.Execute(w, nil); err != nil {
			log.Println("execute template:", err)
		}
	})
	mux.Handle("/room", r)

	go r.Run()

	srv := &http.Server{
		Addr:              cfg.Server.Addr,
		ReadHeaderTimeout: time.Duration(cfg.Server.ReadHeaderTimeout),
		Handler:           mux,
	}
	log.Printf("Starting web server on %s", cfg.Server.Addr)
	return srv.ListenAndServe()
}
