package config

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata"
)

const AppDirName = "GiveMeMoney"

type Mode string

const (
	ModeServer  Mode = "server"
	ModeDesktop Mode = "desktop"
)

type Config struct {
	Mode                Mode
	DataDir             string
	DBPath              string
	WebviewUserDataPath string
	ServerAddr          string
	AllowedOrigins      []string
	IsDev               bool
}

// Load builds runtime configuration for server or desktop mode.
func Load(mode Mode) (Config, error) {
	dataDir := strings.TrimSpace(os.Getenv("APP_DATA_DIR"))
	if dataDir == "" {
		if mode == ModeDesktop {
			base, err := os.UserConfigDir()
			if err != nil {
				return Config{}, err
			}
			dataDir = filepath.Join(base, AppDirName)
		} else {
			dataDir = filepath.Join(".", "data")
		}
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return Config{}, err
	}

	cfg := Config{
		Mode:    mode,
		DataDir: dataDir,
		DBPath:  filepath.Join(dataDir, "screener.db"),
	}

	if mode == ModeDesktop {
		cfg.ServerAddr = "127.0.0.1:0"
		cfg.WebviewUserDataPath = filepath.Join(dataDir, "webview2")
		if err := os.MkdirAll(cfg.WebviewUserDataPath, 0o755); err != nil {
			return Config{}, err
		}
		cfg.AllowedOrigins = []string{
			"http://wails.localhost",
			"wails://wails",
		}
	} else {
		addr := strings.TrimSpace(os.Getenv("SERVER_ADDR"))
		if addr == "" {
			addr = "127.0.0.1:8000"
		}
		cfg.ServerAddr = addr
	}

	return cfg, nil
}

// NewHTTPTransport returns an explicit Transport so proxy and IPv4 policies are never accidental.
func NewHTTPTransport(useProxy bool, forceIPv4 bool) *http.Transport {
	tr := &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
	}
	if useProxy {
		tr.Proxy = http.ProxyFromEnvironment
	} else {
		tr.Proxy = nil
	}
	if forceIPv4 {
		dialer := &net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}
		tr.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp4", addr)
		}
	}
	return tr
}
