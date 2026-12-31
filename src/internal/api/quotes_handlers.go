package api

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/RobertCXC/FaCai/src/internal/market"
	"github.com/RobertCXC/FaCai/src/internal/screener"
)

func (s *Server) mountQuoteRoutes(r chi.Router) {
	r.Get("/kline/{market}/{symbol}", s.handleGetKline)
	r.Get("/stocks/lookup", s.handleLookupStock)
	r.Get("/quotes/live", s.handleLiveQuotes)
	r.Get("/quotes/concepts", s.handleQuoteConcepts)
}

type liteLiveQuoteDTO struct {
	Price     float64 `json:"price"`
	ChangePct float64 `json:"change_pct"`
	Amount    float64 `json:"amount"`
}

type liveQuotesResponse struct {
	Source string                      `json:"source"`
	Quotes map[string]market.LiveQuote `json:"quotes"`
}

type liteLiveQuotesResponse struct {
	Source string                      `json:"source"`
	Quotes map[string]liteLiveQuoteDTO `json:"quotes"`
}

type quoteConceptsResponse struct {
	Concepts map[string][]string `json:"concepts"`
}

func isTruthyQueryFlag(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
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

func (s *Server) handleLiveQuotes(w http.ResponseWriter, r *http.Request) {
	lite := isTruthyQueryFlag(r.URL.Query().Get("lite"))
	rawCodes := strings.TrimSpace(r.URL.Query().Get("codes"))
	if rawCodes == "" {
		writeJSON(w, http.StatusOK, liveQuotesResponse{
			Source: "后端实时",
			Quotes: map[string]market.LiveQuote{},
		})
		return
	}
	parts := strings.Split(rawCodes, ",")
	codes := make([]string, 0, len(parts))
	for _, p := range parts {
		c := strings.TrimSpace(p)
		if c != "" {
			codes = append(codes, c)
		}
	}
	if len(codes) == 0 {
		writeJSON(w, http.StatusOK, liveQuotesResponse{
			Source: "后端实时",
			Quotes: map[string]market.LiveQuote{},
		})
		return
	}
	if len(codes) > 300 {
		writeError(w, http.StatusBadRequest, "单次查询 codes 不能超过 300 只")
		return
	}

	items, err := s.market.FetchLiveQuotesWithOptions(r.Context(), codes, market.LiveQuoteOptions{Lite: lite})
	if err != nil {
		writeMarketError(w, err)
		return
	}

	source := "后端实时"
	for _, q := range items {
		if q.Source != "" {
			source = q.Source
			break
		}
	}
	if lite {
		quoteMap := make(map[string]liteLiveQuoteDTO, len(items))
		for _, q := range items {
			quoteMap[q.Code] = liteLiveQuoteDTO{
				Price:     q.Price,
				ChangePct: q.ChangePct,
				Amount:    q.Amount,
			}
		}
		writeJSON(w, http.StatusOK, liteLiveQuotesResponse{
			Source: source,
			Quotes: quoteMap,
		})
		return
	}

	quoteMap := make(map[string]market.LiveQuote, len(items))
	for _, q := range items {
		quoteMap[q.Code] = q
	}
	writeJSON(w, http.StatusOK, liveQuotesResponse{
		Source: source,
		Quotes: quoteMap,
	})
}

// handleQuoteConcepts returns filtered A-share core concept tags (max 3 per stock)
// via Eastmoney F10 CoreConception, backed by market.MarketService's shared bounded TTL cache.
func (s *Server) handleQuoteConcepts(w http.ResponseWriter, r *http.Request) {
	rawCodes := strings.TrimSpace(r.URL.Query().Get("codes"))
	if rawCodes == "" {
		writeJSON(w, http.StatusOK, quoteConceptsResponse{
			Concepts: map[string][]string{},
		})
		return
	}

	parts := strings.Split(rawCodes, ",")
	requested := make([]string, 0, len(parts))
	seenReq := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		c := strings.TrimSpace(p)
		if c == "" {
			continue
		}
		if _, dup := seenReq[c]; !dup {
			seenReq[c] = struct{}{}
			requested = append(requested, c)
		}
	}
	if len(requested) == 0 {
		writeJSON(w, http.StatusOK, quoteConceptsResponse{
			Concepts: map[string][]string{},
		})
		return
	}
	if len(requested) > 100 {
		writeError(w, http.StatusBadRequest, "单次查询 codes 不能超过 100 只")
		return
	}

	out := make(map[string][]string, len(requested))
	code6ByReq := make(map[string]string, len(requested))
	uniqueCode6 := make([]string, 0, len(requested))
	seenCode6 := make(map[string]struct{}, len(requested))
	for _, reqCode := range requested {
		code6, _, _, normErr := market.NormalizeAShareCode(reqCode)
		if normErr != nil {
			out[reqCode] = []string{}
			continue
		}
		code6ByReq[reqCode] = code6
		if _, dup := seenCode6[code6]; !dup {
			seenCode6[code6] = struct{}{}
			uniqueCode6 = append(uniqueCode6, code6)
		}
	}

	if len(uniqueCode6) > 0 && s.market != nil {
		type fetchRes struct {
			code6    string
			concepts []string
		}
		jobs := make(chan string, len(uniqueCode6))
		for _, c6 := range uniqueCode6 {
			jobs <- c6
		}
		close(jobs)

		workers := min(8, len(uniqueCode6))
		resCh := make(chan fetchRes, len(uniqueCode6))
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				for code6 := range jobs {
					if r.Context().Err() != nil {
						return
					}
					reqCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
					raw, fErr := s.market.FetchCoreConcepts(reqCtx, code6, false)
					cancel()
					if fErr != nil || len(raw) == 0 {
						resCh <- fetchRes{code6: code6, concepts: []string{}}
						continue
					}
					filtered := screener.FilterWednesdayConcepts(raw, nil, 3)
					resCh <- fetchRes{code6: code6, concepts: filtered}
				}
			})
		}
		go func() {
			wg.Wait()
			close(resCh)
		}()

		byCode6 := make(map[string][]string, len(uniqueCode6))
		for res := range resCh {
			byCode6[res.code6] = res.concepts
		}
		for reqCode, code6 := range code6ByReq {
			if concepts, ok := byCode6[code6]; ok {
				copied := make([]string, len(concepts))
				copy(copied, concepts)
				out[reqCode] = copied
			}
		}
	}

	for _, reqCode := range requested {
		if _, ok := out[reqCode]; !ok {
			out[reqCode] = []string{}
		}
	}

	writeJSON(w, http.StatusOK, quoteConceptsResponse{
		Concepts: out,
	})
}
