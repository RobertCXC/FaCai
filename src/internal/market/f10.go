package market

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultEastmoneyF10URL = "https://emweb.securities.eastmoney.com/PC_HSF10/CoreConception/PageAjax"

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
	code6, prefixed, _, err := NormalizeAShareCode(code)
	if err != nil {
		return []string{}, nil
	}
	if c.conceptsCache != nil {
		if cached, ok := c.conceptsCache.Get(code6); ok {
			return cloneStringSlice(cached), nil
		}
	}

	txUpper := strings.ToUpper(prefixed) + code6
	baseURL := c.endpoints.EastmoneyF10URL
	if baseURL == "" {
		baseURL = defaultEastmoneyF10URL
	}
	targetURL := baseURL + "?code=" + url.QueryEscape(txUpper)

	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return []string{}, nil
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Referer", "https://emweb.securities.eastmoney.com/")

	resp, err := c.ashareHTTP(useProxy).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c.cacheCoreConcepts(code6, []string{})
		return []string{}, nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		c.cacheCoreConcepts(code6, []string{})
		return []string{}, nil
	}

	var payload f10CoreConceptionResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxUpstreamBodyBytes)).Decode(&payload); err != nil {
		c.cacheCoreConcepts(code6, []string{})
		return []string{}, nil
	}
	out := make([]string, 0, len(payload.SSBK))
	for _, entry := range payload.SSBK {
		name := strings.TrimSpace(entry.BoardName)
		if name != "" {
			out = append(out, name)
		}
	}
	c.cacheCoreConcepts(code6, out)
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
