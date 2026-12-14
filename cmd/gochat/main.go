package main

import (
	"log"

	"gochat/internal/config"
	"gochat/internal/server"
)

func main() {
	cfg, err := config.Load("config.yaml")
	if err != nil {
		log.Fatal("config:", err)
	}
	if err := server.Run(cfg); err != nil {
		log.Fatal("server:", err)
	}
}
