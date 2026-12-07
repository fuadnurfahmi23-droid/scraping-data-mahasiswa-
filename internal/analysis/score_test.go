package analysis

import (
	"reflect"
	"strings"
	"testing"

	"mahasiswa-scraper/internal/fp"
)

func sehat(nama string) Prodi { // RMD 15, PDTT 0%, NDTPS 12 -> semua skor 100
	return Prodi{KodePT: "1", NamaPT: "PT " + nama, KodeProdi: "55201", Nama: nama, Jenjang: "S1", Provinsi: "Jawa Timur",
		Mahasiswa: 180, DosenTetap: 12}
}

func TestScoreProdi(t *testing.T) {
	score := ScoreProdi(DefaultIndicators)

	s := score(sehat("Informatika")).Skor
	if !near(s.Total, 100) || s.Predikat != "Unggul" || s.DataTidakLengkap || len(s.Detail) != 3 {
		t.Errorf("prodi sehat salah: %+v", s)
	}

	// RMD = 100 -> indikator rasio skor 0, dua lainnya 100.
	p := sehat("A")
	p.Mahasiswa = 1200
	s = score(p).Skor
	if s.Detail[0].Skor != 0 || !strings.Contains(s.Detail[0].Nama, "Rasio") {
		t.Errorf("RMD tinggi harus skor 0: %+v", s)
	}
	if !near(s.Total, (0.4*0+0.3*100+0.3*100)/1.0) {
		t.Errorf("total berbobot salah: %v", s.Total)
	}

	// Dosen tetap 0, ada DTT: rasio Err (data tidak lengkap), sisanya valid.
	p = Prodi{Nama: "B", Mahasiswa: 100, DosenTidakTetap: 5}
	s = score(p).Skor
	if !s.DataTidakLengkap || s.Detail[0].Error == "" {
		t.Errorf("rasio harus ditandai tidak valid: %+v", s)
	}
	if !near(s.Total, 0) {
		t.Errorf("total hanya dari indikator valid (semua 0): %v", s.Total)
	}

	// Semua indikator gagal: total 0 dan data tidak lengkap. Tidak panic.
	s = score(Prodi{Nama: "kosong"}).Skor
	if s.Total != 0 || s.Predikat != "Data kosong" || !s.DataTidakLengkap {
		t.Errorf("prodi tanpa data salah: %+v", s)
	}
}

func TestScoreProdiWeightsAreData(t *testing.T) {
	inds := []Indicator{
		{Name: "a", Weight: 3, Measure: func(Prodi) fp.Result[float64] { return fp.Ok(1.0) }, Scale: func(float64) float64 { return 100 }},
		{Name: "b", Weight: 1, Measure: func(Prodi) fp.Result[float64] { return fp.Ok(1.0) }, Scale: func(float64) float64 { return 0 }},
	}
	if s := ScoreProdi(inds)(Prodi{}).Skor; !near(s.Total, 75) {
		t.Errorf("rata-rata berbobot 3:1 harus 75: %+v", s)
	}
}

func TestScoreDoesNotMutateInput(t *testing.T) {
	in := []Prodi{sehat("Z"), sehat("A")}
	in[0].Mahasiswa = 1200
	before := append([]Prodi(nil), in...)
	out := Analyze(Scope{}, DefaultIndicators)(in)
	if !reflect.DeepEqual(in, before) {
		t.Error("Analyze mengubah slice input")
	}
	if in[0].Skor.Detail != nil {
		t.Error("WithScore harus menyalin, bukan mengubah aslinya")
	}
	if out[0].Nama != "A" || out[1].Nama != "Z" {
		t.Errorf("peringkat salah: %s, %s", out[0].Nama, out[1].Nama)
	}
}

func TestRankStable(t *testing.T) {
	a, b, c := sehat("Sistem Informasi"), sehat("Informatika"), sehat("Ilmu Komputer")
	a.NamaPT, b.NamaPT, c.NamaPT = "PT B", "PT A", "PT A"
	out := rankByScore(fp.Map([]Prodi{a, b, c}, ScoreProdi(DefaultIndicators)))
	got := fp.Map(out, func(p Prodi) string { return p.NamaPT + "/" + p.Nama })
	want := []string{"PT A/Ilmu Komputer", "PT A/Informatika", "PT B/Sistem Informasi"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("urutan seri harus menurut nama PT lalu prodi: %v", got)
	}
}

func TestAnalyzeScopeAndDedupe(t *testing.T) {
	jatim := sehat("Teknik Informatika")
	dup := jatim
	dup.Nama = " teknik  informatika " // kunci sama setelah normalisasi
	jateng := sehat("Informatika")
	jateng.Provinsi = "Jawa Tengah"
	d3 := sehat("Sistem Informasi")
	d3.Jenjang = "D3"
	lain := sehat("Manajemen")

	out := Analyze(Scope{Provinsi: "jawa timur", Jenjang: "S1", Keywords: []string{"Informatika", "sistem informasi"}},
		DefaultIndicators)([]Prodi{jatim, dup, jateng, d3, lain})
	if len(out) != 1 || out[0].Nama != "Teknik Informatika" || out[0].Skor.Detail == nil {
		t.Fatalf("hasil Analyze salah: %+v", out)
	}
}
