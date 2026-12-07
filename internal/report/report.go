package report

// report.go — ringkasan (pure) + tulis/baca berkas (impure, hanya fungsi Write*/Read*).

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"mahasiswa-scraper/internal/analysis"
	"mahasiswa-scraper/internal/fp"
	"mahasiswa-scraper/internal/model"
)

// Ringkasan = statistik untuk CLI dan endpoint /api/ringkasan.
type Ringkasan struct {
	JumlahProdi      int                  `json:"jumlah_prodi"`
	RataRataSkor     float64              `json:"rata_rata_skor"`
	DataTidakLengkap int                  `json:"data_tidak_lengkap"`
	TahunData        int                  `json:"tahun_data"`
	PerAkreditasi    []fp.Counted[string] `json:"per_akreditasi"` // urutan: AkreditasiOrder, lalu sisanya
	PerPredikat      []fp.Counted[string] `json:"per_predikat"`   // urutan: Unggul, Baik Sekali, Baik, Kurang, Data kosong
	PerKelompok      []fp.Counted[string] `json:"per_kelompok"`
	PerKabupaten     []fp.Counted[string] `json:"per_kabupaten"`
	Sumber           string               `json:"sumber"`
}

const sumberData = "akreditasi: direktori prodi BAN-PT (banpt.or.id); data prodi & dosen: Portal Data Kemdiktisaintek " +
	"(dataset PDDikti 2025); ambang skor: Lampiran 4 PerBAN-PT No. 15/2022 (IAPS LAMSAMA 1.0)"

// BuildRingkasan (pure) dari prodi yang sudah dinilai & diperingkat.
func BuildRingkasan(ps []model.Prodi) Ringkasan {
	avg := 0.0
	if len(ps) > 0 {
		avg = fp.Reduce(ps, 0.0, func(acc float64, p model.Prodi) float64 { return acc + p.Skor.Total }) / float64(len(ps))
	}
	byCount := func(a, b fp.Counted[string]) bool { return a.Count > b.Count }
	return Ringkasan{
		JumlahProdi:      len(ps),
		RataRataSkor:     avg,
		DataTidakLengkap: len(fp.Filter(ps, func(p model.Prodi) bool { return p.Skor.DataTidakLengkap })),
		TahunData:        fp.Reduce(ps, 0, func(acc int, p model.Prodi) int { return max(acc, p.TahunData) }),
		PerAkreditasi:    fp.SortedBy(fp.CountBy(ps, akreditasiLabel), func(a, b fp.Counted[string]) bool { return akRank(a.Key) < akRank(b.Key) }),
		PerPredikat:      perPredikat(ps),
		PerKelompok:      fp.SortedBy(fp.CountBy(ps, func(p model.Prodi) string { return orDash(p.Kelompok) }), byCount),
		PerKabupaten:     fp.SortedBy(fp.CountBy(ps, func(p model.Prodi) string { return orDash(p.Kabupaten) }), byCount),
		Sumber:           sumberData,
	}
}

// perPredikat: jumlah per predikat dalam urutan tetap, termasuk yang nol.
func perPredikat(ps []model.Prodi) []fp.Counted[string] {
	labels := append(fp.Map(analysis.PredikatBands, func(b analysis.Band) string { return b.Label }), "Data kosong")
	return fp.Map(labels, func(l string) fp.Counted[string] {
		return fp.Counted[string]{l, len(fp.Filter(ps, func(p model.Prodi) bool { return p.Skor.Predikat == l }))}
	})
}

// AkreditasiOrder = urutan tampilan peringkat, terbaik dulu (sistem baru dan lama berdampingan).
var AkreditasiOrder = []string{"Unggul", "Terakreditasi Unggul", "A", "Baik Sekali", "B", "Baik", "C",
	"Terakreditasi", "Terakreditasi Pertama", "Terakreditasi Sementara", "Tidak Terakreditasi", "Tidak ditemukan"}

func akreditasiLabel(p model.Prodi) string {
	if p.Akreditasi == "" {
		return "Tidak ditemukan"
	}
	return p.Akreditasi
}

// akRank: posisi di AkreditasiOrder; label tak dikenal ditaruh sebelum "Tidak ditemukan".
func akRank(label string) int {
	for i, l := range AkreditasiOrder {
		if l == label {
			return 2 * i
		}
	}
	return 2*len(AkreditasiOrder) - 3 // tepat sebelum "Tidak ditemukan" (2*(len-1))
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// RenderRingkasan (pure) membuat teks untuk layar.
func RenderRingkasan(r Ringkasan) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n=== PRODI & AKREDITASI (data %d) ===\n", r.TahunData)
	fmt.Fprintf(&b, "Prodi: %d | data dosen tidak lengkap: %d\n\nAkreditasi:\n", r.JumlahProdi, r.DataTidakLengkap)
	for _, c := range r.PerAkreditasi {
		fmt.Fprintf(&b, "  %-24s %4d\n", c.Key, c.Count)
	}
	return b.String()
}

// ------------------------------------------------------------
// Efek samping: berkas
// ------------------------------------------------------------

func ensureDir(path string) error { return os.MkdirAll(filepath.Dir(path), 0o755) }

// WriteJSON menyimpan nilai apa pun sebagai JSON rapi.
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

// ReadProdi membaca mentah.json (hasil scraping sebelum skor).
func ReadProdi(path string) fp.Result[[]model.Prodi] {
	return fp.Try(func() ([]model.Prodi, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var ps []model.Prodi
		if err := json.Unmarshal(data, &ps); err != nil {
			return nil, fmt.Errorf("%s bukan JSON prodi yang valid: %w", path, err)
		}
		return ps, nil
	})
}

// WriteCSV menulis tabel peringkat (dengan BOM agar Excel membaca UTF-8).
func WriteCSV(path string, ps []model.Prodi) error {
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
	itoa := strconv.Itoa
	rows := [][]string{{"peringkat", "predikat_skor", "skor", "data_tidak_lengkap", "nama_pt", "kelompok", "kode_pt",
		"kode_prodi", "prodi", "jenjang", "kabupaten", "akreditasi", "mahasiswa", "dosen_tetap", "dosen_tidak_tetap", "maba", "lulusan"}}
	for i, p := range ps {
		rows = append(rows, []string{itoa(i + 1), p.Skor.Predikat, strconv.FormatFloat(p.Skor.Total, 'f', 1, 64),
			strconv.FormatBool(p.Skor.DataTidakLengkap),
			p.NamaPT, p.Kelompok, p.KodePT, p.KodeProdi, p.Nama, p.Jenjang, p.Kabupaten, akreditasiLabel(p),
			itoa(p.Mahasiswa), itoa(p.DosenTetap), itoa(p.DosenTidakTetap), itoa(p.Maba), itoa(p.Lulusan)})
	}
	w := csv.NewWriter(f)
	if err := w.WriteAll(rows); err != nil { // WriteAll sudah memanggil Flush
		return err
	}
	return w.Error()
}
