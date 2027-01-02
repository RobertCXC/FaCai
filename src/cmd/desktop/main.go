package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"github.com/RobertCXC/FaCai/src"
	"github.com/RobertCXC/FaCai/src/internal/api"
	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/longbridge"
	"github.com/RobertCXC/FaCai/src/internal/market"
)

func main() {
	bgCtx, bgCancel := context.WithCancel(context.Background())

	cfg, err := config.Load(config.ModeDesktop)
	if err != nil {
		bgCancel()
		slog.Error("load config failed", "err", err)
		os.Exit(1)
	}

	database, err := db.Open(bgCtx, cfg.DBPath)
	if err != nil {
		bgCancel()
		slog.Error("open db failed", "path", cfg.DBPath, "err", err)
		os.Exit(1)
	}

	token, err := api.GenerateToken()
	if err != nil {
		_ = database.Close()
		bgCancel()
		slog.Error("generate token failed", "err", err)
		os.Exit(1)
	}

	// Listen strictly on IPv4 loopback with an OS-assigned port (never ":0").
	ln, err := net.Listen("tcp4", cfg.ServerAddr)
	if err != nil {
		_ = database.Close()
		bgCancel()
		slog.Error("listen loopback failed", "addr", cfg.ServerAddr, "err", err)
		os.Exit(1)
	}
	apiInfo := APIInfo{
		BaseURL: "http://" + ln.Addr().String(),
		Token:   token,
	}

	// Allow dev-server origins only when explicitly running under `wails dev` / WAILS_DEV=1.
	allowDev := os.Getenv("WAILS_DEV") == "1" || os.Getenv("frontenddevserverurl") != ""

	lbClient := longbridge.NewClient(cfg.DataDir)
	mkt := market.NewClient(market.ClientOptions{
		USFallback:       lbClient,
		ConceptsStore:    database,
		AShareDailyStore: database,
		StockLookupStore: database,
	})
	handler := api.NewHandler(api.Options{
		Mode:           config.ModeDesktop,
		RootCtx:        bgCtx,
		DB:             database,
		Market:         mkt,
		Longbridge:     lbClient,
		Token:          token,
		AllowedOrigins: cfg.AllowedOrigins,
		AllowDevOrigin: allowDev,
	})
	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("loopback http server error", "err", err)
		}
	}()

	distFS, err := src.FrontendDist()
	if err != nil {
		_ = httpServer.Close()
		_ = lbClient.Close()
		_ = database.Close()
		bgCancel()
		slog.Error("load embedded frontend failed", "err", err)
		os.Exit(1)
	}

	app := NewApp(apiInfo, httpServer, database, lbClient, bgCancel)

	err = wails.Run(&options.App{
		Title:            "GiveMeMoney",
		Width:            1024,
		Height:           680,
		AssetServer:      &assetserver.Options{Assets: distFS},
		BackgroundColour: &options.RGBA{R: 15, G: 23, B: 42, A: 1},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []any{app},
		Windows: &windows.Options{
			WebviewUserDataPath: cfg.WebviewUserDataPath,
		},
	})
	if err != nil {
		app.shutdown(context.Background())
		slog.Error("wails run failed", "err", err)
		os.Exit(1)
	}
}
