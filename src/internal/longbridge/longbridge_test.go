package longbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/RobertCXC/FaCai/src/internal/market"
	lbhttp "github.com/longbridge/openapi-go/http"
	"github.com/longbridge/openapi-go/oauth"
)

type fakeWatchlistAPI struct {
	groups       []WatchlistGroup
	watchedErr   error
	createErrFn  func(name string, securities []string) (int64, error)
	updateErrFn  func(id int64, name string, securities []string) error
	historyErr   error
	historyBars  []market.Bar
	nextID       int64
	createCalls  [][]string
	updateCalls  [][]string
	historyCalls []string
}

func (f *fakeWatchlistAPI) WatchedGroups(_ context.Context) ([]WatchlistGroup, error) {
	if f.watchedErr != nil {
		return nil, f.watchedErr
	}
	out := make([]WatchlistGroup, len(f.groups))
	for i, g := range f.groups {
		secs := make([]string, len(g.Securities))
		copy(secs, g.Securities)
		out[i] = WatchlistGroup{ID: g.ID, Name: g.Name, Securities: secs}
	}
	return out, nil
}

func (f *fakeWatchlistAPI) CreateWatchlistGroup(_ context.Context, name string, securities []string) (int64, error) {
	cp := append([]string{}, securities...)
	f.createCalls = append(f.createCalls, cp)
	if f.createErrFn != nil {
		id, err := f.createErrFn(name, cp)
		if err != nil {
			return 0, err
		}
		f.groups = append(f.groups, WatchlistGroup{ID: id, Name: name, Securities: cp})
		return id, nil
	}
	f.nextID++
	id := f.nextID
	f.groups = append(f.groups, WatchlistGroup{ID: id, Name: name, Securities: cp})
	return id, nil
}

func (f *fakeWatchlistAPI) UpdateWatchlistGroup(_ context.Context, id int64, name string, securities []string) error {
	cp := append([]string{}, securities...)
	f.updateCalls = append(f.updateCalls, cp)
	if f.updateErrFn != nil {
		if err := f.updateErrFn(id, name, cp); err != nil {
			return err
		}
	}
	for i := range f.groups {
		if f.groups[i].ID == id {
			f.groups[i].Name = name
			f.groups[i].Securities = cp
			return nil
		}
	}
	return &lbhttp.ApiError{HttpStatus: 200, Code: lbhttp.CodeRecordNotFound, Message: "group not found"}
}

func (f *fakeWatchlistAPI) HistoryCandlesticksByDate(_ context.Context, symbol, _ string) ([]market.Bar, error) {
	f.historyCalls = append(f.historyCalls, symbol)
	if f.historyErr != nil {
		return nil, f.historyErr
	}
	return f.historyBars, nil
}

func clearLongbridgeEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"LONGBRIDGE_APP_KEY",
		"LONGBRIDGE_APP_SECRET",
		"LONGBRIDGE_ACCESS_TOKEN",
		"LONGBRIDGE_OAUTH_CLIENT_ID",
		"LONGBRIDGE_HTTP_URL",
		"LONGBRIDGE_REGION",
		"LONGPORT_REGION",
	} {
		t.Setenv(k, "")
	}
}

