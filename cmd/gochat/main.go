package main

import (
	"context"
	"flag"
	"log"
	"os"
	"time"

	"gochat/internal/config"
	"gochat/internal/server"
)

func timeDuration(d config.Duration) time.Duration {
	return time.Duration(d)
}

func main() {
	createAdminFlag := flag.Bool("create-admin", false, "create the first administrator interactively and exit")
	flag.Parse()

	cfg, err := config.Load("config.yaml")
	if err != nil {
		log.Fatal("config:", err)
	}
	if *createAdminFlag {
		if err := createAdmin(context.Background(), cfg, os.Stdin, os.Stdout); err != nil {
			log.Fatal("bootstrap:", err)
		}
		return
	}
	if err := server.Run(cfg); err != nil {
		log.Fatal("server:", err)
	}
}
