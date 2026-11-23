package main

// scraper.go — mengambil (scraping) berita dari RSS Google News dan mengubahnya
// menjadi []Article. Bagian jaringan dibungkus sebagai fungsi (Fetcher) yang bisa
// "dihias" dengan middleware (retry, rate-limit, logging) ala pola fungsional.

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ============================================================
// Materi: FIRST-CLASS FUNCTION + DESAIN POLA FUNGSIONAL
// Fetcher adalah TIPE FUNGSI. Fungsi bisa disimpan di variabel, dikirim
// sebagai argumen, dan dikembalikan dari fungsi lain.
// Middleware = fungsi yang membungkus Fetcher dan menghasilkan Fetcher baru
// (pola Decorator versi fungsional).
// ============================================================

type Fetcher func(ctx context.Context, rawURL string) Result[[]byte]

type Middleware func(Fetcher) Fetcher

// Chain menyusun middleware secara REKURSIF. mws[0] menjadi lapisan terluar.
//
//	Chain(base, A, B, C)  ==  A(B(C(base)))
func Chain(f Fetcher, mws ...Middleware) Fetcher {
	if len(mws) == 0 {
		return f
	}
	return mws[0](Chain(f, mws[1:]...))
}

// HTTPFetcher adalah satu-satunya tempat yang benar-benar menyentuh jaringan.
func HTTPFetcher(client *http.Client, userAgent string) Fetcher {
	return func(ctx context.Context, rawURL string) Result[[]byte] {
		return Try(func() ([]byte, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("User-Agent", userAgent)
			req.Header.Set("Accept", "application/rss+xml, application/xml;q=0.9, */*;q=0.8")

			resp, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
			}
			return io.ReadAll(io.LimitReader(resp.Body, 10<<20)) // maks 10 MB
		})
	}
}

// ============================================================
// Materi: FUNGSI ANONIM + CLOSURE
// Setiap middleware di bawah mengembalikan fungsi anonim yang "mengingat"
// variabel di luar dirinya (attempts, interval, next, logf, dst.).
// ============================================================

// WithRetry: ulangi permintaan yang gagal dengan exponential backoff.
func WithRetry(attempts int, baseDelay time.Duration) Middleware {
	return func(next Fetcher) Fetcher {
		return func(ctx context.Context, rawURL string) Result[[]byte] {
			return Retry(ctx, attempts, baseDelay, func() Result[[]byte] {
				return next(ctx, rawURL)
			})
		}
	}
}

// WithRateLimit: jaga jarak minimal `interval` antar permintaan (sopan ke server),
// walaupun banyak goroutine memanggil bersamaan.
// `next` dan `mu` adalah state privat yang ditangkap closure.
func WithRateLimit(interval time.Duration) Middleware {
	var (
		mu       sync.Mutex
		nextSlot = time.Now()
	)
	return func(next Fetcher) Fetcher {
		return func(ctx context.Context, rawURL string) Result[[]byte] {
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
					return Err[[]byte](ctx.Err())
				case <-time.After(wait):
				}
			}
			return next(ctx, rawURL)
		}
	}
}