func TestLoadCredentialsAndStatusRedaction(t *testing.T) {
	clearLongbridgeEnv(t)

	cwdDir := t.TempDir()
	dataDir := t.TempDir()
	t.Chdir(cwdDir)

	// Write decoy cwd/.env; LoadCredentials must ignore it completely.
	cwdEnv := strings.Join([]string{
		"LONGBRIDGE_APP_KEY=cwd_decoy_key",
		"LONGBRIDGE_APP_SECRET=cwd_decoy_secret",
		"LONGBRIDGE_ACCESS_TOKEN=cwd_decoy_token",
	}, "\n")
	if err := os.WriteFile(filepath.Join(cwdDir, ".env"), []byte(cwdEnv), 0o600); err != nil {
		t.Fatalf("write cwd .env: %v", err)
	}

	creds := LoadCredentials(dataDir)
	if creds.AuthMode != AuthModeNone || creds.HasDotEnv || creds.AppKey != "" || creds.AppSecret != "" || creds.AccessToken != "" {
		t.Fatalf("expected cwd/.env to be ignored, got %+v", creds)
	}
	st := creds.Status()
	if !st.SDKInstalled || st.Configured || st.AuthMode != AuthModeNone || st.HasDotEnv {
		t.Fatalf("unexpected unconfigured status: %+v", st)
	}

	// Write explicit dataDir/.env with comments, blanks, quotes, and CN region.
	dataEnv := strings.Join([]string{
		"\xef\xbb\xbf# comment line",
		"",
		"LONGBRIDGE_APP_KEY=\"mock_key_from_file\"",
		"export LONGBRIDGE_APP_SECRET='mock_secret_from_file'",
		"LONGBRIDGE_ACCESS_TOKEN=mock_token_from_file",
		"LONGBRIDGE_REGION=cn",
	}, "\n")
	if err := os.WriteFile(filepath.Join(dataDir, ".env"), []byte(dataEnv), 0o600); err != nil {
		t.Fatalf("write dataDir .env: %v", err)
	}

	creds = LoadCredentials(dataDir)
	if creds.AuthMode != AuthModeAPIKey || !creds.HasDotEnv || !creds.UseCNDirect || creds.HttpURL != DefaultCNHTTPURL {
		t.Fatalf("unexpected loaded credentials: auth=%q hasDotEnv=%v cn=%v url=%q",
			creds.AuthMode, creds.HasDotEnv, creds.UseCNDirect, creds.HttpURL)
	}
	if creds.AppKey != "mock_key_from_file" || creds.AppSecret != "mock_secret_from_file" || creds.AccessToken != "mock_token_from_file" {
		t.Fatalf("quotes/BOM/export parsing failed")
	}

	// Process env overrides dataDir/.env (override=False).
	t.Setenv("LONGBRIDGE_APP_KEY", "mock_key_from_env")
	t.Setenv("LONGBRIDGE_HTTP_URL", "https://custom.longbridge.cn")
	creds = LoadCredentials(dataDir)
	if creds.AppKey != "mock_key_from_env" || creds.AppSecret != "mock_secret_from_file" || creds.HttpURL != "https://custom.longbridge.cn" {
		t.Fatalf("env override precedence failed")
	}

	// Status() and String() must never expose secret material.
	statusBytes, err := json.Marshal(creds.Status())
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	combined := string(statusBytes) + " " + creds.String() + " " + fmt.Sprintf("%+v", creds)
	for _, secret := range []string{"mock_key_from_env", "mock_secret_from_file", "mock_token_from_file"} {
		if strings.Contains(combined, secret) {
			t.Fatalf("secret leaked in status/string output")
		}
	}

	// OAuth mode when only client ID is set.
	clearLongbridgeEnv(t)
	emptyDataDir := t.TempDir()
	t.Setenv("LONGBRIDGE_OAUTH_CLIENT_ID", "mock_oauth_client_id")
	oauthCreds := LoadCredentials(emptyDataDir)
	if oauthCreds.AuthMode != AuthModeOAuth || !oauthCreds.Status().Configured {
		t.Fatalf("expected oauth mode, got %+v", oauthCreds.Status())
	}
	if strings.Contains(oauthCreds.String(), "mock_oauth_client_id") {
		t.Fatalf("oauth client id leaked in String()")
	}

	// LONGPORT_REGION=cn fallback aligns with .env.example.
	clearLongbridgeEnv(t)
	t.Setenv("LONGPORT_REGION", "cn")
	cnFallbackCreds := LoadCredentials(emptyDataDir)
	if !cnFallbackCreds.UseCNDirect || cnFallbackCreds.HttpURL != DefaultCNHTTPURL {
		t.Fatalf("expected LONGPORT_REGION=cn to enable CN direct, got %+v", cnFallbackCreds)
	}
	t.Setenv("LONGBRIDGE_REGION", "global")
	overrideCreds := LoadCredentials(emptyDataDir)
	if overrideCreds.UseCNDirect || overrideCreds.HttpURL != "" {
		t.Fatalf("expected LONGBRIDGE_REGION to take precedence over LONGPORT_REGION, got %+v", overrideCreds)
	}
}

type syntheticNetErr struct{ msg string }

func (e syntheticNetErr) Error() string   { return e.msg }
func (e syntheticNetErr) Timeout() bool   { return false }
func (e syntheticNetErr) Temporary() bool { return true }

