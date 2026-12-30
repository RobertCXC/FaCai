package config

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadServerAndDesktopConfigs(t *testing.T) {
	// Server mode defaults under isolated temp working directory.
	workDir := t.TempDir()
	t.Chdir(workDir)
	t.Setenv("APP_DATA_DIR", "")
	t.Setenv("SERVER_ADDR", "")

	srvCfg, err := Load(ModeServer)
	if err != nil {
		t.Fatalf("Load(ModeServer) failed: %v", err)
	}
	wantDefaultDir := filepath.Join(".", "data")
	if srvCfg.DataDir != wantDefaultDir {
		t.Fatalf("DataDir = %q, want %q", srvCfg.DataDir, wantDefaultDir)
	}
	if srvCfg.DBPath != filepath.Join(wantDefaultDir, "screener.db") {
		t.Fatalf("DBPath = %q, want %q", srvCfg.DBPath, filepath.Join(wantDefaultDir, "screener.db"))
	}
	if srvCfg.ServerAddr != "127.0.0.1:8000" {
		t.Fatalf("ServerAddr = %q, want 127.0.0.1:8000", srvCfg.ServerAddr)
	}
	if srvCfg.WebviewUserDataPath != "" || len(srvCfg.AllowedOrigins) != 0 {
		t.Fatalf("unexpected desktop fields in server config: %+v", srvCfg)
	}
	if info, statErr := os.Stat(filepath.Join(workDir, "data")); statErr != nil || !info.IsDir() {
		t.Fatalf("expected ./data directory created, err=%v", statErr)
	}

	// Custom APP_DATA_DIR and SERVER_ADDR override defaults in server mode.
	customDataDir := filepath.Join(t.TempDir(), "custom-server-data")
	t.Setenv("APP_DATA_DIR", "  "+customDataDir+"  ")
	t.Setenv("SERVER_ADDR", "0.0.0.0:9090")

	customSrv, err := Load(ModeServer)
	if err != nil {
		t.Fatalf("Load(ModeServer custom) failed: %v", err)
	}
	if customSrv.DataDir != customDataDir || customSrv.DBPath != filepath.Join(customDataDir, "screener.db") {
		t.Fatalf("custom APP_DATA_DIR ignored: %+v", customSrv)
	}
	if customSrv.ServerAddr != "0.0.0.0:9090" {
		t.Fatalf("custom SERVER_ADDR ignored: %q", customSrv.ServerAddr)
	}

	// Desktop mode with APP_DATA_DIR creates webview2 dir, binds 127.0.0.1:0, and restricts origins.
	desktopDataDir := filepath.Join(t.TempDir(), "desktop-data")
	t.Setenv("APP_DATA_DIR", desktopDataDir)
	t.Setenv("SERVER_ADDR", "0.0.0.0:9999") // Must be ignored in desktop mode.

	deskCfg, err := Load(ModeDesktop)
	if err != nil {
		t.Fatalf("Load(ModeDesktop) failed: %v", err)
	}
	if deskCfg.ServerAddr != "127.0.0.1:0" {
		t.Fatalf("desktop ServerAddr = %q, want 127.0.0.1:0", deskCfg.ServerAddr)
	}
	wantWebview := filepath.Join(desktopDataDir, "webview2")
	if deskCfg.WebviewUserDataPath != wantWebview {
		t.Fatalf("WebviewUserDataPath = %q, want %q", deskCfg.WebviewUserDataPath, wantWebview)
	}
	if info, statErr := os.Stat(wantWebview); statErr != nil || !info.IsDir() {
		t.Fatalf("expected webview2 dir created, err=%v", statErr)
	}
	wantOrigins := []string{"http://wails.localhost", "wails://wails"}
	if !reflect.DeepEqual(deskCfg.AllowedOrigins, wantOrigins) {
		t.Fatalf("AllowedOrigins = %v, want %v", deskCfg.AllowedOrigins, wantOrigins)
	}

	// Desktop mode without APP_DATA_DIR resolves under UserConfigDir/GiveMeMoney.
	if baseCfgDir, cfgErr := os.UserConfigDir(); cfgErr == nil {
		fakeBase := t.TempDir()
		t.Setenv("APP_DATA_DIR", "")
		// Override platform config base env vars when supported so we don't write to real UserConfigDir.
		t.Setenv("AppData", fakeBase)
		t.Setenv("XDG_CONFIG_HOME", fakeBase)
		t.Setenv("HOME", fakeBase)

		defaultDesk, err := Load(ModeDesktop)
		if err != nil {
			t.Fatalf("Load(ModeDesktop default) failed: %v", err)
		}
		if filepath.Base(defaultDesk.DataDir) != AppDirName {
			t.Fatalf("expected desktop DataDir basename %q, got %q (base=%q)", AppDirName, defaultDesk.DataDir, baseCfgDir)
		}
	}
}

func TestNewHTTPTransportProxyAndIPv4Policies(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:18080")
	t.Setenv("http_proxy", "http://127.0.0.1:18080")

	directIPv4 := NewHTTPTransport(false, true)
	if directIPv4.Proxy != nil {
		t.Fatal("expected Proxy=nil when useProxy=false")
	}
	if directIPv4.DialContext == nil {
		t.Fatal("expected DialContext set when forceIPv4=true")
	}

	// Verify forceIPv4 DialContext connects to IPv4 loopback.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp4: %v", err)
	}
	defer func() { _ = ln.Close() }()

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			_ = conn.Close()
		}
	}()
	conn, err := directIPv4.DialContext(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("DialContext(tcp4) failed: %v", err)
	}
	_ = conn.Close()
	<-done

	proxied := NewHTTPTransport(true, false)
	if proxied.Proxy == nil {
		t.Fatal("expected Proxy!=nil when useProxy=true")
	}
	if proxied.DialContext != nil {
		t.Fatal("expected DialContext=nil when forceIPv4=false")
	}
	req := &http.Request{URL: &url.URL{Scheme: "http", Host: "example.com"}}
	proxyURL, err := proxied.Proxy(req)
	if err != nil || proxyURL == nil || proxyURL.Host != "127.0.0.1:18080" {
		t.Fatalf("expected HTTP_PROXY respected, got url=%v err=%v", proxyURL, err)
	}
}