// WithLogging: catat hasil tiap permintaan. `logf` adalah fungsi yang dikirim
// sebagai argumen, jadi efek samping (mencetak) bisa diganti saat testing.
func WithLogging(logf func(format string, args ...any)) Middleware {
	return func(next Fetcher) Fetcher {
		return func(ctx context.Context, rawURL string) Result[[]byte] {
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

// describeURL (pure): tampilkan hanya parameter q=... supaya log singkat.
func describeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if q := u.Query().Get("q"); q != "" {
		return q
	}
	return raw
}

// ============================================================
// Materi: REKURSI (lagi) + FUNGSI MURNI
// Membangun daftar tahun dan daftar kueri adalah perhitungan murni.
// ============================================================

// YearRange mengembalikan [from, from+1, ..., to] secara rekursif.
func YearRange(from, to int) []int {
	if from > to { // base case
		return []int{}
	}
	return append([]int{from}, YearRange(from+1, to)...)
}

// Query = satu permintaan pencarian (kata kunci + tahun).
type Query struct {
	Term string
	Year int
}

// BuildQueries membuat semua kombinasi (kata kunci x tahun) tanpa loop bersarang
// yang mengubah state: cukup Map di dalam Map, lalu Flatten.
func BuildQueries(terms []string, years []int) []Query {
	return Flatten(Map(terms, func(t string) []Query {
		return Map(years, func(y int) Query { return Query{Term: t, Year: y} })
	}))
}

// FeedURL (pure) membentuk URL RSS Google News untuk satu kueri.
// Operator after:/before: membatasi hasil pada tahun tertentu supaya
// tiap kueri tidak terpotong di batas ±100 berita per feed.
func FeedURL(base string, q Query) string {
	v := url.Values{}
	v.Set("q", fmt.Sprintf("%s after:%d-01-01 before:%d-01-01", q.Term, q.Year, q.Year+1))
	v.Set("hl", "id")
	v.Set("gl", "ID")
	v.Set("ceid", "ID:id")
	return base + "?" + v.Encode()
}

// ------------------------------------------------------------
// Parsing RSS (semua pure: []byte -> []Article)
// ------------------------------------------------------------

type rssFeed struct {
	Items []rssItem `xml:"channel>item"`
}

type rssItem struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	PubDate string `xml:"pubDate"`
	Source  string `xml:"source"`
}

// ParseRSS mengubah XML RSS menjadi []Article, dibungkus Result (bukan panic).
func ParseRSS(data []byte) Result[[]Article] {
	return Try(func() ([]Article, error) {
		var feed rssFeed
		if err := xml.Unmarshal(data, &feed); err != nil {
			return nil, fmt.Errorf("RSS tidak valid: %w", err)
		}
		return Map(feed.Items, itemToArticle), nil
	})
}

func itemToArticle(it rssItem) Article {
	source := strings.TrimSpace(it.Source)
	title := strings.TrimSpace(it.Title)
	// Google News menambahkan " - NamaMedia" di ujung judul; buang agar bersih.
	if source != "" {
		title = strings.TrimSpace(strings.TrimSuffix(title, " - "+source))
	}
	return Article{
		Title:     title,
		URL:       strings.TrimSpace(it.Link),
		Source:    source,
		Published: parseDate(it.PubDate),
	}
}

var dateLayouts = []string{time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822, time.RFC3339}

// parseDate mencoba beberapa format tanggal; gagal semua -> time.Time kosong.
func parseDate(s string) time.Time {
	s = strings.TrimSpace(s)
	t, ok := FindFirst(Map(dateLayouts, func(layout string) Result[time.Time] {
		return Try(func() (time.Time, error) { return time.Parse(layout, s) })
	}), Result[time.Time].IsOk)
	if !ok {
		return time.Time{}
	}
	return t.OrElse(time.Time{})
}

// ------------------------------------------------------------
// Scraping paralel
// ------------------------------------------------------------

// ScrapeSummary = hasil gabungan seluruh kueri.
type ScrapeSummary struct {
	Articles []Article
	Errors   []error
}

// ScrapeAll mengambil semua URL secara paralel (ParallelMap), mem-parse RSS-nya
// dengan Then, lalu menggabungkan hasil/galat dengan Reduce.
func ScrapeAll(ctx context.Context, fetch Fetcher, workers int, urls []string) ScrapeSummary {
	results := ParallelMap(workers, urls, func(u string) Result[[]Article] {
		return Then(fetch(ctx, u), ParseRSS)
	})
	return Reduce(results, ScrapeSummary{}, func(acc ScrapeSummary, r Result[[]Article]) ScrapeSummary {
		arts, err := r.Unwrap()
		if err != nil {
			acc.Errors = append(acc.Errors, err)
			return acc
		}
		acc.Articles = append(acc.Articles, arts...)
		return acc
	})
}
