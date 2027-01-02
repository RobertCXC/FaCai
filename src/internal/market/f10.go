package market

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultEastmoneyF10URL = "https://emweb.securities.eastmoney.com/PC_HSF10/CoreConception/PageAjax"

const defaultConceptsPersistTTL = 14 * 24 * time.Hour

// ConceptsStore provides optional persistent caching for Eastmoney F10 core concepts.
// Implementations must be safe for concurrent use.
type ConceptsStore interface {
	GetStockConcepts(ctx context.Context, code6 string) (concepts []string, fetchedAt time.Time, ok bool, err error)
	SaveStockConcepts(ctx context.Context, code6 string, concepts []string, fetchedAt time.Time) error
}

type f10CoreConceptionResp struct {
	SSBK []struct {
		BoardName string `json:"BOARD_NAME"`
	} `json:"ssbk"`
}

// FetchCoreConcepts queries Eastmoney F10 CoreConception/PageAjax for raw board/concept names.
// Results are shared across all callers via a bounded in-memory TTL cache (24h positive, 10m empty).
// Errors and non-200 responses degrade gracefully to an empty slice without failing callers
// (unless ctx itself is cancelled).
func (c *Client) FetchCoreConcepts(ctx context.Context, code string, useProxy bool) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	meta, err := NormalizeAShareSymbolMeta(code)
	if err != nil {
		return []string{}, nil
	}
	if c.conceptsCache != nil {
		if cached, ok := c.conceptsCache.Get(meta.Code6); ok {
			return cloneStringSlice(cached), nil
		}
	}
	if c.conceptsStore != nil {
		stored, fetchedAt, ok, storeErr := c.conceptsStore.GetStockConcepts(ctx, meta.Code6)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if storeErr == nil && ok && len(stored) > 0 && c.now().Before(fetchedAt.Add(c.conceptsPersistTTL)) {
			c.cacheCoreConcepts(meta.Code6, stored)
			return cloneStringSlice(stored), nil
		}
	}

	txUpper := strings.ToUpper(meta.Prefix) + meta.Code6
	baseURL := c.endpoints.EastmoneyF10URL
	if baseURL == "" {
		baseURL = defaultEastmoneyF10URL
	}
	targetURL := baseURL + "?code=" + url.QueryEscape(txUpper)

	payload, _, err := doJSON[f10CoreConceptionResp](ctx, c, c.ashareHTTP(useProxy), http.MethodGet, targetURL, nil, RequestOptions{
		Timeout: 6 * time.Second,
		Headers: map[string]string{
			"Referer": "https://emweb.securities.eastmoney.com/",
		},
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c.cacheCoreConcepts(meta.Code6, []string{})
		return []string{}, nil
	}

	out := make([]string, 0, len(payload.SSBK))
	for _, entry := range payload.SSBK {
		name := strings.TrimSpace(entry.BoardName)
		if name != "" {
			out = append(out, name)
		}
	}
	c.cacheCoreConcepts(meta.Code6, out)
	if len(out) > 0 && c.conceptsStore != nil {
		_ = c.conceptsStore.SaveStockConcepts(ctx, meta.Code6, out, c.now())
	}
	return cloneStringSlice(out), nil
}

func (c *Client) cacheCoreConcepts(code6 string, concepts []string) {
	if c.conceptsCache == nil {
		return
	}
	ttl := defaultConceptsEmptyTTL
	if len(concepts) > 0 {
		ttl = defaultConceptsCacheTTL
	}
	c.conceptsCache.SetWithTTL(code6, cloneStringSlice(concepts), ttl)
}

func cloneStringSlice(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	return out
}
