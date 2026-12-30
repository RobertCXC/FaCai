package market

import (
	"context"
	"encoding/json"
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
		return []string{}, nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return []string{}, nil
	}

	var payload f10CoreConceptionResp
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return []string{}, nil
	}
	out := make([]string, 0, len(payload.SSBK))
	for _, entry := range payload.SSBK {
		name := strings.TrimSpace(entry.BoardName)
		if name != "" {
			out = append(out, name)
		}
	}
	return out, nil
}
