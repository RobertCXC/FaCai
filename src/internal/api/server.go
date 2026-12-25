package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/RobertCXC/FaCai/src/internal/config"
	"github.com/RobertCXC/FaCai/src/internal/db"
)

type Options struct {
	Mode           config.Mode
	DB             *db.DB
	Token          string
	AllowedOrigins []string
	AllowDevOrigin bool
	StaticFS       fs.FS
}

type Server struct {
	opts           Options
	allowedOrigins map[string]bool
	shanghaiLoc    *time.Location
	newYorkLoc     *time.Location
	mux            *http.ServeMux
}

// GenerateToken returns a cryptographically random hex token for desktop loopback auth.
func GenerateToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// NewHandler creates the shared HTTP router reused by cmd/server and cmd/desktop.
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

	s := &Server{
		opts:           opts,
		allowedOrigins: allowed,
		shanghaiLoc:    sh,
		newYorkLoc:     ny,
		mux:            http.NewServeMux(),
	}

	s.mux.HandleFunc("GET /api/health", s.wrapAPI(false, s.handleHealth))
	s.mux.HandleFunc("OPTIONS /api/health", s.wrapCORS(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	s.mux.HandleFunc("GET /api/events/ping", s.wrapAPI(true, s.handleEventsPing))
	s.mux.HandleFunc("OPTIONS /api/events/ping", s.wrapCORS(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	if opts.StaticFS != nil {
		s.mountSPA(opts.StaticFS)
	}
	return s.mux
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

func (s *Server) wrapCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if len(s.allowedOrigins) > 0 || s.opts.AllowDevOrigin {
				if !s.isOriginAllowed(origin) {
					writeError(w, http.StatusForbidden, "forbidden origin")
					return
				}
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-App-Token")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
			}
		}
		next(w, r)
	}
}

func (s *Server) wrapAPI(isSSE bool, next http.HandlerFunc) http.HandlerFunc {
	return s.wrapCORS(func(w http.ResponseWriter, r *http.Request) {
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
		next(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	sqliteVer := ""
	if s.opts.DB != nil {
		v, err := s.opts.DB.Version(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "sqlite health check failed: "+err.Error())
			return
		}
		sqliteVer = v
	}
	now := time.Now()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"mode":           string(s.opts.Mode),
		"sqlite_version": sqliteVer,
		"time_shanghai":  now.In(s.shanghaiLoc).Format(time.RFC3339),
		"time_newyork":   now.In(s.newYorkLoc).Format(time.RFC3339),
	})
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
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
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
