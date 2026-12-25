package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/longbridge"
)

type APIInfo struct {
	BaseURL string `json:"baseUrl"`
	Token   string `json:"token"`
}

// App exposes only thin native bridges to the frontend; business routes live in internal/api.
type App struct {
	mu         sync.RWMutex
	ctx        context.Context
	bgCancel   context.CancelFunc
	httpServer *http.Server
	database   *db.DB
	lbClient   *longbridge.Client
	apiInfo    APIInfo
}

func NewApp(apiInfo APIInfo, httpServer *http.Server, database *db.DB, lbClient *longbridge.Client, bgCancel context.CancelFunc) *App {
	return &App{
		apiInfo:    apiInfo,
		httpServer: httpServer,
		database:   database,
		lbClient:   lbClient,
		bgCancel:   bgCancel,
	}
}

func (a *App) startup(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()
}

// shutdown follows the required order: cancel background tasks -> stop HTTP -> close Longbridge -> close SQLite.
func (a *App) shutdown(_ context.Context) {
	if a.bgCancel != nil {
		a.bgCancel()
	}
	if a.httpServer != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = a.httpServer.Shutdown(shutCtx)
	}
	if a.lbClient != nil {
		_ = a.lbClient.Close()
	}
	if a.database != nil {
		_ = a.database.Close()
	}
}

// GetAPIInfo returns the loopback HTTP base URL and per-launch random token.
func (a *App) GetAPIInfo() APIInfo {
	return a.apiInfo
}

// OpenExternalURL opens only http/https links in the system default browser.
func (a *App) OpenExternalURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("unsupported external url")
	}
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		return fmt.Errorf("app not ready")
	}
	runtime.BrowserOpenURL(ctx, u.String())
	return nil
}

// SaveFileDialog lets the user save exported text (e.g. CSV with UTF-8 BOM) natively.
func (a *App) SaveFileDialog(defaultFilename string, content string) (string, error) {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		return "", fmt.Errorf("app not ready")
	}
	target, err := runtime.SaveFileDialog(ctx, runtime.SaveDialogOptions{
		DefaultFilename: defaultFilename,
	})
	if err != nil || target == "" {
		return "", err
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		return "", err
	}
	return target, nil
}
