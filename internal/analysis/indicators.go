package analysis

// indicators.go — indikator mutu prodi. Semua fungsi di sini PURE.
//
// Ambang & kurva skor adalah DATA (titik-titik Curve), bukan angka ajaib di
// dalam fungsi. Sumber: Lampiran 4 PerBAN-PT No. 15 Tahun 2022, Matriks
// Penilaian IAPS LAMSAMA 1.0 (butir A.4.4 kecukupan DTPS, butir 13 rasio
// mahasiswa/DTPS kelompok Sains & Terapan, butir 17 dosen tidak tetap).
// Dicek 2026-12-07. Skor instrumen 0..4 diubah ke 0..100 (x25).

import (
	"errors"
	"fmt"

	"mahasiswa-scraper/internal/fp"
	"mahasiswa-scraper/internal/model"
)

// Point = satu titik kurva (nilai ukuran -> skor 0..100).
type Point struct{ X, Score float64 }

// Curve = kurva linear sepotong-sepotong. Titik dengan X sama = lompatan:
// nilai tepat di X itu masih ikut potongan kiri.
type Curve []Point

// Scale mengubah kurva menjadi fungsi (closure yang menangkap c).
func (c Curve) Scale() func(float64) float64 {
	return func(x float64) float64 {
		if x <= c[0].X {
			return c[0].Score
		}
		for i := 0; i+1 < len(c); i++ {
			a, b := c[i], c[i+1]
			if x <= b.X {
				return a.Score + (x-a.X)/(b.X-a.X)*(b.Score-a.Score)
			}
		}
		return c[len(c)-1].Score
	}
}

// Indicator = data + fungsi. Measure mengambil ukuran mentah dari Prodi
// (atau Err bila datanya tidak valid), Scale mengubahnya ke skor 0..100.
type Indicator struct {
	Name    string
	Weight  float64
	Measure func(model.Prodi) fp.Result[float64]
	Scale   func(float64) float64
}

// Eval = Measure lalu Scale, dirangkai dengan Then (error diteruskan, tanpa panic).
func (ind Indicator) Eval(p model.Prodi) fp.Result[float64] {
	return fp.Then(ind.Measure(p), func(v float64) fp.Result[float64] { return fp.Ok(ind.Scale(v)) })
}

var (
	errNoDosenTetap = errors.New("dosen tetap = 0, rasio tidak terdefinisi")
	errNoDosen      = errors.New("data dosen kosong")
)

// --- Ukuran (Measure) ---

// RasioMhsDosen: RMD = NM / NDTPS.
func RasioMhsDosen(p model.Prodi) fp.Result[float64] {
	if p.DosenTetap <= 0 {
		return fp.Err[float64](errNoDosenTetap)
	}
	if p.Mahasiswa < 0 {
		return fp.Err[float64](fmt.Errorf("jumlah mahasiswa negatif: %d", p.Mahasiswa))
	}
	return fp.Ok(float64(p.Mahasiswa) / float64(p.DosenTetap))
}

// PersenDTT: PDTT = NDTT / (NDT + NDTT) x 100%.
func PersenDTT(p model.Prodi) fp.Result[float64] {
	total := p.DosenTetap + p.DosenTidakTetap
	if total <= 0 {
		return fp.Err[float64](errNoDosen)
	}
	return fp.Ok(float64(p.DosenTidakTetap) / float64(total) * 100)
}

// JumlahDosenTetap: NDTPS. Kalau tidak ada dosen sama sekali, anggap data kosong
// (lebih mungkin belum dilaporkan daripada benar-benar nol).
func JumlahDosenTetap(p model.Prodi) fp.Result[float64] {
	if p.DosenTetap+p.DosenTidakTetap <= 0 {
		return fp.Err[float64](errNoDosen)
	}
	return fp.Ok(float64(p.DosenTetap))
}

// --- Kurva skor (data) ---

var (
	// Butir 13 (Sains & Terapan): RMD<10 -> 4*RMD/10; 10..20 -> 4; 20..30 turun ke 0; >30 -> 0.
	CurveRMD = Curve{{0, 0}, {10, 100}, {20, 100}, {30, 0}}
	// Butir 17: PDTT<=10% -> 4; 10..40% -> (14-20*PDTT)/3 (4 ke 2); >40% -> 0.
	CurvePDTT = Curve{{10, 100}, {40, 50}, {40, 0}}
	// Butir A.4.4: NDTPS<3 -> 0; 3..12 -> (2N+12)/9 (2 ke 4); >=12 -> 4.
	// Lompatan di 3: titik {2,0} aman karena jumlah dosen selalu bilangan bulat.
	CurveNDTPS = Curve{{2, 0}, {3, 50}, {12, 100}}
)

// Band = batas bawah skor (0..100) untuk satu predikat.
type Band struct {
	Min   float64
	Label string
}

// PredikatBands meminjam rentang Nilai Akreditasi IAPS 4.0 BAN-PT (skala 0..400):
// Unggul >= 361, Baik Sekali 301..360, Baik 200..300. Skor kita x4 = skala yang sama.
// Di bawah 200 diberi "Kurang", BUKAN "Tidak Terakreditasi": itu wewenang BAN-PT.
// Syarat perlu peringkat (mis. SPMI) tidak bisa dicek dari data, jadi diabaikan.
var PredikatBands = []Band{{361.0 / 4, "Unggul"}, {301.0 / 4, "Baik Sekali"}, {200.0 / 4, "Baik"}, {0, "Kurang"}}

// Predikat (pure): label band pertama yang batas bawahnya terlampaui.
func Predikat(total float64) string {
	b, _ := fp.FindFirst(PredikatBands, func(b Band) bool { return total >= b.Min })
	return b.Label
}

// DefaultIndicators = daftar indikator sebagai DATA (slice berisi fungsi).
// Bobot bisa diubah di sini tanpa menyentuh logika skor.
var DefaultIndicators = []Indicator{
	{Name: "Rasio mahasiswa : dosen tetap", Weight: 0.4, Measure: RasioMhsDosen, Scale: CurveRMD.Scale()},
	{Name: "Persen dosen tidak tetap", Weight: 0.3, Measure: PersenDTT, Scale: CurvePDTT.Scale()},
	{Name: "Jumlah dosen tetap", Weight: 0.3, Measure: JumlahDosenTetap, Scale: CurveNDTPS.Scale()},
}
