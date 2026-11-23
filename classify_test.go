package main

import (
	"reflect"
	"testing"
	"time"
)

func TestNormalize(t *testing.T) {
	if got := normalize("Mahasiswa, TEWAS!  di Jalan-Raya"); got != " mahasiswa tewas di jalan raya " {
		t.Fatalf("normalize salah: %q", got)
	}
}

func TestIsRelevant(t *testing.T) {
	cases := []struct {
		title string
		want  bool
	}{
		{"Mahasiswa Tewas Kecelakaan di Jalan Raya", true},
		{"Seorang Mahasiswi Ditemukan Meninggal di Kamar Kos", true},
		{"Mahasiswa Berprestasi Raih Beasiswa", false},          // tidak ada kematian
		{"Dosen Meninggal Dunia Setelah Sakit", false},          // bukan mahasiswa
		{"Film Dokumenter Mahasiswa Tewas Jadi Sorotan", false}, // noise
	}
	for _, c := range cases {
		if got := IsRelevant(Article{Title: c.title}); got != c.want {
			t.Errorf("IsRelevant(%q) = %v, want %v", c.title, got, c.want)
		}
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		title string
		want  Category
	}{
		{"Mahasiswa Tewas Ditabrak Truk di Jalan Raya", CatLaluLintas},
		{"Mahasiswa Meninggal Kecelakaan Motor", CatLaluLintas},
		{"Mahasiswa Tewas Tenggelam di Sungai saat Berenang", CatTenggelam},
		{"Mahasiswa Meninggal saat Diksar Mapala", CatKegiatanKampus},
		{"Mahasiswa Tewas Dianiaya Senior", CatKekerasan},
		{"Mahasiswa Ditemukan Tewas Gantung Diri di Kos", CatBunuhDiri},
		{"Mahasiswi Meninggal Setelah Serangan Jantung", CatSakit},
		{"Mahasiswa Hilang di Gunung Ditemukan Meninggal Hipotermia", CatAlam},
		{"Mahasiswa Tewas Tersengat Listrik di Kos", CatKecelakaanLain},
		{"Mahasiswa Ditemukan Meninggal di Kamar Kos", CatLainnya},
		// "bus" harus kata utuh: "busuk" tidak boleh dianggap lalu lintas.
		{"Mahasiswa Ditemukan Meninggal, Jenazah Sudah Busuk", CatLainnya},
	}
	for _, c := range cases {
		if got := Classify(DefaultRules, c.title); got != c.want {
			t.Errorf("Classify(%q) = %q, want %q", c.title, got, c.want)
		}
	}
}

func TestWithCategoryDoesNotMutate(t *testing.T) {
	a := Article{Title: "x"}
	b := a.WithCategory(CatSakit)
	if a.Category != "" || b.Category != CatSakit {
		t.Fatalf("WithCategory harus membuat salinan: a=%q b=%q", a.Category, b.Category)
	}
}

func TestAnalyzePipeline(t *testing.T) {
	d := func(y int) time.Time { return time.Date(y, 5, 1, 0, 0, 0, 0, time.UTC) }
	input := []Article{
		{Title: "Mahasiswa Tewas Kecelakaan Motor", Published: d(2023)},
		{Title: "mahasiswa tewas kecelakaan motor!", Published: d(2024)}, // duplikat (setelah normalisasi)
		{Title: "Harga Cabai Naik", Published: d(2025)},                  // tidak relevan
		{Title: "Mahasiswa Meninggal Tenggelam di Pantai", Published: d(2025)},
	}
	snapshot := append([]Article(nil), input...)

	out := Analyze(DefaultRules)(input)

	if len(out) != 2 {
		t.Fatalf("harus tersisa 2 artikel, dapat %d: %+v", len(out), out)
	}
	if out[0].Published.Year() != 2025 || out[0].Category != CatTenggelam {
		t.Errorf("urutan/kategori salah: %+v", out[0])
	}
	if out[1].Category != CatLaluLintas {
		t.Errorf("kategori salah: %+v", out[1])
	}
	if !reflect.DeepEqual(input, snapshot) {
		t.Error("Analyze mengubah input (melanggar immutability)")
	}
}

func TestBuildReport(t *testing.T) {
	d := func(y int) time.Time { return time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC) }
	arts := []Article{
		{Category: CatLaluLintas, Published: d(2024), Source: "A"},
		{Category: CatLaluLintas, Published: d(2025), Source: "A"},
		{Category: CatTenggelam, Published: d(2025), Source: "B"},
		{Category: CatSakit, Source: "B"}, // tanpa tanggal
	}
	r := BuildReport(arts)
	if r.Total != 4 || r.ByCategory[0].Category != CatLaluLintas || r.ByCategory[0].Count != 2 {
		t.Fatalf("laporan per penyebab salah: %+v", r.ByCategory)
	}
	if r.ByCategory[0].Percent != 50 {
		t.Fatalf("persentase salah: %v", r.ByCategory[0].Percent)
	}
	wantYears := []Counted[int]{{2024, 1}, {2025, 2}}
	if !reflect.DeepEqual(r.ByYear, wantYears) {
		t.Fatalf("laporan per tahun salah: %+v", r.ByYear)
	}
	if got := RenderReport(r, nil); len(got) == 0 {
		t.Fatal("RenderReport kosong")
	}
	if got := RenderReport(BuildReport(nil), nil); got == "" {
		t.Fatal("RenderReport untuk data kosong tidak boleh string kosong")
	}
}
