package model

import "strings"

// model.go — tipe data domain: program studi (prodi) dan skornya.
//
// Hanya data tingkat institusi/prodi. TIDAK ADA data perorangan
// (nama dosen/mahasiswa, NIDN, NIM): sumbernya pun sudah berupa agregat.

// Prodi = satu program studi beserta angka-angka dari dataset PDDikti.
// Field Skor diisi oleh pipeline (score.go), bukan oleh scraper.
type Prodi struct {
	KodePT    string `json:"kode_pt"`
	NamaPT    string `json:"nama_pt"`
	Kelompok  string `json:"kelompok"` // PTN, PTS, PTA, ...
	KodeProdi string `json:"kode_prodi"`
	Nama      string `json:"nama"`
	Jenjang   string `json:"jenjang"`
	Provinsi  string `json:"provinsi"`
	Kabupaten string `json:"kabupaten"`
	// Akreditasi = peringkat terbaru dari direktori BAN-PT ("" = tidak ditemukan).
	Akreditasi string `json:"akreditasi"`

	// Mahasiswa = jumlah mahasiswa TERDAFTAR (dataset tidak memuat status
	// aktif per prodi), jadi dipakai sebagai pendekatan mahasiswa aktif.
	Mahasiswa       int `json:"mahasiswa"`
	DosenTetap      int `json:"dosen_tetap"`
	DosenTidakTetap int `json:"dosen_tidak_tetap"`
	Maba            int `json:"maba"`    // mahasiswa baru pada TahunData
	Lulusan         int `json:"lulusan"` // lulusan pada TahunData
	TahunData       int `json:"tahun_data"`

	Skor Score `json:"skor"`
}

// Score = hasil penilaian satu prodi.
type Score struct {
	Total            float64          `json:"total"`    // 0..100, rata-rata berbobot indikator yang valid
	Predikat         string           `json:"predikat"` // Unggul / Baik Sekali / Baik / Kurang (bukan akreditasi resmi)
	Detail           []IndicatorScore `json:"detail"`
	DataTidakLengkap bool             `json:"data_tidak_lengkap"`
}

// IndicatorScore = nilai satu indikator; Error terisi bila datanya tidak valid.
type IndicatorScore struct {
	Nama  string  `json:"nama"`
	Nilai float64 `json:"nilai"` // ukuran mentah, mis. rasio 25.3
	Skor  float64 `json:"skor"`  // 0..100
	Error string  `json:"error,omitempty"`
}

// Key = identitas unik prodi. Kode prodi saja tidak unik (55201 = Informatika
// di banyak kampus), dan PSDKU berbagi kode dengan kampus utama, jadi namanya ikut.
func (p Prodi) Key() string { return p.KodePT + "|" + p.KodeProdi + "|" + NormalizeName(p.Nama) }

// WithScore — immutability: receiver berupa nilai (salinan), jadi aslinya tidak berubah.
func (p Prodi) WithScore(s Score) Prodi { p.Skor = s; return p }

// NormalizeName lowercases a name and collapses runs of whitespace.
func NormalizeName(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
