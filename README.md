# Scraper Berita Kematian Mahasiswa & Penyebabnya (Go, Pemrograman Fungsional)

Proyek akhir mata kuliah Pemrograman Fungsional. Program mengumpulkan **judul berita publik**
tentang kematian mahasiswa dari RSS Google News, menyaring yang relevan, lalu
**mengklasifikasikan penyebabnya** (kecelakaan lalu lintas, tenggelam, kegiatan kampus, dll.)
dan menampilkan statistik per penyebab, per tahun, dan per sumber berita.

## Cara menjalankan

Prasyarat: Go 1.21+ dan koneksi internet. **Tanpa library eksternal.**

```bash
go run .                          # bawaan: 4 tahun terakhir, 10 kata kunci
go run . -from 2022 -to 2026      # atur rentang tahun
go run . -terms "mahasiswa tewas,mahasiswa meninggal kecelakaan"
go run . -workers 6 -delay 500ms  # lebih cepat (tetap sopan ke server)
go run . -load hasil/mentah.json  # analisis ulang TANPA internet (cocok untuk demo)
go test -race ./...               # jalankan semua unit test
```

Keluaran di folder `hasil/`:

| File | Isi |
|---|---|
| `mentah.json` | semua berita hasil scraping (sebelum disaring) |
| `kematian_mahasiswa.csv` | berita relevan + penyebab (bisa dibuka di Excel) |
| `ringkasan.json` | statistik per penyebab / tahun / sumber |

## Alur program

```
kata kunci x tahun ──► URL RSS ──► fetch paralel (retry + rate-limit + log)
      ──► parse RSS ──► hapus duplikat ──► saring relevan ──► klasifikasi penyebab
      ──► statistik ──► laporan (layar, CSV, JSON)
```

## Pemetaan ke 10 materi

| Materi | Di mana dalam kode |
|---|---|
| **First-Class Function** | `type Fetcher func(...)`, `Rule.Match` (fungsi disimpan dalam struct/slice), `DefaultRules` |
| **Higher Order Function** | `Map`, `Filter`, `Reduce`, `Pipe`, `Chain`, `WithRetry`, `ParallelMap` (`fp.go`, `scraper.go`) |
| **Fungsi Anonim & Closure** | `keywordMatcher` (`classify.go`), `WithRateLimit` yang menangkap `mu` & `nextSlot` (`scraper.go`) |
| **Fungsi Murni & Side Effect** | `classify.go` & `BuildReport`/`RenderReport` murni; I/O dipisah di `main.go` dan `Write*`/`ReadArticles` |
| **Rekursi** | `Retry` (exponential backoff), `Chain` (menyusun middleware), `YearRange` |
| **Immutability** | `Article.WithCategory` mengembalikan salinan; `SortedBy`/`take` menyalin slice; ada test yang memastikan input tidak berubah |
| **Transformasi Data** | `Analyze` = `Pipe(dedupe, onlyRelevant, Categorize, newestFirst)`; `CountBy`, `UniqueBy` |
| **Error Handling Fungsional** | `Result[T]`, `Try`, `Then` — pengambilan + parsing dirangkai tanpa `if err != nil` berlapis |
| **Functional Concurrency** | `ParallelMap`: worker pool generik, tiap goroutine hanya menulis ke slot hasilnya sendiri |
| **Desain Pola Fungsional** | Decorator/middleware pada `Fetcher`, pipeline `Pipe`, "pure core, impure shell" |

## Struktur file

```
main.go        CLI, flag, orkestrasi (efek samping dikendalikan di sini)
fp.go          perkakas fungsional generik: Result, Map/Filter/Reduce, Pipe, Retry, ParallelMap
model.go       tipe Article & Category
scraper.go     Fetcher + middleware, pembuat URL, parser RSS, ScrapeAll
classify.go    penyaring relevansi & aturan klasifikasi penyebab (murni)
report.go      statistik, render laporan, tulis CSV/JSON
*_test.go      unit test + uji end-to-end dengan server HTTP lokal
```

## Cara menambah / mengubah kategori penyebab

Aturan hanyalah data di `DefaultRules` (`classify.go`). **Urutan penting: aturan pertama yang cocok menang.**
Tambahkan satu baris, misalnya:

```go
{CatBaru, keywordMatcher("kata1", "kata2", " katautuh ")},
```

Spasi di kiri/kanan (`" bus "`) berarti harus kata utuh; tanpa spasi berarti potongan kata cocok
(`"tabrak"` cocok dengan *ditabrak*, *tabrakan*). Setelah mengubah aturan, jalankan ulang dengan
`-load hasil/mentah.json` agar tidak perlu scraping lagi.

## Keterbatasan (penting untuk bagian "Pembahasan" laporan)

- **Klasifikasi berbasis kata kunci pada judul berita**, bukan isi artikel — hasilnya estimasi.
  Judul yang tidak menyebut penyebab masuk ke "Belum diketahui / lainnya".
- Ini **bukan statistik resmi**: hanya kasus yang diberitakan media dan terjaring kata kunci.
  Satu kejadian bisa diberitakan banyak media dengan judul berbeda (duplikat hanya dibuang jika
  judulnya sama persis setelah dinormalisasi).
- Google News membatasi ±100 item per feed; karena itu pencarian dipecah per kata kunci × tahun.
  Jika hasil sedikit, tambah kata kunci lewat `-terms`.
- Kadang ada *false positive* (mis. mahasiswa sebagai pelaku, bukan korban). Periksa kolom `judul`
  di CSV; tampilan layar juga menampilkan contoh berita terbaru untuk pengecekan cepat.
- Program **tidak mengekstrak nama korban**; yang disimpan hanya judul berita publik, sumber,
  tanggal, dan tautan. Gunakan data ini untuk analisis agregat, bukan untuk menyorot individu.
- Program memakai jeda antar-permintaan (`-delay`) dan `User-Agent` yang jelas. Jangan menurunkan
  jeda terlalu rendah agar tidak diblokir.
