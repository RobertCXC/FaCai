package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/RobertCXC/FaCai/src"
	"github.com/RobertCXC/FaCai/src/internal/api"
	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/longbridge"
	"github.com/RobertCXC/FaCai/src/internal/market"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(config.ModeServer)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	database, err := db.Open(ctx, cfg.DBPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer func() {
		if err := database.Close(); err != nil {
			log.Printf("close db: %v", err)
		}
	}()

	distFS, err := src.FrontendDist()
	if err != nil {
		log.Fatalf("load embedded frontend: %v", err)
	}

	lbClient := longbridge.NewClient(cfg.DataDir)
	defer func() {
		if err := lbClient.Close(); err != nil {
			log.Printf("close longbridge: %v", err)
		}
	}()

	mkt := market.NewClient(market.ClientOptions{
		USFallback: lbClient,
	})
	handler := api.NewHandler(api.Options{
		Mode:       config.ModeServer,
		RootCtx:    ctx,
		DB:         database,
		Market:     mkt,
		Longbridge: lbClient,
		StaticFS:   distFS,
	})

	srv := &http.Server{
		Addr:              cfg.ServerAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("GiveMeMoney Web server listening on http://%s (data: %s)", cfg.ServerAddr, cfg.DataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down...")
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		log.Printf("http shutdown: %v", err)
	}
}
