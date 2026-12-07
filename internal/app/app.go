// Program: Skor Kesehatan Program Studi dari data publik PDDikti.
// Proyek akhir — Pemrograman Fungsional dengan Go.
//
// Alur (pipeline):
//
//	katalog dataset (rekursif) -> unduh XLSX [paralel + retry + rate-limit]
//	  -> agregasi per prodi -> dedupe -> saring cakupan -> skor -> peringkat
//	  -> ringkasan -> berkas (JSON/CSV) -> web (-serve)
//
// Efek samping dan orkestrasi aplikasi berada di package ini.
package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"mahasiswa-scraper/internal/analysis"
	"mahasiswa-scraper/internal/fp"
	"mahasiswa-scraper/internal/model"
	"mahasiswa-scraper/internal/report"
	"mahasiswa-scraper/internal/scraper"
	"mahasiswa-scraper/internal/web"
)

const (
	defaultBase  = "https://data.kemdiktisaintek.go.id"
	defaultBANPT = "https://www.banpt.or.id/direktori/model/dir_prodi/get_hasil_pencariannew.php"
	userAgent    = "ProyekAkhirPF-Go/1.0 (tugas kuliah Pemrograman Fungsional; skor kesehatan prodi)"
)

type Config struct {
	Scope    analysis.Scope
	Workers  int
	Retries  int
	Delay    time.Duration
	Timeout  time.Duration
	OutDir   string
	LoadPath string
	Serve    string
	BaseURL  string
	BANPTURL string
	UpdateAk bool
}

func parseFlags(args []string) (Config, error) {
	var (
		cfg    Config
		prodis string
	)
	fs := flag.NewFlagSet("prodi", flag.ContinueOnError)
	fs.StringVar(&cfg.Scope.Provinsi, "prov", "Jawa Timur", "filter provinsi (kosong = semua)")
	fs.StringVar(&cfg.Scope.Jenjang, "jenjang", "S1", "filter jenjang (kosong = semua)")
	fs.StringVar(&prodis, "prodi", "informatika,sistem informasi,ilmu komputer", "kata kunci nama prodi, pisah koma")
	fs.IntVar(&cfg.Workers, "workers", 4, "jumlah goroutine pekerja")
	fs.IntVar(&cfg.Retries, "retry", 3, "jumlah percobaan per permintaan")
	fs.DurationVar(&cfg.Delay, "delay", 700*time.Millisecond, "jeda minimal antar permintaan (jangan diturunkan)")
	fs.DurationVar(&cfg.Timeout, "timeout", 20*time.Second, "timeout per permintaan (unduhan XLSX besar diberi minimal 10 menit)")
	fs.StringVar(&cfg.OutDir, "out", "hasil", "folder keluaran")
	fs.StringVar(&cfg.LoadPath, "load", "", "analisis ulang dari mentah.json (tanpa internet)")
	fs.StringVar(&cfg.Serve, "serve", "", "alamat web, mis. 127.0.0.1:8080 (kosong = tanpa web)")
	fs.StringVar(&cfg.BaseURL, "base", defaultBase, "URL dasar portal data (untuk pengujian)")
	fs.BoolVar(&cfg.UpdateAk, "akreditasi", false, "dengan -load: ambil ulang akreditasi BAN-PT saja (butuh internet), lalu simpan mentah.json")
	fs.StringVar(&cfg.BANPTURL, "banpt", defaultBANPT, "URL data direktori akreditasi BAN-PT (untuk pengujian)")
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if cfg.Delay < 700*time.Millisecond {
		return cfg, fmt.Errorf("-delay minimal 700ms supaya sopan ke server (diberi %v)", cfg.Delay)
	}
	cfg.Scope.Keywords = parseKeywords(prodis)
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return cfg, nil
}

func parseKeywords(value string) []string {
	return fp.Filter(fp.Map(strings.Split(value, ","), strings.TrimSpace), func(s string) bool { return s != "" })
}

func Main(args []string) int {
	cfg, err := parseFlags(args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 2
	}
	if err := run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	return 0
}

