package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/db"
	"github.com/RobertCXC/FaCai/src/internal/longbridge"
	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

// Options configures the shared HTTP handler reused by cmd/server and cmd/desktop.
type Options struct {
	Mode           config.Mode
	RootCtx        context.Context
	DB             *db.DB
	Market         *market.Client
	Longbridge     *longbridge.Client
	TaskManager    *TaskManager
	Token          string
	AllowedOrigins []string
	AllowDevOrigin bool
	StaticFS       fs.FS
	NowFn          func() time.Time
}

type Server struct {
	opts           Options
	market         *market.Client
	lb             *longbridge.Client
	tasks          *TaskManager
	allowedOrigins map[string]bool
	shanghaiLoc    *time.Location
	newYorkLoc     *time.Location
	router         chi.Router
	nowFn          func() time.Time
	refreshMu      sync.Mutex
}

// GenerateToken returns a cryptographically random hex token for desktop loopback auth.
func GenerateToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// NewHandler creates the shared HTTP router wrapped in a single unified CORS middleware.
func NewHandler(opts Options) http.Handler {
	allowed := make(map[string]bool, len(opts.AllowedOrigins))
	for _, o := range opts.AllowedOrigins {
		if o != "" && o != "*" {
			allowed[strings.TrimSuffix(o, "/")] = true
		}
	}
	sh, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		sh = time.FixedZone("CST", 8*3600)
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		ny = time.UTC
	}

	mkt := opts.Market
	if mkt == nil {
		mkt = market.NewClient(market.ClientOptions{})
	}
	tm := opts.TaskManager
	if tm == nil {
		tm = NewTaskManager(opts.RootCtx, opts.DB, newMarketProvider(mkt), sh)
		tm.SetWednesdayProvider(newWednesdayProvider(mkt))
		tm.SetTuesdayProvider(newTuesdayProvider(mkt))
	}

	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	s := &Server{
		opts:           opts,
		market:         mkt,
		lb:             opts.Longbridge,
		tasks:          tm,
		allowedOrigins: allowed,
		shanghaiLoc:    sh,
		newYorkLoc:     ny,
		router:         chi.NewRouter(),
		nowFn:          nowFn,
	}

	s.router.Use(middleware.Recoverer)
	s.router.Use(s.corsMiddleware)

	s.router.Route("/api", func(r chi.Router) {
		// SSE endpoints accept ?token= in addition to X-App-Token.
		r.Group(func(sse chi.Router) {
			sse.Use(s.authMiddleware(true))
			sse.Get("/events/ping", s.handleEventsPing)
			sse.Get("/tasks/{task_id}/events", s.handleStreamTaskEvents)
		})

		// Standard JSON/CSV API endpoints require X-App-Token (when configured).
		r.Group(func(api chi.Router) {
			api.Use(s.authMiddleware(false))

			// System & strategies
			api.Get("/health", s.handleHealth)
			api.Get("/strategies", s.handleListStrategies)

			// Async tasks
			api.Get("/tasks/active", s.handleGetActiveTask)
			api.Get("/tasks/{task_id}", s.handleGetTask)
			api.Post("/tasks/{task_id}/cancel", s.handleCancelTask)

			// Single-strategy runs & export
			api.Post("/runs", s.handleCreateRun)
			api.Get("/runs", s.handleListRuns)
			api.Get("/runs/{run_id}", s.handleGetRun)
			api.Delete("/runs/{run_id}", s.handleDeleteRun)
			api.Get("/runs/{run_id}/export", s.handleExportRun)

			// Market data
			api.Get("/kline/{market}/{symbol}", s.handleGetKline)
			api.Get("/stocks/lookup", s.handleLookupStock)

			// P1 routes: batches, 30-trading-day appearances, themes & import
			s.mountP1Routes(api)

			// P2 routes: live quotes proxy, Wednesday ("周三见"), Longbridge sync
			s.mountP2Routes(api)
		})
	})

	if opts.StaticFS != nil {
		s.mountSPA(opts.StaticFS)
	}
	return s.router
}

