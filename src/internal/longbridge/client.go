package longbridge

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/market"
	lbconfig "github.com/longbridge/openapi-go/config"
	"github.com/longbridge/openapi-go/oauth"
	"github.com/longbridge/openapi-go/quote"
	"github.com/shopspring/decimal"
)

const defaultHTTPTimeout = 20 * time.Second

var newYorkLoc = mustLoadNewYork()

func mustLoadNewYork() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("America/New_York", -5*3600)
	}
	return loc
}

// WatchlistGroup represents a Longbridge watchlist group and its constituent symbols.
type WatchlistGroup struct {
	ID         int64
	Name       string
	Securities []string
}

// WatchlistAPI abstracts Longbridge watchlist and daily candlestick operations
// so unit tests can run completely offline.
type WatchlistAPI interface {
	WatchedGroups(ctx context.Context) ([]WatchlistGroup, error)
	CreateWatchlistGroup(ctx context.Context, name string, securities []string) (int64, error)
	UpdateWatchlistGroup(ctx context.Context, id int64, name string, securities []string) error
	HistoryCandlesticksByDate(ctx context.Context, symbol, rng string) ([]market.Bar, error)
}

// Option customizes a Client.
type Option func(*Client)

// WithWatchlistAPI injects a custom WatchlistAPI (for offline unit tests).
func WithWatchlistAPI(api WatchlistAPI) Option {
	return func(c *Client) {
		c.api = api
		c.externalAPI = api != nil
	}
}

// WithCredentials overrides credentials loaded from dataDir/env.
func WithCredentials(creds Credentials) Option {
	return func(c *Client) {
		c.creds = creds
	}
}

// WithHTTPTimeout overrides the HTTP client timeout used for Longbridge API calls.
func WithHTTPTimeout(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.httpTimeout = d
		}
	}
}

// WithOAuthOpenURL registers the callback invoked with the browser authorization URL
// when OAuth 2.0 interactive authorization is required.
func WithOAuthOpenURL(fn func(string)) Option {
	return func(c *Client) {
		c.oauthOpenURL = fn
	}
}

// Client wraps Longbridge watchlist sync and US history candlestick fallback.
// It satisfies market.HistoryFallback.
type Client struct {
	creds        Credentials
	httpTimeout  time.Duration
	oauthOpenURL func(string)

	mu          sync.Mutex
	qctx        *quote.QuoteContext
	api         WatchlistAPI
	externalAPI bool
}

var _ market.HistoryFallback = (*Client)(nil)

