// Cloud Capacity API sells cloud capacity.
//
// A reservation is one customer, one product, and a quantity. Commit reserves a
// wallet charge before the database transaction, then a worker delivers the
// settle or release outcome. Provisioning is asynchronous.
//
// @title Cloud Capacity API
// @version 1.0
// @description HTTP API for reporting sellable capacity and for reserving, committing, cancelling, and releasing it. Business errors default to Persian. Add lang=en for English. 409 is a capacity conflict. 422 is a contract, quota, sales-limit, or wallet refusal.
// @BasePath /
// @schemes http
//
// @tag.name health
// @tag.description Process liveness and readiness
// @tag.name allocations
// @tag.description Customer capacity and allocation lifecycle
// @tag.name admin
// @tag.description Catalog, contracts, and the hold sweep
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
