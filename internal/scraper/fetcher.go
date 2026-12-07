package scraper

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"mahasiswa-scraper/internal/fp"
)

type Fetcher func(ctx context.Context, rawURL string) fp.Result[[]byte]

type Middleware func(Fetcher) Fetcher

// Chain wraps f with middleware in declaration order.
func Chain(f Fetcher, mws ...Middleware) Fetcher {
	if len(mws) == 0 {
		return f
	}
	return mws[0](Chain(f, mws[1:]...))
}

// HTTPFetcher performs one HTTP GET request.
func HTTPFetcher(client *http.Client, userAgent string) Fetcher {
	return func(ctx context.Context, rawURL string) fp.Result[[]byte] {
		return fp.Try(func() ([]byte, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("User-Agent", userAgent)
			req.Header.Set("Accept", "*/*")

			resp, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
			}
			return io.ReadAll(io.LimitReader(resp.Body, 256<<20))
		})
	}
}

// WithRetry retries failed requests using exponential backoff.
func WithRetry(attempts int, baseDelay time.Duration) Middleware {
	return func(next Fetcher) Fetcher {
		return func(ctx context.Context, rawURL string) fp.Result[[]byte] {
			return fp.Retry(ctx, attempts, baseDelay, func() fp.Result[[]byte] {
				return next(ctx, rawURL)
			})
		}
	}
}

// WithRateLimit spaces requests even when multiple goroutines share the fetcher.
func WithRateLimit(interval time.Duration) Middleware {
	var (
		mu       sync.Mutex
		nextSlot = time.Now()
	)
	return func(next Fetcher) Fetcher {
		return func(ctx context.Context, rawURL string) fp.Result[[]byte] {
			mu.Lock()
			wait := time.Until(nextSlot)
			if wait < 0 {
				wait = 0
			}
			nextSlot = time.Now().Add(wait + interval)
			mu.Unlock()

			if wait > 0 {
				select {
				case <-ctx.Done():
					return fp.Err[[]byte](ctx.Err())
				case <-time.After(wait):
				}
			}
			return next(ctx, rawURL)
		}
	}
}

// WithLogging logs the result and duration of each fetch operation.
func WithLogging(logf func(format string, args ...any)) Middleware {
	return func(next Fetcher) Fetcher {
		return func(ctx context.Context, rawURL string) fp.Result[[]byte] {
			start := time.Now()
			res := next(ctx, rawURL)
			if _, err := res.Unwrap(); err != nil {
				logf("  ✗ %-62s %v", describeURL(rawURL), err)
			} else {
				logf("  ✓ %-62s %s", describeURL(rawURL), time.Since(start).Round(time.Millisecond))
			}
			return res
		}
	}
}

func describeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.RequestURI()
}