func TestErrorClassificationAndChineseFormatting(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"HTTP 401", &lbhttp.ApiError{HttpStatus: 401, Message: "unauthorized"}, true},
		{"HTTP 403", &lbhttp.ApiError{HttpStatus: 403, Message: "forbidden"}, true},
		{"HTTP 429", &lbhttp.ApiError{HttpStatus: 429, Message: "slow down"}, true},
		{"Code 459101", &lbhttp.ApiError{HttpStatus: 200, Code: lbhttp.CodeGatewayRateLimited, Message: "gateway busy"}, true},
		{"oauth.ErrNoToken", oauth.ErrNoToken, true},
		{"oauth.ErrTokenCleared", oauth.ErrTokenCleared, true},
		{"oauth.RevokeError", &oauth.RevokeError{StatusCode: 400, Code: "invalid_token", Description: "bad"}, true},
		{"RegionRestrictedError", &lbhttp.RegionRestrictedError{Path: "/v1/x", Required: "AP", Current: "US"}, true},
		{"HongKongRestrictedError", &lbhttp.HongKongRestrictedError{Path: "/v1/signals", AccountChannel: "lb_hk"}, true},
		{"DeadlineExceeded", context.DeadlineExceeded, true},
		{"Canceled", context.Canceled, true},
		{"net.Error", syntheticNetErr{msg: "broken pipe"}, true},
		{"keyword rate limit", errors.New("server returned rate limit"), true},
		{"keyword expired", errors.New("session expired"), true},
		{"keyword timeout", errors.New("request timed out"), true},
		{"non-fatal 301600", &lbhttp.ApiError{HttpStatus: 200, Code: 301600, Message: "invalid symbol"}, false},
		{"non-fatal CodeInvalidArgument", &lbhttp.ApiError{HttpStatus: 0, Code: lbhttp.CodeInvalidArgument, Message: "empty id"}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsFatalError(tc.err); got != tc.want {
				t.Fatalf("IsFatalError(%v) = %v, want %v", tc.err, got, tc.want)
			}
			if tc.err != nil {
				msg := FormatChineseError(tc.err)
				if !strings.HasPrefix(msg, "[长桥 API 错误]") {
					t.Fatalf("expected Chinese prefix, got %q", msg)
				}
			}
		})
	}
	var _ net.Error = syntheticNetErr{}
}

