package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const sampleRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>uji</title>
<item>
  <title>Mahasiswa Tewas Kecelakaan Motor di Jalan Raya - Media Uji</title>
  <link>https://contoh.test/a</link>
  <pubDate>Mon, 03 Mar 2025 08:30:00 GMT</pubDate>
  <source url="https://contoh.test">Media Uji</source>
</item>
<item>
  <title>Mahasiswa Meninggal Tenggelam di Sungai &amp; Pantai - Koran Uji</title>
  <link>https://contoh.test/b</link>
  <pubDate>Tue, 04 Mar 2025 10:00:00 +0700</pubDate>
  <source url="https://contoh.test">Koran Uji</source>
</item>
</channel></rss>`

func TestParseRSS(t *testing.T) {
	arts, err := ParseRSS([]byte(sampleRSS)).Unwrap()
	if err != nil || len(arts) != 2 {
		t.Fatalf("ParseRSS gagal: %v %v", arts, err)
	}
	if arts[0].Title != "Mahasiswa Tewas Kecelakaan Motor di Jalan Raya" {
		t.Errorf("judul belum dibersihkan dari nama media: %q", arts[0].Title)
	}
	if arts[0].Source != "Media Uji" || arts[0].URL != "https://contoh.test/a" {
		t.Errorf("field salah: %+v", arts[0])
	}
	if arts[0].Published.Year() != 2025 || arts[0].Published.Month() != time.March {
		t.Errorf("tanggal GMT salah: %v", arts[0].Published)
	}
	if arts[1].Published.IsZero() { // format +0700
		t.Errorf("tanggal +0700 gagal diparse")
	}
	if !strings.Contains(arts[1].Title, "Sungai & Pantai") {
		t.Errorf("entitas XML tidak didekode: %q", arts[1].Title)
	}

	if ParseRSS([]byte("bukan xml <<<")).IsOk() {
		t.Error("XML rusak harus menghasilkan error")
	}
}

func TestParseDateFallback(t *testing.T) {
	if !parseDate("tanggal ngawur").IsZero() {
		t.Error("tanggal tidak valid harus menghasilkan zero time")
	}
}

func TestFeedURLAndQueries(t *testing.T) {
	u := FeedURL("https://x.test/rss/search", Query{Term: "mahasiswa tewas", Year: 2024})
	for _, part := range []string{"after%3A2024-01-01", "before%3A2025-01-01", "hl=id", "gl=ID"} {
		if !strings.Contains(u, part) {
			t.Errorf("URL tidak memuat %q: %s", part, u)
		}
	}
	qs := BuildQueries([]string{"a", "b"}, []int{2024, 2025})
	if len(qs) != 4 || qs[0] != (Query{"a", 2024}) || qs[3] != (Query{"b", 2025}) {
		t.Errorf("BuildQueries salah: %+v", qs)
	}
}

func TestChainOrder(t *testing.T) {
	var trace []string
	mw := func(name string) Middleware {
		return func(next Fetcher) Fetcher {
			return func(ctx context.Context, u string) Result[[]byte] {
				trace = append(trace, name)
				return next(ctx, u)
			}
		}
	}
	base := func(ctx context.Context, u string) Result[[]byte] { return Ok([]byte("ok")) }
	Chain(base, mw("A"), mw("B"), mw("C"))(context.Background(), "x")
	if strings.Join(trace, "") != "ABC" {
		t.Fatalf("urutan middleware salah: %v", trace)
	}
}

func TestRateLimitSpacesRequests(t *testing.T) {
	base := func(ctx context.Context, u string) Result[[]byte] { return Ok([]byte(nil)) }
	f := Chain(base, WithRateLimit(30*time.Millisecond))
	start := time.Now()
	ParallelMap(4, make([]int, 5), func(int) int { f(context.Background(), "x"); return 0 })
	if d := time.Since(start); d < 100*time.Millisecond { // 5 request -> minimal 4 jeda x 30ms
		t.Fatalf("rate limit tidak bekerja, total hanya %v", d)
	}
}

// Uji menyeluruh: server HTTP lokal yang gagal 2x pertama (503), lalu mengirim RSS.
func TestScrapeAllEndToEnd(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&hits, 1)
		if r.URL.Query().Get("q") == "" {
			http.Error(w, "q kosong", http.StatusBadRequest)
			return
		}
		if n <= 2 {
			http.Error(w, "sibuk", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(sampleRSS))
	}))
	defer srv.Close()

	var logs int32
	fetch := Chain(
		HTTPFetcher(srv.Client(), "uji"),
		WithLogging(func(string, ...any) { atomic.AddInt32(&logs, 1) }),
		WithRetry(4, time.Millisecond),
		WithRateLimit(time.Millisecond),
	)
	urls := Map(BuildQueries([]string{"mahasiswa tewas"}, []int{2024, 2025}), func(q Query) string {
		return FeedURL(srv.URL+"/rss/search", q)
	})

	sum := ScrapeAll(context.Background(), fetch, 2, urls)
	if len(sum.Errors) != 0 {
		t.Fatalf("seharusnya sukses setelah retry: %v", sum.Errors)
	}
	if len(sum.Articles) != 4 { // 2 URL x 2 item
		t.Fatalf("jumlah artikel salah: %d", len(sum.Articles))
	}
	if logs != 2 {
		t.Fatalf("logging harus mencatat 1x per URL, dapat %d", logs)
	}
}

func TestScrapeAllReportsFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusForbidden)
	}))
	defer srv.Close()

	fetch := Chain(HTTPFetcher(srv.Client(), "uji"), WithRetry(2, time.Millisecond))
	sum := ScrapeAll(context.Background(), fetch, 2, []string{srv.URL + "?q=a", srv.URL + "?q=b"})
	if len(sum.Articles) != 0 || len(sum.Errors) != 2 {
		t.Fatalf("hasil salah: %d artikel, %d error", len(sum.Articles), len(sum.Errors))
	}
	if !strings.Contains(sum.Errors[0].Error(), "403") {
		t.Fatalf("error harus memuat kode HTTP: %v", sum.Errors[0])
	}
}
