package main

import (
	"fmt"
	"strings"
)

// Kategori penyebab / dampak banjir di Kabupaten Jember
const (
	CatBanjirBandang       Category = "Banjir Bandang & Longsor"
	CatBanjirLuapanSungai  Category = "Luapan Sungai & Tanggul Jebol"
	CatBanjirHujanDrainase Category = "Curah Hujan Tinggi & Drainase"
	CatBanjirRob           Category = "Banjir Rob / Pesisir Selatan"
	CatBanjirDampak        Category = "Evakuasi, Korban & Infrastruktur"
	CatBanjirLainnya       Category = "Belum diketahui / lainnya"
)

// TopicStrategy menerapkan FIRST-CLASS FUNCTION:
// perilaku penyaringan dan aturan klasifikasi disimpan sebagai nilai dalam struct.
type TopicStrategy struct {
	Name         string
	CSVFile      string
	RawFile      string
	DefaultTerms []string
	IsRelevant   func(Article) bool
	Rules        []Rule
}

var defaultTermsJember = []string{
	"banjir jember",
	"banjir bandang jember",
	"sungai bedadung meluap",
	"tanggul jebol jember banjir",
	"banjir panti rambipuji jember",
	"banjir kaliwates sumbersari jember",
	"banjir tempurejo ambulu jember",
	"banjir rob puger jember",
}

// Daftar 31 kecamatan di Kabupaten Jember untuk validasi lokasi & agregasi Reduce
var kecamatanJember = []string{
	"kaliwates", "sumbersari", "patrang", "rambipuji", "panti",
	"tempurejo", "ambulu", "tanggul", "bangsalsari", "kencong",
	"gumukmas", "puger", "wuluhan", "silo", "pakusari",
	"arjasa", "jelbuk", "kalisat", "ledokombo", "mayang",
	"mumbulsari", "balung", "umbulsari", "jombang", "semboro",
	"sumberbaru", "sumberjambe", "sukowono", "sukorambi", "ajung",
}

var penandaWilayahJember = append([]string{"jember", "bedadung", "kalijompo", "argopuro"}, kecamatanJember...)

// JemberRules menerapkan FIRST-CLASS FUNCTION & CLOSURE (via keywordMatcher dari classify.go).
// Urutan penting: aturan pertama yang cocok akan dipakai.
var JemberRules = []Rule{
	{CatBanjirBandang, keywordMatcher("bandang", "longsor", "argopuro", "kalijompo", "panti", "silo")},
	{CatBanjirRob, keywordMatcher(" rob ", "pasang laut", "pesisir", "puger")},
	{CatBanjirLuapanSungai, keywordMatcher("meluap", "luapan", "tanggul jebol", "bedadung", "sungai mayang", "sungai tanggul")},
	{CatBanjirHujanDrainase, keywordMatcher("hujan deras", "hujan lebat", "curah hujan", "drainase", "selokan", "gorong-gorong", "genangan")},
	{CatBanjirDampak, keywordMatcher("evakuasi", "mengungsi", "pengungsi", "hanyut", "terseret", "jembatan putus", "jembatan ambrol", "rumah terendam", "sawah terendam")},
}

// matchRuleRecursive menerapkan REKURSI untuk mencari aturan pertama yang cocok
// tanpa loop imperatif (head/tail recursion pada slice []Rule).
func matchRuleRecursive(normalizedTitle string, rules []Rule) (Rule, bool) {
	if len(rules) == 0 {
		return Rule{}, false
	}
	if rules[0].Match(normalizedTitle) {
		return rules[0], true
	}
	return matchRuleRecursive(normalizedTitle, rules[1:])
}

// isRelevantBanjirJember adalah FUNGSI MURNI untuk menyaring berita banjir di Kab. Jember
// sekaligus membuang false positive (seperti "banjir promo" atau "banjir gol").
func isRelevantBanjirJember(a Article) bool {
	norm := " " + strings.ToLower(strings.TrimSpace(a.Title)) + " "

	falsePositives := []string{"banjir promo", "banjir diskon", "banjir order", "banjir pujian", "banjir gol"}
	for _, fp := range falsePositives {
		if strings.Contains(norm, fp) {
			return false
		}
	}

	isFlood := keywordMatcher("banjir", "terendam", "meluap", "luapan", "tanggul jebol", "genangan", " rob ")(norm)
	if !isFlood {
		return false
	}

	for _, loc := range penandaWilayahJember {
		if strings.Contains(norm, " "+loc+" ") {
			return true
		}
	}
	return false
}

// AnalyzeTopic adalah HIGHER-ORDER FUNCTION yang merakit pipeline Transformasi Data
// (dedupe -> Filter -> Categorize -> newestFirst) sesuai TopicStrategy yang dipilih.
func AnalyzeTopic(s TopicStrategy) func([]Article) []Article {
	if s.Name == "" || s.Name == "mahasiswa" {
		return Analyze(s.Rules)
	}

	onlyRelevant := func(xs []Article) []Article {
		return Filter(xs, s.IsRelevant)
	}
	categorize := func(xs []Article) []Article {
		return Map(xs, Categorize(s.Rules))
	}

	return Pipe(dedupe, onlyRelevant, categorize, newestFirst)
}

// SummarizeJemberDistricts menerapkan REDUCE (Transformasi Data) & IMMUTABILITY
// untuk menghitung jumlah berita banjir per kecamatan di Kabupaten Jember.
func SummarizeJemberDistricts(articles []Article) map[string]int {
	return Reduce(articles, map[string]int{}, func(acc map[string]int, a Article) map[string]int {
		// Salin map accumulator agar tetap immutable di setiap langkah reduksi
		next := make(map[string]int, len(acc))
		for k, v := range acc {
			next[k] = v
		}

		norm := " " + strings.ToLower(a.Title) + " "
		for _, kec := range kecamatanJember {
			if strings.Contains(norm, " "+kec+" ") {
				next[kec]++
			}
		}
		return next
	})
}

// ResolveTopic menerapkan ERROR HANDLING FUNGSIONAL (Result[T] & Try)
// agar pemilihan topik lewat flag -topic selaras dengan ReadArticles(...).Unwrap().
func ResolveTopic(name string) Result[TopicStrategy] {
	return Try(func() (TopicStrategy, error) {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "", "mahasiswa":
			return TopicStrategy{
				Name:         "mahasiswa",
				CSVFile:      "kematian_mahasiswa.csv",
				RawFile:      "mentah.json",
				DefaultTerms: defaultTerms,
				Rules:        DefaultRules,
			}, nil
		case "banjir-jember":
			return TopicStrategy{
				Name:         "banjir-jember",
				CSVFile:      "banjir_jember.csv",
				RawFile:      "mentah_banjir_jember.json",
				DefaultTerms: defaultTermsJember,
				IsRelevant:   isRelevantBanjirJember,
				Rules:        JemberRules,
			}, nil
		default:
			return TopicStrategy{}, fmt.Errorf("topik %q tidak dikenal (pilihan: mahasiswa, banjir-jember)", name)
		}
	})
}
