package market

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// RequestOptions configures a single upstream HTTP call executed via doBytes / doJSON.
type RequestOptions struct {
	Headers map[string]string
	Timeout time.Duration
	MaxBody int64
}

func (c *Client) doBytes(ctx context.Context, hc *http.Client, method, targetURL string, reqBody []byte, opts RequestOptions) ([]byte, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	reqCtx := ctx
	var cancel context.CancelFunc
	if opts.Timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	var bodyReader io.Reader
	if len(reqBody) > 0 {
		bodyReader = bytes.NewReader(reqBody)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, targetURL, bodyReader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	for k, v := range opts.Headers {
		req.Header.Set(k, v)
	}

	resp, err := hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	maxBody := opts.MaxBody
	if maxBody <= 0 {
		maxBody = maxUpstreamBodyBytes
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if readErr != nil {
		return nil, resp.StatusCode, readErr
	}
	return data, resp.StatusCode, nil
}

func doJSON[T any](ctx context.Context, c *Client, hc *http.Client, method, targetURL string, reqBody []byte, opts RequestOptions) (T, int, error) {
	var zero T
	data, status, err := c.doBytes(ctx, hc, method, targetURL, reqBody, opts)
	if err != nil {
		return zero, status, err
	}
	if status != http.StatusOK {
		return zero, status, fmt.Errorf("HTTP %d", status)
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		return zero, status, err
	}
	return out, status, nil
}

func retryWithBackoff[T any](
	ctx context.Context,
	maxAttempts int,
	backoff func(attempt int) time.Duration,
	sleepFn func(context.Context, time.Duration) error,
	fn func(attempt int) (val T, retry bool, err error),
) (T, error) {
	if maxAttempts <= 0 {
		maxAttempts = 1
	}
	var (
		zero    T
		lastErr error
	)
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		val, retry, err := fn(attempt)
		if err == nil {
			return val, nil
		}
		lastErr = err
		if !retry || attempt >= maxAttempts-1 {
			break
		}
		if backoff != nil && sleepFn != nil {
			if sErr := sleepFn(ctx, backoff(attempt)); sErr != nil {
				return zero, sErr
			}
		}
	}
	return zero, lastErr
}