func (s *Server) isOriginAllowed(origin string) bool {
	if origin == "" {
		return true
	}
	norm := strings.TrimSuffix(origin, "/")
	if s.allowedOrigins[norm] {
		return true
	}
	if s.opts.AllowDevOrigin {
		if norm == "http://localhost:5173" || norm == "http://127.0.0.1:5173" {
			return true
		}
		if strings.HasPrefix(norm, "http://wails.localhost:") {
			return true
		}
	}
	return false
}

// corsMiddleware centralizes CORS validation and OPTIONS preflight handling outside ServeMux.
func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isAPI := strings.HasPrefix(r.URL.Path, "/api/")
		origin := r.Header.Get("Origin")
		if isAPI && origin != "" && (len(s.allowedOrigins) > 0 || s.opts.AllowDevOrigin) {
			if !s.isOriginAllowed(origin) {
				writeError(w, http.StatusForbidden, "forbidden origin")
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-App-Token")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		}
		if isAPI && r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authMiddleware(isSSE bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.opts.Token != "" {
				got := r.Header.Get("X-App-Token")
				if isSSE && got == "" {
					got = r.URL.Query().Get("token")
				}
				if subtle.ConstantTimeCompare([]byte(got), []byte(s.opts.Token)) != 1 {
					writeError(w, http.StatusUnauthorized, "invalid app token")
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func writeNullJSON(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("null"))
}

func writeDownload(w http.ResponseWriter, contentType, filename string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func writeMarketError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, market.ErrStockNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, market.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusBadGateway, err.Error())
	}
}

func parseIntQueryRange(r *http.Request, key string, defaultVal, minVal, maxVal int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return defaultVal, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < minVal || n > maxVal {
		return 0, fmt.Errorf("%s 必须在 [%d, %d] 范围内", key, minVal, maxVal)
	}
	return n, nil
}

func parseMarketQuery(r *http.Request, required bool) (string, error) {
	mkt := strings.TrimSpace(r.URL.Query().Get("market"))
	if mkt == "" && !required {
		return "", nil
	}
	if mkt != market.MarketAShare && mkt != market.MarketUS {
		return "", errors.New("market 仅支持 ashare 或 us")
	}
	return mkt, nil
}

func decodeMarketParams(rawAShare, rawUS json.RawMessage) (*screener.AShareParams, *screener.USParams, error) {
	var ap *screener.AShareParams
	if len(rawAShare) > 0 && string(rawAShare) != "null" {
		v := screener.DefaultAShareParams()
		if err := json.Unmarshal(rawAShare, &v); err != nil {
			return nil, nil, err
		}
		ap = &v
	}
	var up *screener.USParams
	if len(rawUS) > 0 && string(rawUS) != "null" {
		v := screener.DefaultUSParams()
		if err := json.Unmarshal(rawUS, &v); err != nil {
			return nil, nil, err
		}
		up = &v
	}
	return ap, up, nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	cleaned := db.CleanJSONValue(payload)
	data, err := json.Marshal(cleaned)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"detail":"json encode error"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func decodeJSONBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func parsePositiveID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid id: %s", raw)
	}
	return id, nil
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	sqliteVer := ""
	schemaVer := 0
	if s.opts.DB != nil {
		v, err := s.opts.DB.Version(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "sqlite health check failed: "+err.Error())
			return
		}
		sqliteVer = v
		if sv, err := s.opts.DB.SchemaVersion(r.Context()); err == nil {
			schemaVer = sv
		}
	}
	lbConfigured := false
	if s.lb != nil {
		lbConfigured = s.lb.Status().Configured
	}
	now := time.Now()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":                "ok",
		"mode":                  string(s.opts.Mode),
		"sqlite_version":        sqliteVer,
		"schema_version":        schemaVer,
		"yahoo_v8_enabled":      true,
		"longbridge_installed":  true,
		"longbridge_configured": lbConfigured,
		"time_shanghai":         now.In(s.shanghaiLoc).Format(time.RFC3339),
		"time_newyork":          now.In(s.newYorkLoc).Format(time.RFC3339),
	})
}

