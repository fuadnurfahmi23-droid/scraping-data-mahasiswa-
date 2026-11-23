package main

// classify.go — menyaring berita yang relevan dan menentukan penyebab kematian.
//
// Seluruh file ini berisi FUNGSI MURNI: tidak ada I/O, tidak ada variabel global
// yang berubah. Input yang sama selalu menghasilkan output yang sama, sehingga
// sangat mudah diuji (lihat classify_test.go).

import (
	"strings"
	"unicode"
)

// normalize (pure): huruf kecil, semua tanda baca -> spasi, spasi dirapikan,
// lalu diberi spasi di awal & akhir. Dengan begitu kata utuh bisa dicari
// sebagai " kata " (contoh: " bus " tidak cocok dengan "busuk").
func normalize(s string) string {
	lowered := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, s)
	return " " + strings.Join(strings.Fields(lowered), " ") + " "
}

// ============================================================
// Materi: CLOSURE + FIRST-CLASS FUNCTION
// keywordMatcher mengembalikan fungsi baru yang "mengingat" daftar kata kunci.
//   - "tabrak"  -> cocok sebagai potongan kata (ditabrak, tabrakan, ...)
//   - " bus "   -> spasi di kiri/kanan = harus kata utuh
//
// ============================================================
func keywordMatcher(keywords ...string) func(string) bool {
	return func(normalizedText string) bool {
		return Any(keywords, func(k string) bool {
			return strings.Contains(normalizedText, k)
		})
	}
}

// ------------------------------------------------------------
// Penyaring relevansi: berita harus (a) menyebut mahasiswa, (b) menyebut
// kematian, dan (c) bukan berita fiksi/hiburan.
// ------------------------------------------------------------

var (
	mentionsStudent = keywordMatcher("mahasiswa", "mahasiswi", " mhs ")

	mentionsDeath = keywordMatcher(
		"meninggal", "tewas", "wafat", "jenazah", "mayat", "berpulang",
		"bunuh diri", "gantung diri", "dibunuh", "pembunuhan",
		"merenggut nyawa", "renggut nyawa", "korban jiwa", "kehilangan nyawa",
		"ditemukan mati", "tak bernyawa",
	)

	looksLikeNoise = keywordMatcher("film", "sinetron", "novel", "drama korea")
)

// IsRelevant (pure): komposisi tiga predikat.
func IsRelevant(a Article) bool {
	text := normalize(a.Title)
	return mentionsStudent(text) && mentionsDeath(text) && !looksLikeNoise(text)
}

// ------------------------------------------------------------
// Aturan klasifikasi. Urutan PENTING: aturan pertama yang cocok menang.
// Aturan hanyalah data (slice berisi fungsi), jadi menambah kategori baru
// cukup menambah satu baris — tanpa mengubah fungsi Classify.
// ------------------------------------------------------------

type Rule struct {
	Category Category
	Match    func(normalizedText string) bool
}

var DefaultRules = []Rule{
	{CatBunuhDiri, keywordMatcher(
		"bunuh diri", "gantung diri", "mengakhiri hidup", "akhiri hidup", "tewas gantung",
	)},
	{CatKekerasan, keywordMatcher(
		"dianiaya", "penganiayaan", "dikeroyok", "pengeroyokan", "dibunuh", "pembunuhan",
		"ditusuk", "ditikam", "dibacok", "tawuran", "dipukuli", "dihajar", "ditembak",
		"perundungan", "dibully", "kekerasan", "dicekik", "dihabisi",
	)},
	{CatKecelakaanLain, keywordMatcher(
		"kebakaran", "terbakar", "keracunan", "tersengat", "sengatan listrik", "setrum",
		"ledakan", "meledak", "kecelakaan kerja", "kecelakaan lab", "tertimpa", "roboh", "terjepit",
	)},
	{CatLaluLintas, keywordMatcher(
		"kecelakaan", "lakalantas", " laka ", "tabrak", "nabrak", "terlindas", "terserempet",
		"sepeda motor", " motor ", " mobil ", " truk", " bus ", " tol ", " kereta ", "pengendara",
		"kendaraan", "jalan raya", "tewas di jalan",
	)},
	{CatTenggelam, keywordMatcher(
		"tenggelam", "hanyut", "terseret arus", "terseret ombak", "kolam renang",
		" sungai ", " pantai ", " danau ", " waduk ", " laut ", "air terjun",
	)},
	{CatKegiatanKampus, keywordMatcher(
		"diksar", "ospek", "orientasi", "mapala", "pendidikan dasar", "latihan dasar",
		"latsar", " kkn ", " ukm ", "outbound", "pelatihan", "kemah", "kegiatan kampus",
	)},
	{CatAlam, keywordMatcher(
		"gunung", "pendakian", "mendaki", "hipotermia", "longsor", "banjir", "gempa",
		"petir", "tebing", "jurang", "tersesat", "hutan",
	)},
	{CatSakit, keywordMatcher(
		"sakit", "serangan jantung", "jantung", "kelelahan", "kecapekan", "demam berdarah",
		" dbd ", "kanker", "leukemia", " asma ", "komplikasi", "covid", "radang", "penyakit",
		"kejang", "gagal ginjal", "tipes", "tifus", "meningitis", "lambung", " stroke ", "pingsan",
	)},
}

// Classify (pure) mengembalikan kategori dari aturan pertama yang cocok.
func Classify(rules []Rule, title string) Category {
	text := normalize(title)
	if r, ok := FindFirst(rules, func(r Rule) bool { return r.Match(text) }); ok {
		return r.Category
	}
	return CatLainnya
}

// Categorize mengembalikan fungsi func(Article) Article yang menambahkan kategori.
// Artikel asli tidak disentuh; yang dikembalikan adalah salinan baru.
func Categorize(rules []Rule) func(Article) Article {
	return func(a Article) Article {
		return a.WithCategory(Classify(rules, a.Title))
	}
}

// ------------------------------------------------------------
// Pipeline analisis: dedupe -> saring -> klasifikasi -> urutkan.
// Setiap tahap adalah func([]Article) []Article, digabung dengan Pipe.
// ------------------------------------------------------------

func dedupe(arts []Article) []Article {
	return UniqueBy(arts, func(a Article) string { return normalize(a.Title) })
}

func onlyRelevant(arts []Article) []Article { return Filter(arts, IsRelevant) }

func newestFirst(arts []Article) []Article {
	return SortedBy(arts, func(a, b Article) bool { return a.Published.After(b.Published) })
}

// Analyze menyusun pipeline lengkap. Input tidak diubah; output adalah slice baru.
func Analyze(rules []Rule) func([]Article) []Article {
	return Pipe(
		dedupe,
		onlyRelevant,
		func(arts []Article) []Article { return Map(arts, Categorize(rules)) },
		newestFirst,
	)
}
