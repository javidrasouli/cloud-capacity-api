package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/javidrasouli/cloud-capacity-api/internal/bootstrap"
	"github.com/javidrasouli/cloud-capacity-api/internal/config"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return bootstrap.Run(ctx, cfg)
}
