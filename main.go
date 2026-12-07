package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	defaultBase = "https://news.google.com/rss/search"
	userAgent   = "Mozilla/5.0 (compatible; ProyekAkhirGo/1.0; +riset-akademik)"
)

// Kata kunci pencarian bawaan. Bisa diganti lewat flag -terms.
var defaultTerms = []string{
	"mahasiswa meninggal",
	"mahasiswa tewas",
	"mahasiswi meninggal",
	"mahasiswa ditemukan tewas",
	"mahasiswa tewas kecelakaan",
	"mahasiswa tewas tenggelam",
	"mahasiswa meninggal diksar",
	"mahasiswa dianiaya tewas",
	"mahasiswa meninggal sakit",
	"mahasiswa bunuh diri",
}

type Config struct {
	Topic    string
	From, To int
	Terms    []string
	Workers  int
	Retries  int
	Delay    time.Duration
	Timeout  time.Duration
	OutDir   string
	Show     int
	LoadPath string
	BaseURL  string
}

func parseFlags(args []string) (Config, error) {
	now := time.Now().Year()
	var (
		cfg   Config
		terms string
	)
	fs := flag.NewFlagSet("scraper", flag.ContinueOnError)
	fs.StringVar(&cfg.Topic, "topic", "mahasiswa", "topik scraping: mahasiswa | banjir-jember")
	fs.IntVar(&cfg.From, "from", now-3, "tahun awal pencarian")
	fs.IntVar(&cfg.To, "to", now, "tahun akhir pencarian")
	fs.StringVar(&terms, "terms", "", "kata kunci dipisah koma (kosong = bawaan topik)")
	fs.IntVar(&cfg.Workers, "workers", 4, "jumlah goroutine pekerja")
	fs.IntVar(&cfg.Retries, "retry", 3, "jumlah percobaan per permintaan")
	fs.DurationVar(&cfg.Delay, "delay", 700*time.Millisecond, "jeda minimal antar permintaan")
	fs.DurationVar(&cfg.Timeout, "timeout", 20*time.Second, "timeout per permintaan")
	fs.StringVar(&cfg.OutDir, "out", "hasil", "folder keluaran")
	fs.IntVar(&cfg.Show, "show", 8, "jumlah contoh berita yang ditampilkan")
	fs.StringVar(&cfg.LoadPath, "load", "", "analisis ulang dari file mentah.json (tanpa internet)")
	fs.StringVar(&cfg.BaseURL, "base", defaultBase, "URL dasar RSS (untuk pengujian)")
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if cfg.From > cfg.To {
		return cfg, fmt.Errorf("-from (%d) tidak boleh lebih besar dari -to (%d)", cfg.From, cfg.To)
	}

	strategy, err := ResolveTopic(cfg.Topic).Unwrap()
	if err != nil {
		return cfg, err
	}

	cfg.Terms = strategy.DefaultTerms
	if strings.TrimSpace(terms) != "" {
		cfg.Terms = Filter(Map(strings.Split(terms, ","), strings.TrimSpace),
			func(s string) bool { return s != "" })
	}
	return cfg, nil
}

func main() {
	cfg, err := parseFlags(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(2)
	}
	if err := run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// run adalah "cangkang" yang kotor: di sinilah efek samping dikendalikan.
func run(cfg Config) error {
	strategy, err := ResolveTopic(cfg.Topic).Unwrap()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// 1) Ambil data mentah (jaringan ATAU file).
	raw, err := collect(ctx, cfg, strategy)
	if err != nil {
		return err
	}

	// 2) Inti yang MURNI: analisis & statistik sesuai topik.
	articles := AnalyzeTopic(strategy)(raw)
	report := BuildReport(articles)

	// 3) Tampilkan & simpan.
	fmt.Println(RenderReport(report, take(articles, cfg.Show)))

	if strategy.Name == "banjir-jember" {
		printDistrictSummary(SummarizeJemberDistricts(articles))
	}

	files := []struct {
		name  string
		write func(string) error
	}{
		{strategy.CSVFile, func(p string) error { return WriteCSV(p, articles) }},
		{"ringkasan.json", func(p string) error { return WriteJSON(p, report) }},
	}
	for _, f := range files {
		path := filepath.Join(cfg.OutDir, f.name)
		if err := f.write(path); err != nil {
			return fmt.Errorf("gagal menulis %s: %w", path, err)
		}
		fmt.Println("  Tersimpan:", path)
	}
	return nil
}

func printDistrictSummary(counts map[string]int) {
	if len(counts) == 0 {
		return
	}
	fmt.Println("Sebaran berita banjir per kecamatan di Kabupaten Jember:")
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("  - %-15s : %d berita\n", strings.ToUpper(k[:1])+k[1:], counts[k])
	}
	fmt.Println()
}

// collect memilih sumber data: file lokal (-load) atau scraping online.
func collect(ctx context.Context, cfg Config, strategy TopicStrategy) ([]Article, error) {
	if cfg.LoadPath != "" {
		fmt.Println("Mode offline: membaca", cfg.LoadPath)
		return ReadArticles(cfg.LoadPath).Unwrap()
	}

	queries := BuildQueries(cfg.Terms, YearRange(cfg.From, cfg.To))
	urls := Map(queries, func(q Query) string { return FeedURL(cfg.BaseURL, q) })

	fmt.Printf("Scraping [%s] %d kueri (%d kata kunci x tahun %d–%d), %d worker...\n",
		strategy.Name, len(urls), len(cfg.Terms), cfg.From, cfg.To, cfg.Workers)

	fetch := Chain(
		HTTPFetcher(&http.Client{Timeout: cfg.Timeout}, userAgent),
		WithLogging(func(format string, args ...any) { fmt.Printf(format+"\n", args...) }),
		WithRetry(cfg.Retries, 1500*time.Millisecond),
		WithRateLimit(cfg.Delay),
	)

	summary := ScrapeAll(ctx, fetch, cfg.Workers, urls)
	fmt.Printf("\nSelesai: %d berita mentah, %d kueri gagal.\n", len(summary.Articles), len(summary.Errors))

	if len(summary.Articles) == 0 {
		if len(summary.Errors) > 0 {
			return nil, fmt.Errorf("semua permintaan gagal (cek koneksi internet); contoh error: %w", summary.Errors[0])
		}
		return nil, errors.New("tidak ada berita yang diperoleh")
	}

	rawPath := filepath.Join(cfg.OutDir, strategy.RawFile)
	if err := WriteJSON(rawPath, summary.Articles); err != nil {
		return nil, fmt.Errorf("gagal menyimpan %s: %w", rawPath, err)
	}
	return summary.Articles, nil
}

// take (pure): n elemen pertama, tanpa mengubah slice asli.
func take[T any](xs []T, n int) []T {
	if n < 0 {
		n = 0
	}
	if n > len(xs) {
		n = len(xs)
	}
	return append([]T(nil), xs[:n]...)
}
