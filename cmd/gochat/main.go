package main

import (
	"log"
	"net/http"
	"path/filepath"
	"sync"
	"text/template"

	"gochat/internal/chat"
)

type templateHandler struct {
	once     sync.Once
	filename string
	templ    *template.Template
}

func (t *templateHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	t.once.Do(
		func() {
			t.templ = template.Must(template.ParseFiles(filepath.Join("web", "templates", t.filename)))
		},
	)
	t.templ.Execute(w, r)
}

func main() {
	r := chat.NewRoom()

	http.Handle("/", &templateHandler{filename: "chat.html"})
	http.Handle("/room", r)

	go r.Run()

	log.Println("Starting web server on 8080 port")
	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Fatal("ListenAndServe:", err)
	}

}
