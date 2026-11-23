package main

import "time"

// Category = penyebab kematian (hasil klasifikasi).
type Category string

const (
	CatBunuhDiri      Category = "Dugaan bunuh diri"
	CatKekerasan      Category = "Kekerasan / penganiayaan"
	CatKecelakaanLain Category = "Kebakaran, keracunan, listrik & kecelakaan lain"
	CatLaluLintas     Category = "Kecelakaan lalu lintas"
	CatTenggelam      Category = "Tenggelam / hanyut"
	CatKegiatanKampus Category = "Kegiatan kampus (diksar, ospek, KKN, UKM)"
	CatAlam           Category = "Alam (pendakian, longsor, banjir, dll.)"
	CatSakit          Category = "Sakit / masalah kesehatan"
	CatLainnya        Category = "Belum diketahui / lainnya"
)

// Article = satu berita hasil scraping.
//
// Sengaja DIPASSING SEBAGAI NILAI (bukan pointer) dan tidak punya method
// yang mengubah dirinya. Untuk "mengubah", buat salinan baru (WithCategory).
// Itulah penerapan immutability di program ini.
//
// Catatan privasi: program TIDAK mengekstrak nama korban; yang disimpan hanya
// judul berita publik, sumber, tanggal, dan tautan.
type Article struct {
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Source    string    `json:"source"`
	Published time.Time `json:"published"`
	Category  Category  `json:"category,omitempty"`
}

// WithCategory mengembalikan SALINAN Article dengan kategori baru.
// Receiver bertipe nilai, jadi objek aslinya tidak pernah berubah.
func (a Article) WithCategory(c Category) Article {
	a.Category = c
	return a
}