func TestNormalizeLongbridgeSymbol(t *testing.T) {
	tests := map[string]string{
		"AAPL":        "AAPL.US",
		"nvda.us":     "NVDA.US",
		"BRK-B":       "BRK.B.US",
		"BRK.B.US":    "BRK.B.US",
		"NASDAQ:msft": "MSFT.US",
	}
	for raw, want := range tests {
		got, err := NormalizeLongbridgeSymbol(raw)
		if err != nil || got != want {
			t.Fatalf("NormalizeLongbridgeSymbol(%q) = (%q, %v), want (%q, nil)", raw, got, err, want)
		}
	}
	for _, bad := range []string{"", "000001.SZ", "700.HK", "BAD!"} {
		if _, err := NormalizeLongbridgeSymbol(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestSyncRows(t *testing.T) {
	ctx := context.Background()
	rows := []map[string]any{
		{"symbol": "AAPL"},
		{"longbridge_symbol": "BRK-B"},
		{"symbol": "aapl.us"}, // duplicate
		{"symbol": "MSFT"},
		{"symbol": ""}, // empty
	}

	t.Run("rejects non-us market", func(t *testing.T) {
		c := NewClient(t.TempDir(), WithWatchlistAPI(&fakeWatchlistAPI{}))
		if _, err := c.SyncRows(ctx, "ashare", rows, "Livermore", 0, true); err == nil || !strings.Contains(err.Error(), "仅支持美股同步至长桥自选") {
			t.Fatalf("expected US-only rejection, got %v", err)
		}
	})

	t.Run("dry-run dedup and topN without remote calls", func(t *testing.T) {
		api := &fakeWatchlistAPI{watchedErr: errors.New("should not be called")}
		c := NewClient(t.TempDir(), WithWatchlistAPI(api))
		res, err := c.SyncRows(ctx, "us", rows, "Livermore", 2, true)
		if err != nil {
			t.Fatalf("SyncRows dry-run error: %v", err)
		}
		want := []string{"AAPL.US", "BRK.B.US"}
		if !res.DryRun || res.Action != "preview" || res.PreviousCount != nil || res.Count != 2 || !reflect.DeepEqual(res.Symbols, want) {
			t.Fatalf("unexpected dry-run result: %+v", res)
		}
	})

	t.Run("real create when group missing", func(t *testing.T) {
		api := &fakeWatchlistAPI{nextID: 10}
		c := NewClient(t.TempDir(), WithWatchlistAPI(api))
		res, err := c.SyncRows(ctx, "us", rows, "Livermore", 0, false)
		if err != nil {
			t.Fatalf("SyncRows create error: %v", err)
		}
		want := []string{"AAPL.US", "BRK.B.US", "MSFT.US"}
		if res.Action != "created" || res.PreviousCount == nil || *res.PreviousCount != 0 || !reflect.DeepEqual(res.Symbols, want) {
			t.Fatalf("unexpected create result: %+v", res)
		}
		if len(api.createCalls) != 1 || !reflect.DeepEqual(api.createCalls[0], want) {
			t.Fatalf("unexpected createCalls: %+v", api.createCalls)
		}
	})

	t.Run("real replace when group exists", func(t *testing.T) {
		api := &fakeWatchlistAPI{
			groups: []WatchlistGroup{{ID: 7, Name: "Livermore", Securities: []string{"OLD1.US", "OLD2.US"}}},
		}
		c := NewClient(t.TempDir(), WithWatchlistAPI(api))
		res, err := c.SyncRows(ctx, "us", rows, "Livermore", 2, false)
		if err != nil {
			t.Fatalf("SyncRows replace error: %v", err)
		}
		want := []string{"AAPL.US", "BRK.B.US"}
		if res.Action != "replaced" || res.PreviousCount == nil || *res.PreviousCount != 2 || !reflect.DeepEqual(res.Symbols, want) {
			t.Fatalf("unexpected replace result: %+v", res)
		}
		if len(api.updateCalls) != 1 || !reflect.DeepEqual(api.updateCalls[0], want) {
			t.Fatalf("unexpected updateCalls: %+v", api.updateCalls)
		}
	})
}

func TestPushThemeToDynamicReview(t *testing.T) {
	ctx := context.Background()

	t.Run("rejects non-us", func(t *testing.T) {
		c := NewClient(t.TempDir(), WithWatchlistAPI(&fakeWatchlistAPI{}))
		if _, err := c.PushThemeToDynamicReview(ctx, "ashare", "AI", []string{"NVDA"}); err == nil {
			t.Fatalf("expected error for non-us market")
		}
	})

	t.Run("batch success", func(t *testing.T) {
		api := &fakeWatchlistAPI{
			groups: []WatchlistGroup{{ID: 99, Name: DynamicReviewGroupName, Securities: []string{"OLD.US"}}},
		}
		c := NewClient(t.TempDir(), WithWatchlistAPI(api))
		res, err := c.PushThemeToDynamicReview(ctx, "us", "AI", []string{"NVDA", "BRK-B", "nvda.us"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.GroupName != DynamicReviewGroupName || res.Action != "replaced" || res.SuccessCount != 2 || res.FailedCount != 0 || res.PreviousCount != 1 {
			t.Fatalf("unexpected response: %+v", res)
		}
		if res.FailedSymbols == nil || len(res.FailedSymbols) != 0 {
			t.Fatalf("expected non-nil empty FailedSymbols, got %#v", res.FailedSymbols)
		}
	})

	t.Run("non-fatal batch falls back to per-symbol with partial failures", func(t *testing.T) {
		api := &fakeWatchlistAPI{
			groups: []WatchlistGroup{{ID: 5, Name: DynamicReviewGroupName, Securities: []string{"OLD.US"}}},
		}
		api.updateErrFn = func(_ int64, _ string, securities []string) error {
			for _, s := range securities {
				if s == "BAD.US" {
					return &lbhttp.ApiError{HttpStatus: 200, Code: 301600, Message: "invalid symbol"}
				}
			}
			return nil
		}
		c := NewClient(t.TempDir(), WithWatchlistAPI(api))
		res, err := c.PushThemeToDynamicReview(ctx, "us", "AI", []string{"NVDA", "BAD", "MSFT"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Action != "partial" || res.SuccessCount != 2 || res.FailedCount != 1 {
			t.Fatalf("unexpected partial response: %+v", res)
		}
		if !reflect.DeepEqual(res.SucceededSymbols, []string{"NVDA.US", "MSFT.US"}) {
			t.Fatalf("unexpected succeeded symbols: %+v", res.SucceededSymbols)
		}
		if res.FailedSymbols[0].Symbol != "BAD.US" || res.FailedSymbols[0].Reason != "invalid symbol" {
			t.Fatalf("unexpected failed symbols: %+v", res.FailedSymbols)
		}
	})

	t.Run("fatal batch error aborts immediately without per-symbol fallback", func(t *testing.T) {
		api := &fakeWatchlistAPI{
			groups: []WatchlistGroup{{ID: 5, Name: DynamicReviewGroupName, Securities: []string{"OLD.US"}}},
		}
		api.updateErrFn = func(_ int64, _ string, _ []string) error {
			return &lbhttp.ApiError{HttpStatus: 401, Message: "unauthorized"}
		}
		c := NewClient(t.TempDir(), WithWatchlistAPI(api))
		_, err := c.PushThemeToDynamicReview(ctx, "us", "AI", []string{"NVDA", "MSFT"})
		if err == nil || !IsFatalError(err) {
			t.Fatalf("expected fatal error, got %v", err)
		}
		if len(api.updateCalls) != 1 {
			t.Fatalf("expected single batch attempt with no fallback, got %d calls", len(api.updateCalls))
		}
	})

	t.Run("fatal error mid-fallback aborts immediately", func(t *testing.T) {
		api := &fakeWatchlistAPI{
			groups: []WatchlistGroup{{ID: 5, Name: DynamicReviewGroupName, Securities: []string{"OLD.US"}}},
		}
		updateCount := 0
		api.updateErrFn = func(_ int64, _ string, securities []string) error {
			updateCount++
			if updateCount == 1 {
				// Batch write non-fatal failure triggers fallback.
				return &lbhttp.ApiError{HttpStatus: 200, Code: 301600, Message: "bad symbol in batch"}
			}
			if len(securities) == 2 && securities[1] == "MSFT.US" {
				return &lbhttp.ApiError{HttpStatus: 429, Code: lbhttp.CodeGatewayRateLimited, Message: "rate limited"}
			}
			return nil
		}
		c := NewClient(t.TempDir(), WithWatchlistAPI(api))
		_, err := c.PushThemeToDynamicReview(ctx, "us", "AI", []string{"NVDA", "MSFT", "TSLA"})
		if err == nil || !IsFatalError(err) {
			t.Fatalf("expected fatal error during fallback, got %v", err)
		}
		// Call 1: batch; Call 2: clear; Call 3: NVDA; Call 4: NVDA+MSFT (429 abort before TSLA).
		if len(api.updateCalls) != 4 {
			t.Fatalf("expected abort after 4th call before TSLA, got %d calls: %+v", len(api.updateCalls), api.updateCalls)
		}
	})

	t.Run("large list uses bisect fallback with fewer calls", func(t *testing.T) {
		api := &fakeWatchlistAPI{
			groups: []WatchlistGroup{{ID: 5, Name: DynamicReviewGroupName, Securities: []string{"OLD.US"}}},
		}
		api.updateErrFn = func(_ int64, _ string, securities []string) error {
			for _, s := range securities {
				if s == "BAD.US" {
					return &lbhttp.ApiError{HttpStatus: 200, Code: 301600, Message: "invalid symbol"}
				}
			}
			return nil
		}
		c := NewClient(t.TempDir(), WithWatchlistAPI(api))
		symbols := []string{"S1", "S2", "S3", "S4", "S5", "S6", "S7", "S8", "S9", "BAD", "S11", "S12"}
		res, err := c.PushThemeToDynamicReview(ctx, "us", "AI", symbols)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Action != "partial" || res.SuccessCount != 11 || res.FailedCount != 1 {
			t.Fatalf("unexpected bisect result: %+v", res)
		}
		if res.FailedSymbols[0].Symbol != "BAD.US" {
			t.Fatalf("expected BAD.US failed, got %+v", res.FailedSymbols)
		}
		// 12 symbols with 1 bad item should take far fewer than 12 update calls via bisect.
		if len(api.updateCalls) >= 10 {
			t.Fatalf("expected bisect fallback < 10 update calls, got %d", len(api.updateCalls))
		}
	})
}

func TestFetchUSHistory(t *testing.T) {
	ctx := context.Background()
	wantBars := []market.Bar{{Date: "2026-12-24", Open: 400, High: 405, Low: 399, Close: 404, Volume: 1000}}
	api := &fakeWatchlistAPI{historyBars: wantBars}
	c := NewClient(t.TempDir(), WithWatchlistAPI(api))

	bars, err := c.FetchUSHistory(ctx, "BRK-B", "18mo")
	if err != nil {
		t.Fatalf("FetchUSHistory error: %v", err)
	}
	if !reflect.DeepEqual(bars, wantBars) {
		t.Fatalf("unexpected bars: %+v", bars)
	}
	if len(api.historyCalls) != 1 || api.historyCalls[0] != "BRK.B.US" {
		t.Fatalf("expected normalized symbol BRK.B.US, got %+v", api.historyCalls)
	}

	api.historyErr = &lbhttp.ApiError{HttpStatus: 401, Message: "unauthorized"}
	if _, err := c.FetchUSHistory(ctx, "AAPL", "1y"); err == nil || !IsFatalError(err) {
		t.Fatalf("expected propagated fatal error, got %v", err)
	}
}