func run(cfg Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	raw, err := collect(ctx, cfg)
	if err != nil {
		return err
	}

	ranked, ring := analyze(cfg, raw)
	fmt.Println(report.RenderRingkasan(ring))
	if err := writeReports(cfg, ranked, ring); err != nil {
		return err
	}

	if cfg.Serve == "" {
		return nil
	}
	scrape := func(ctx context.Context, options web.ScrapeRequest) ([]model.Prodi, report.Ringkasan, error) {
		webCfg := cfg
		webCfg.Scope = analysis.Scope{
			Provinsi: options.Provinsi,
			Jenjang:  options.Jenjang,
			Keywords: parseKeywords(options.Prodi),
		}
		webCfg.LoadPath = ""
		webCfg.UpdateAk = false

		raw, err := collect(ctx, webCfg)
		if err != nil {
			return nil, report.Ringkasan{}, err
		}
		return analyzeAndWrite(webCfg, raw)
	}
	srv := &http.Server{Addr: cfg.Serve, Handler: web.NewServer(ranked, ring, scrape), ReadHeaderTimeout: 10 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Shutdown(context.Background()) }()
	fmt.Printf("\nWeb: http://%s  (Ctrl+C untuk berhenti)\n", cfg.Serve)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func analyzeAndWrite(cfg Config, raw []model.Prodi) ([]model.Prodi, report.Ringkasan, error) {
	ranked, ring := analyze(cfg, raw)
	if err := writeReports(cfg, ranked, ring); err != nil {
		return nil, report.Ringkasan{}, err
	}
	return ranked, ring, nil
}

func analyze(cfg Config, raw []model.Prodi) ([]model.Prodi, report.Ringkasan) {
	ranked := analysis.Analyze(cfg.Scope, analysis.DefaultIndicators)(raw)
	ring := report.BuildRingkasan(ranked)
	return ranked, ring
}

func writeReports(cfg Config, ranked []model.Prodi, ring report.Ringkasan) error {
	files := []struct {
		name  string
		write func(string) error
	}{
		{"prodi.csv", func(p string) error { return report.WriteCSV(p, ranked) }},
		{"ringkasan.json", func(p string) error { return report.WriteJSON(p, ring) }},
	}
	for _, file := range files {
		path := filepath.Join(cfg.OutDir, file.name)
		if err := file.write(path); err != nil {
			return fmt.Errorf("gagal menulis %s: %w", path, err)
		}
		fmt.Println("  Tersimpan:", path)
	}
	return nil
}

// collect memilih sumber data: berkas lokal (-load), berkas lokal + akreditasi baru
// (-load -akreditasi), atau scraping online penuh.
func collect(ctx context.Context, cfg Config) ([]model.Prodi, error) {
	if cfg.LoadPath != "" && !cfg.UpdateAk {
		fmt.Println("Mode offline: membaca", cfg.LoadPath)
		return report.ReadProdi(cfg.LoadPath).Unwrap()
	}

	// Berkas XLSX sampai ±110 MB: -timeout yang cocok untuk halaman terlalu pendek untuk unduhan.
	timeout := max(cfg.Timeout, 10*time.Minute)
	fetch := scraper.Chain(
		scraper.HTTPFetcher(&http.Client{Timeout: timeout}, userAgent),
		scraper.WithLogging(func(format string, args ...any) { fmt.Printf(format+"\n", args...) }),
		scraper.WithRetry(cfg.Retries, 1500*time.Millisecond),
		scraper.WithRateLimit(cfg.Delay),
	)
	// Akreditasi dulu (satu berkas ±1 MB): kalau gagal, tidak perlu menunggu unduhan besar.
	aks, err := fp.Then(fetch(ctx, cfg.BANPTURL), scraper.ParseBANPT).Unwrap()
	if err != nil {
		return nil, fmt.Errorf("gagal mengambil akreditasi BAN-PT: %w", err)
	}
	var ps []model.Prodi
	if cfg.LoadPath != "" {
		fmt.Println("Membaca", cfg.LoadPath, "(data dosen/mahasiswa tidak diunduh ulang)")
		ps, err = report.ReadProdi(cfg.LoadPath).Unwrap()
	} else {
		fmt.Printf("Mengambil dataset dari %s (%d worker, jeda %v)...\n", cfg.BaseURL, cfg.Workers, cfg.Delay)
		ps, err = scraper.Collect(ctx, fetch, cfg.BaseURL, cfg.Workers, analysis.InScope(cfg.Scope)).Unwrap()
	}
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, errors.New("tidak ada prodi yang cocok dengan cakupan")
	}
	ps = fp.Map(ps, scraper.WithAkreditasi(aks))
	found := len(fp.Filter(ps, func(p model.Prodi) bool { return p.Akreditasi != "" }))
	fmt.Printf("Selesai: %d prodi, akreditasi ditemukan untuk %d.\n", len(ps), found)

	rawPath := filepath.Join(cfg.OutDir, "mentah.json")
	if err := report.WriteJSON(rawPath, ps); err != nil {
		return nil, fmt.Errorf("gagal menyimpan %s: %w", rawPath, err)
	}
	return ps, nil
}
