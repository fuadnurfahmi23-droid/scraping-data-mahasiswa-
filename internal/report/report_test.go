package report

import (
	"math"
	"reflect"
	"testing"

	"mahasiswa-scraper/internal/analysis"
	"mahasiswa-scraper/internal/fp"
	"mahasiswa-scraper/internal/model"
)

func healthyProgram(name string) model.Prodi {
	return model.Prodi{
		KodePT: "1", NamaPT: "PT " + name, KodeProdi: "55201", Nama: name,
		Jenjang: "S1", Provinsi: "Jawa Timur", Mahasiswa: 180, DosenTetap: 12,
	}
}

func TestBuildRingkasan(t *testing.T) {
	ok := healthyProgram("A")
	ok.Kelompok, ok.TahunData = "PTN", 2025
	bad := healthyProgram("B")
	bad.Kelompok, bad.Mahasiswa = "PTS", 1200
	ps := analysis.Analyze(analysis.Scope{}, analysis.DefaultIndicators)(
		[]model.Prodi{ok, bad, {Nama: "kosong", Kelompok: "PTS"}},
	)
	r := BuildRingkasan(ps)
	if r.JumlahProdi != 3 || r.DataTidakLengkap != 1 || r.TahunData != 2025 {
		t.Errorf("ringkasan salah: %+v", r)
	}
	if math.Abs(r.RataRataSkor-(100+60+0)/3.0) >= 1e-9 {
		t.Errorf("rata-rata salah: %v", r.RataRataSkor)
	}
	if r.PerKelompok[0] != (fp.Counted[string]{"PTS", 2}) {
		t.Errorf("sebaran kelompok salah: %+v", r.PerKelompok)
	}
	wantPredicates := []fp.Counted[string]{
		{"Unggul", 1}, {"Baik Sekali", 0}, {"Baik", 1}, {"Kurang", 0}, {"Data kosong", 1},
	}
	if !reflect.DeepEqual(r.PerPredikat, wantPredicates) {
		t.Errorf("PerPredikat = %+v", r.PerPredikat)
	}
	if want := []fp.Counted[string]{{"Tidak ditemukan", 3}}; !reflect.DeepEqual(r.PerAkreditasi, want) {
		t.Errorf("PerAkreditasi = %+v", r.PerAkreditasi)
	}

	accreditations := BuildRingkasan([]model.Prodi{
		{Akreditasi: "Baik"}, {}, {Akreditasi: "Unggul"}, {Akreditasi: "Aneh"}, {Akreditasi: "Baik"},
	}).PerAkreditasi
	wantAccreditations := []fp.Counted[string]{
		{"Unggul", 1}, {"Baik", 2}, {"Aneh", 1}, {"Tidak ditemukan", 1},
	}
	if !reflect.DeepEqual(accreditations, wantAccreditations) {
		t.Errorf("urutan akreditasi salah: %+v", accreditations)
	}
	if BuildRingkasan(nil).RataRataSkor != 0 {
		t.Error("ringkasan kosong tidak boleh NaN")
	}
}