// NewClient constructs a Client using credentials from explicit <dataDir>/.env
// and process env (unless overridden via WithCredentials). SDK connections are
// initialized lazily on first remote call.
func NewClient(dataDir string, opts ...Option) *Client {
	c := &Client{
		creds:       LoadCredentials(dataDir),
		httpTimeout: defaultHTTPTimeout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// Status returns the non-sensitive SDK and credential status.
func (c *Client) Status() StatusResponse {
	return c.creds.Status()
}

// Close shuts down the underlying Longbridge QuoteContext if one was opened.
func (c *Client) Close() error {
	c.mu.Lock()
	qctx := c.qctx
	c.qctx = nil
	if !c.externalAPI {
		c.api = nil
	}
	c.mu.Unlock()
	if qctx != nil {
		return qctx.Close()
	}
	return nil
}

// FetchUSHistory implements market.HistoryFallback using Longbridge forward-adjusted
// daily candlesticks. Symbols like "AAPL" or "BRK-B" are normalized to "AAPL.US" / "BRK.B.US".
func (c *Client) FetchUSHistory(ctx context.Context, symbol, rng string) ([]market.Bar, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lbSymbol, err := NormalizeLongbridgeSymbol(symbol)
	if err != nil {
		return nil, err
	}
	api, err := c.ensureAPI(ctx)
	if err != nil {
		return nil, err
	}
	bars, err := api.HistoryCandlesticksByDate(ctx, lbSymbol, rng)
	if err != nil {
		return nil, err
	}
	if bars == nil {
		return []market.Bar{}, nil
	}
	return bars, nil
}

func (c *Client) ensureAPI(ctx context.Context) (WatchlistAPI, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.api != nil {
		return c.api, nil
	}

	httpClient := c.buildHTTPClient()
	cfg, err := c.buildSDKConfig(ctx, httpClient)
	if err != nil {
		return nil, err
	}

	qctx, err := quote.NewFromCfg(cfg)
	if err != nil {
		return nil, wrapError(err)
	}
	c.qctx = qctx
	c.api = &sdkWatchlistAPI{qctx: qctx}
	return c.api, nil
}

func (c *Client) buildHTTPClient() *http.Client {
	useCN := c.creds.UseCNDirect || strings.Contains(strings.ToLower(c.creds.HttpURL), "longbridge.cn")
	var tr *http.Transport
	if useCN {
		tr = config.NewHTTPTransport(false, true)
	} else {
		tr = config.NewHTTPTransport(true, false)
	}
	timeout := c.httpTimeout
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
	}
}

func (c *Client) buildSDKConfig(ctx context.Context, httpClient *http.Client) (*lbconfig.Config, error) {
	var cfg *lbconfig.Config
	var err error

	switch c.creds.AuthMode {
	case AuthModeAPIKey:
		cfg, err = lbconfig.New(lbconfig.WithConfigKey(
			c.creds.AppKey,
			c.creds.AppSecret,
			c.creds.AccessToken,
		))
	case AuthModeOAuth:
		o := oauth.New(c.creds.OAuthClientID)
		if c.oauthOpenURL != nil {
			o.OnOpenURL(c.oauthOpenURL)
		}
		if err = o.Build(ctx); err != nil {
			return nil, wrapError(err)
		}
		cfg, err = lbconfig.New(lbconfig.WithOAuthClient(o))
	default:
		return nil, errors.New("[长桥配置缺失] 未检测到长桥凭证，请在数据目录 .env 或环境变量中配置 LONGBRIDGE_APP_KEY / LONGBRIDGE_APP_SECRET / LONGBRIDGE_ACCESS_TOKEN（或 LONGBRIDGE_OAUTH_CLIENT_ID）。")
	}
	if err != nil {
		return nil, wrapError(err)
	}

	// Explicit transport & endpoint: HTTP-only quote transport avoids opening a Quote WebSocket.
	cfg.Client = httpClient
	cfg.QuoteTransport = "http"

	useCN := c.creds.UseCNDirect || strings.Contains(strings.ToLower(c.creds.HttpURL), "longbridge.cn")
	if useCN {
		if strings.TrimSpace(c.creds.HttpURL) != "" {
			cfg.HttpURL = strings.TrimSpace(c.creds.HttpURL)
		} else {
			cfg.HttpURL = DefaultCNHTTPURL
		}
	} else if strings.TrimSpace(c.creds.HttpURL) != "" {
		cfg.HttpURL = strings.TrimSpace(c.creds.HttpURL)
	}

	return cfg, nil
}

type sdkWatchlistAPI struct {
	qctx *quote.QuoteContext
}

func (s *sdkWatchlistAPI) WatchedGroups(ctx context.Context) ([]WatchlistGroup, error) {
	groups, err := s.qctx.WatchedGroups(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WatchlistGroup, 0, len(groups))
	for _, g := range groups {
		if g == nil {
			continue
		}
		// NOTE: openapi-go v0.34.0 spells this field "Securites".
		secs := make([]string, 0, len(g.Securites))
		for _, sec := range g.Securites {
			if sec != nil && strings.TrimSpace(sec.Symbol) != "" {
				secs = append(secs, strings.TrimSpace(sec.Symbol))
			}
		}
		out = append(out, WatchlistGroup{
			ID:         g.Id,
			Name:       g.Name,
			Securities: secs,
		})
	}
	return out, nil
}

func (s *sdkWatchlistAPI) CreateWatchlistGroup(ctx context.Context, name string, securities []string) (int64, error) {
	if securities == nil {
		securities = []string{}
	}
	return s.qctx.CreateWatchlistGroup(ctx, name, securities)
}

func (s *sdkWatchlistAPI) UpdateWatchlistGroup(ctx context.Context, id int64, name string, securities []string) error {
	if len(securities) == 0 {
		// Remove existing symbols explicitly when clearing, matching legacy Python behavior
		// so servers that reject an empty replace payload still clear the group reliably.
		groups, err := s.WatchedGroups(ctx)
		if err != nil {
			return err
		}
		for _, g := range groups {
			if g.ID == id && len(g.Securities) > 0 {
				return s.qctx.UpdateWatchlistGroup(ctx, id, name, g.Securities, quote.RemoveWatchlist)
			}
		}
		return nil
	}
	return s.qctx.UpdateWatchlistGroup(ctx, id, name, securities, quote.ReplaceWatchlist)
}

func (s *sdkWatchlistAPI) HistoryCandlesticksByDate(ctx context.Context, symbol, rng string) ([]market.Bar, error) {
	start, end := rangeToDateWindow(rng, time.Now())
	sticks, err := s.qctx.HistoryCandlesticksByDate(
		ctx,
		symbol,
		quote.PeriodDay,
		quote.AdjustTypeForward,
		&start,
		&end,
	)
	if err != nil {
		return nil, err
	}
	bars := make([]market.Bar, 0, len(sticks))
	for _, st := range sticks {
		if st == nil || st.Open == nil || st.High == nil || st.Low == nil || st.Close == nil {
			continue
		}
		o, okO := decimalFloat(st.Open)
		h, okH := decimalFloat(st.High)
		l, okL := decimalFloat(st.Low)
		cl, okC := decimalFloat(st.Close)
		if !okO || !okH || !okL || !okC {
			continue
		}
		amount, _ := decimalFloat(st.Turnover)
		bars = append(bars, market.Bar{
			Date:   time.Unix(st.Timestamp, 0).In(newYorkLoc).Format("2006-01-02"),
			Open:   o,
			High:   h,
			Low:    l,
			Close:  cl,
			Volume: float64(st.Volume),
			Amount: amount,
		})
	}
	return bars, nil
}

func decimalFloat(d *decimal.Decimal) (float64, bool) {
	if d == nil {
		return 0, false
	}
	f, _ := d.Float64()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func rangeToDateWindow(rng string, now time.Time) (start, end time.Time) {
	end = now.In(newYorkLoc)
	s := strings.ToLower(strings.TrimSpace(rng))
	switch {
	case s == "":
		start = end.AddDate(0, -18, 0)
	case strings.HasSuffix(s, "mo"):
		if n, err := strconv.Atoi(strings.TrimSuffix(s, "mo")); err == nil && n > 0 {
			start = end.AddDate(0, -n, 0)
		} else {
			start = end.AddDate(0, -18, 0)
		}
	case strings.HasSuffix(s, "y"):
		if n, err := strconv.Atoi(strings.TrimSuffix(s, "y")); err == nil && n > 0 {
			start = end.AddDate(-n, 0, 0)
		} else {
			start = end.AddDate(0, -18, 0)
		}
	case strings.HasSuffix(s, "w"):
		if n, err := strconv.Atoi(strings.TrimSuffix(s, "w")); err == nil && n > 0 {
			start = end.AddDate(0, 0, -7*n)
		} else {
			start = end.AddDate(0, -18, 0)
		}
	case strings.HasSuffix(s, "d"):
		if n, err := strconv.Atoi(strings.TrimSuffix(s, "d")); err == nil && n > 0 {
			start = end.AddDate(0, 0, -n)
		} else {
			start = end.AddDate(0, -18, 0)
		}
	default:
		start = end.AddDate(0, -18, 0)
	}
	return start, end
}
