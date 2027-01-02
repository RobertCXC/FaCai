package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/RobertCXC/FaCai/src"
	"github.com/RobertCXC/FaCai/src/internal/api"
	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/longbridge"
	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

func parseCLIMode(args []string, stderr io.Writer) (string, error) {
	fs := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	runAShare := fs.Bool("a", false, "一键执行 A 股全策略选股，输出 BatchOutput JSON 到 stdout（不启动 Web 服务，不写数据库）")
	runUS := fs.Bool("u", false, "一键执行美股全策略选股，输出 BatchOutput JSON 到 stdout（不启动 Web 服务，不写数据库）")

	if err := fs.Parse(args); err != nil {
		return "", err
	}
	if *runAShare && *runUS {
		return "", errors.New("参数 -a 与 -u 不能同时使用")
	}
	if *runAShare {
		if fs.NArg() > 0 {
			return "", fmt.Errorf("不支持的额外参数: %s", strings.Join(fs.Args(), " "))
		}
		return screener.MarketAShare, nil
	}
	if *runUS {
		if fs.NArg() > 0 {
			return "", fmt.Errorf("不支持的额外参数: %s", strings.Join(fs.Args(), " "))
		}
		return screener.MarketUS, nil
	}
	return "", nil
}

func resolveReadOnlyDataDir() string {
	if dir := strings.TrimSpace(os.Getenv("APP_DATA_DIR")); dir != "" {
		return dir
	}
	return filepath.Join(".", "data")
}

func runCLI(ctx context.Context, mktName string, provider screener.MarketProvider, stdout, stderr io.Writer) error {
	infos := screener.ListStrategies(mktName)
	stratIDs := make([]string, 0, len(infos))
	for _, info := range infos {
		stratIDs = append(stratIDs, info.ID)
	}
	if len(stratIDs) == 0 {
		return fmt.Errorf("市场 %s 没有可用的已注册策略", mktName)
	}

	emit := func(_ string, _ float64, _, _, _ int, logLine string, _ map[string]int) {
		if stderr != nil && strings.TrimSpace(logLine) != "" {
			_, _ = fmt.Fprintln(stderr, logLine)
		}
	}

	var (
		out *screener.BatchOutput
		err error
	)
	switch mktName {
	case screener.MarketAShare:
		params := screener.DefaultAShareParams()
		params.Strategy = stratIDs[0]
		out, err = screener.RunAShareBatch(ctx, provider, stratIDs, params, emit)
	case screener.MarketUS:
		params := screener.DefaultUSParams()
		params.Strategy = stratIDs[0]
		out, err = screener.RunUSBatch(ctx, provider, stratIDs, params, emit)
	default:
		return fmt.Errorf("不支持的市场类型：%s", mktName)
	}
	if err != nil {
		return err
	}

	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(out)
}

func main() {
	if code := runMain(); code != 0 {
		os.Exit(code)
	}
}

func runMain() int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cliMarket, err := parseCLIMode(os.Args[1:], os.Stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		_, _ = fmt.Fprintln(os.Stderr, err)
		return 1
	}

	if cliMarket != "" {
		lbClient := longbridge.NewClient(resolveReadOnlyDataDir())
		mkt := market.NewClient(market.ClientOptions{
			USFallback: lbClient,
		})
		runErr := runCLI(ctx, cliMarket, api.NewMarketProvider(mkt), os.Stdout, os.Stderr)
		if closeErr := lbClient.Close(); closeErr != nil {
			_, _ = fmt.Fprintf(os.Stderr, "close longbridge failed: %v\n", closeErr)
		}
		if runErr != nil {
			_, _ = fmt.Fprintln(os.Stderr, runErr)
			return 1
		}
		return 0
	}

	cfg, err := config.Load(config.ModeServer)
	if err != nil {
		slog.Error("load config failed", "err", err)
		return 1
	}

	database, err := db.Open(ctx, cfg.DBPath)
	if err != nil {
		slog.Error("open db failed", "path", cfg.DBPath, "err", err)
		return 1
	}
	defer func() {
		if err := database.Close(); err != nil {
			slog.Warn("close db failed", "err", err)
		}
	}()

	distFS, err := src.FrontendDist()
	if err != nil {
		slog.Error("load embedded frontend failed", "err", err)
		return 1
	}

	lbClient := longbridge.NewClient(cfg.DataDir)
	defer func() {
		if err := lbClient.Close(); err != nil {
			slog.Warn("close longbridge failed", "err", err)
		}
	}()

	mkt := market.NewClient(market.ClientOptions{
		USFallback:       lbClient,
		ConceptsStore:    database,
		AShareDailyStore: database,
		StockLookupStore: database,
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

	errCh := make(chan error, 1)
	go func() {
		slog.Info("GiveMeMoney Web server listening", "url", "http://"+cfg.ServerAddr, "data_dir", cfg.DataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		slog.Error("http server exited unexpectedly", "err", err)
		stop()
		return 1
	case <-ctx.Done():
		slog.Info("shutting down...")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			slog.Warn("http shutdown failed", "err", err)
		}
		return 0
	}
}
