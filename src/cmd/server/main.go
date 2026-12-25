package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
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
		slog.Error("load config failed", "err", err)
		os.Exit(1)
	}

	database, err := db.Open(ctx, cfg.DBPath)
	if err != nil {
		slog.Error("open db failed", "path", cfg.DBPath, "err", err)
		os.Exit(1)
	}
	defer func() {
		if err := database.Close(); err != nil {
			slog.Warn("close db failed", "err", err)
		}
	}()

	distFS, err := src.FrontendDist()
	if err != nil {
		slog.Error("load embedded frontend failed", "err", err)
		os.Exit(1)
	}

	lbClient := longbridge.NewClient(cfg.DataDir)
	defer func() {
		if err := lbClient.Close(); err != nil {
			slog.Warn("close longbridge failed", "err", err)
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
		slog.Info("GiveMeMoney Web server listening", "url", "http://"+cfg.ServerAddr, "data_dir", cfg.DataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server exited unexpectedly", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	slog.Info("shutting down...")
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		slog.Warn("http shutdown failed", "err", err)
	}
}