func (s *Server) handleListStrategies(w http.ResponseWriter, r *http.Request) {
	mkt, err := parseMarketQuery(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	list := screener.ListStrategies(mkt)
	if list == nil {
		list = []screener.StrategyInfo{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleGetActiveTask(w http.ResponseWriter, _ *http.Request) {
	active := s.tasks.GetActiveTask()
	if active == nil {
		writeNullJSON(w)
		return
	}
	writeJSON(w, http.StatusOK, active)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "task_id")
	status := s.tasks.GetTask(taskID)
	if status == nil {
		writeError(w, http.StatusNotFound, "任务不存在")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "task_id")
	status := s.tasks.CancelTask(taskID)
	if status == nil {
		writeError(w, http.StatusNotFound, "任务不存在")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleStreamTaskEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	taskID := chi.URLParam(r, "task_id")
	ch, unsub := s.tasks.Subscribe(taskID)
	if ch == nil {
		writeError(w, http.StatusNotFound, "任务不存在")
		return
	}
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ticker := time.NewTicker(sseKeepAliveEvery)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case payload, open := <-ch:
			if !open {
				return
			}
			raw, _ := json.Marshal(db.CleanJSONValue(payload))
			_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
			flusher.Flush()
			if payload.Status == taskStatusCompleted || payload.Status == taskStatusFailed || payload.Status == taskStatusCancelled {
				return
			}
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": keep-alive\n\n")
			flusher.Flush()
		}
	}
}

type createRunRequest struct {
	Market       string                 `json:"market"`
	AShareParams *screener.AShareParams `json:"ashare_params"`
	USParams     *screener.USParams     `json:"us_params"`
}

// Fill defaults when callers send partial JSON objects for ashare_params / us_params.
func (r *createRunRequest) decodeWithDefaults(req *http.Request) error {
	defer req.Body.Close()
	body, err := io.ReadAll(io.LimitReader(req.Body, 4<<20))
	if err != nil {
		return err
	}
	var envelope struct {
		Market       string          `json:"market"`
		AShareParams json.RawMessage `json:"ashare_params"`
		USParams     json.RawMessage `json:"us_params"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return err
	}
	r.Market = strings.TrimSpace(envelope.Market)
	r.AShareParams, r.USParams, err = decodeMarketParams(envelope.AShareParams, envelope.USParams)
	return err
}

func (s *Server) handleCreateRun(w http.ResponseWriter, r *http.Request) {
	var req createRunRequest
	if err := req.decodeWithDefaults(r); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
		return
	}
	status, err := s.tasks.StartSingleTask(req.Market, req.AShareParams, req.USParams)
	if err != nil {
		if errors.Is(err, ErrTaskConflict) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, status)
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	if s.opts.DB == nil {
		writeJSON(w, http.StatusOK, []db.RunSummary{})
		return
	}
	limit, err := parseIntQueryRange(r, "limit", 50, 1, 200)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mkt, err := parseMarketQuery(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	runs, err := s.opts.DB.ListRuns(r.Context(), limit, mkt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if runs == nil {
		runs = []db.RunSummary{}
	}
	writeJSON(w, http.StatusOK, runs)
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(chi.URLParam(r, "run_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 run_id")
		return
	}
	detail, err := s.opts.DB.GetRunDetail(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "运行记录不存在")
		return
	}
	meta, err := s.opts.DB.EnrichRunDetailAppearances(r.Context(), detail, s.tradingDaysProvider())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.opts.DB.EnrichRunDetailThemes(r.Context(), detail); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, runDetailResponse{
		RunDetail:      detail,
		AppearanceMeta: meta,
	})
}

func (s *Server) handleDeleteRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(chi.URLParam(r, "run_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 run_id")
		return
	}
	deleted, err := s.opts.DB.DeleteRun(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "运行记录不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleExportRun(w http.ResponseWriter, r *http.Request) {
	runID, err := parsePositiveID(chi.URLParam(r, "run_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的 run_id")
		return
	}
	format := strings.TrimSpace(r.URL.Query().Get("format"))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "codes" {
		writeError(w, http.StatusBadRequest, "format 仅支持 csv 或 codes")
		return
	}
	detail, err := s.opts.DB.GetRunDetail(r.Context(), runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "运行记录不存在")
		return
	}
	if _, err := s.opts.DB.EnrichRunDetailAppearances(r.Context(), detail, s.tradingDaysProvider()); err != nil {
		slog.Warn("enrich run export appearances failed", "run_id", runID, "err", err)
	}
	if err := s.opts.DB.EnrichRunDetailThemes(r.Context(), detail); err != nil {
		slog.Warn("enrich run export themes failed", "run_id", runID, "err", err)
	}
	if format == "codes" {
		content := db.FormatCodesText(detail.Results)
		filename := fmt.Sprintf("%s_%s_run%d_codes.txt", detail.Market, detail.Strategy, runID)
		writeDownload(w, "text/plain; charset=utf-8", filename, content)
		return
	}
	csvBytes, err := db.FormatRunCSV(detail)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	filename := fmt.Sprintf("%s_%s_run%d.csv", detail.Market, detail.Strategy, runID)
	writeDownload(w, "text/csv; charset=utf-8", filename, csvBytes)
}

func (s *Server) handleGetKline(w http.ResponseWriter, r *http.Request) {
	mkt := strings.TrimSpace(chi.URLParam(r, "market"))
	sym := strings.TrimSpace(chi.URLParam(r, "symbol"))
	interval := strings.TrimSpace(r.URL.Query().Get("interval"))
	if interval == "" {
		interval = "daily"
	}
	if mkt != market.MarketAShare && mkt != market.MarketUS {
		writeError(w, http.StatusBadRequest, "market 仅支持 ashare 或 us")
		return
	}
	if interval != "daily" && interval != "weekly" {
		writeError(w, http.StatusBadRequest, "interval 仅支持 daily 或 weekly")
		return
	}
	data, err := s.market.GetKline(r.Context(), mkt, sym, interval)
	if err != nil {
		writeMarketError(w, err)
		return
	}
	if data != nil && data.LatestClose != nil && data.StopLoss7Pct == nil {
		sl := screener.CalcStopLoss7Pct(*data.LatestClose)
		data.StopLoss7Pct = &sl
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleLookupStock(w http.ResponseWriter, r *http.Request) {
	sym := strings.TrimSpace(r.URL.Query().Get("symbol"))
	if sym == "" {
		writeError(w, http.StatusBadRequest, "symbol 不能为空")
		return
	}
	mkt, err := parseMarketQuery(r, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	info, err := s.market.LookupStock(r.Context(), mkt, sym)
	if err != nil {
		writeMarketError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleEventsPing(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	_, _ = fmt.Fprint(w, ": keep-alive\n\n")
	flusher.Flush()

	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()

	for seq := 1; seq <= 3; seq++ {
		if seq > 1 {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
			}
		}
		payload, _ := json.Marshal(map[string]any{
			"seq":  seq,
			"mode": string(s.opts.Mode),
			"at":   time.Now().In(s.shanghaiLoc).Format(time.RFC3339Nano),
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
		flusher.Flush()
	}
}

func (s *Server) mountSPA(distFS fs.FS) {
	fileServer := http.FileServer(http.FS(distFS))
	s.router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "api route not found")
			return
		}
		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean == "" {
			clean = "index.html"
		}
		if info, err := fs.Stat(distFS, clean); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}
		indexBytes, err := fs.ReadFile(distFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(indexBytes)
	})
}
