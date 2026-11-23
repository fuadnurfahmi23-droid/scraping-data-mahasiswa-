package main

// report.go — statistik dan tampilan laporan.
// BuildReport & RenderReport adalah fungsi murni (mengembalikan nilai/string);
// pencetakan ke layar dan penulisan file hanya terjadi di tepi program (main.go
// dan fungsi Write* di bawah). Prinsip: "pure core, impure shell".

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Report struct {
	Total      int               `json:"total"`
	ByCategory []CategoryStat    `json:"per_penyebab"`
	ByYear     []Counted[int]    `json:"per_tahun"`
	TopSources []Counted[string] `json:"sumber_teratas"`
}

type CategoryStat struct {
	Category Category `json:"penyebab"`
	Count    int      `json:"jumlah"`
	Percent  float64  `json:"persen"`
}

// BuildReport (pure): ringkas []Article menjadi statistik.
func BuildReport(arts []Article) Report {
	total := len(arts)

	byCat := SortedBy(
		CountBy(arts, func(a Article) Category { return a.Category }),
		func(a, b Counted[Category]) bool { return a.Count > b.Count },
	)

	// Hanya artikel yang tanggalnya valid yang ikut hitungan per tahun.
	dated := Filter(arts, func(a Article) bool { return !a.Published.IsZero() })
	byYear := SortedBy(
		CountBy(dated, func(a Article) int { return a.Published.Year() }),
		func(a, b Counted[int]) bool { return a.Key < b.Key },
	)

	named := Filter(arts, func(a Article) bool { return a.Source != "" })
	topSources := SortedBy(
		CountBy(named, func(a Article) string { return a.Source }),
		func(a, b Counted[string]) bool { return a.Count > b.Count },
	)
	if len(topSources) > 5 {
		topSources = topSources[:5]
	}

	return Report{
		Total: total,
		ByCategory: Map(byCat, func(c Counted[Category]) CategoryStat {
			return CategoryStat{Category: c.Key, Count: c.Count, Percent: percent(c.Count, total)}
		}),
		ByYear:     byYear,
		TopSources: topSources,
	}
}

func percent(part, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(part) * 100 / float64(total)
}

// bar (pure): grafik batang teks, panjang proporsional terhadap nilai maksimum.
func bar(value, max, width int) string {
	if max == 0 || value == 0 {
		return ""
	}
	n := value * width / max
	if n == 0 {
		n = 1
	}
	return strings.Repeat("█", n)
}

// truncate (pure): potong berdasarkan rune supaya karakter Unicode tidak rusak.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// RenderReport (pure) menghasilkan teks laporan. `samples` = berita terbaru
// yang ditampilkan sebagai contoh (supaya pengguna bisa memverifikasi klasifikasi).
func RenderReport(r Report, samples []Article) string {
	var b strings.Builder
	line := strings.Repeat("═", 78)

	fmt.Fprintf(&b, "%s\n  LAPORAN BERITA KEMATIAN MAHASISWA — PENYEBAB (berdasarkan judul berita)\n%s\n", line, line)
	fmt.Fprintf(&b, "  Total berita relevan: %d\n\n", r.Total)

	if r.Total == 0 {
		b.WriteString("  Tidak ada berita yang lolos penyaringan.\n")
		return b.String()
	}

	maxCat := Reduce(r.ByCategory, 0, func(m int, c CategoryStat) int { return max(m, c.Count) })
	fmt.Fprintf(&b, "  %-48s %6s %7s\n", "Penyebab", "Jumlah", "Persen")
	fmt.Fprintf(&b, "  %s\n", strings.Repeat("─", 74))
	for _, c := range r.ByCategory {
		fmt.Fprintf(&b, "  %-48s %6d %6.1f%%  %s\n",
			truncate(string(c.Category), 48), c.Count, c.Percent, bar(c.Count, maxCat, 14))
	}

	if len(r.ByYear) > 0 {
		maxYear := Reduce(r.ByYear, 0, func(m int, y Counted[int]) int { return max(m, y.Count) })
		fmt.Fprintf(&b, "\n  Per tahun\n  %s\n", strings.Repeat("─", 74))
		for _, y := range r.ByYear {
			fmt.Fprintf(&b, "  %-6d %5d  %s\n", y.Key, y.Count, bar(y.Count, maxYear, 40))
		}
	}

	if len(r.TopSources) > 0 {
		fmt.Fprintf(&b, "\n  Sumber berita teratas\n  %s\n", strings.Repeat("─", 74))
		for _, s := range r.TopSources {
			fmt.Fprintf(&b, "  %-40s %5d\n", truncate(s.Key, 40), s.Count)
		}
	}

	if len(samples) > 0 {
		fmt.Fprintf(&b, "\n  Contoh berita terbaru (untuk memeriksa klasifikasi)\n  %s\n", strings.Repeat("─", 74))
		for _, a := range samples {
			date := "----------"
			if !a.Published.IsZero() {
				date = a.Published.Format("2006-01-02")
			}
			fmt.Fprintf(&b, "  %s  [%s]\n      %s\n", date, truncate(string(a.Category), 50), truncate(a.Title, 100))
		}
	}
	return b.String()
}

// ------------------------------------------------------------
// Efek samping (I/O) — sengaja dikumpulkan di sini, jauh dari fungsi murni.
// Semuanya mengembalikan error / Result, tidak ada panic.
// ------------------------------------------------------------

func ensureDir(path string) error { return os.MkdirAll(filepath.Dir(path), 0o755) }

// WriteJSON menyimpan nilai apa pun sebagai JSON berindentasi.
func WriteJSON(path string, v any) error {
	if err := ensureDir(path); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// ReadArticles membaca file JSON hasil scraping sebelumnya (mode offline -load).
func ReadArticles(path string) Result[[]Article] {
	return Try(func() ([]Article, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var arts []Article
		if err := json.Unmarshal(data, &arts); err != nil {
			return nil, fmt.Errorf("%s bukan JSON artikel yang valid: %w", path, err)
		}
		return arts, nil
	})
}

// WriteCSV menyimpan daftar berita. BOM UTF-8 ditambahkan agar Excel
// membaca huruf/tanda baca Indonesia dengan benar.
func WriteCSV(path string, arts []Article) error {
	if err := ensureDir(path); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	if _, err := f.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return err
	}
	w := csv.NewWriter(f)
	rows := append(
		[][]string{{"tanggal", "penyebab", "sumber", "judul", "url"}},
		Map(arts, func(a Article) []string {
			date := ""
			if !a.Published.IsZero() {
				date = a.Published.Format(time.DateOnly)
			}
			return []string{date, string(a.Category), a.Source, a.Title, a.URL}
		})...,
	)
	if err := w.WriteAll(rows); err != nil { // WriteAll sudah memanggil Flush
		return err
	}
	return w.Error()
}
