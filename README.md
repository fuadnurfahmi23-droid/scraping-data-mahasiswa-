# Program Studi dan Akreditasi

Aplikasi Go untuk mengumpulkan data agregat program studi dari Portal Data
Kemdiktisaintek, mencocokkan status akreditasinya dari direktori BAN-PT, dan
menyajikan hasilnya melalui website lokal.

Website berisi tabel program studi, kampus, kabupaten/kota, dan akreditasi;
filter pencarian; serta grafik sebaran akreditasi. Skor indikator tidak
ditampilkan di tabel website, tetapi tersedia di CSV dan API.

## Menjalankan

Perlu Go 1.21 atau lebih baru. Koneksi internet diperlukan untuk mengambil
dataset dan akreditasi; analisis dari `mentah.json` yang sudah ada dapat
dijalankan offline.

### Scrape data dan buka website

Dari direktori proyek, jalankan:

```bash
go run . -out hasil-prodi -serve 127.0.0.1:8080
```

Program mengambil data dari Portal Data Kemdiktisaintek dan direktori BAN-PT,
menyimpan berkas ke `hasil-prodi/`, kemudian menjalankan server web. Pengambilan
data dapat memerlukan beberapa menit karena file XLSX berukuran besar dan
permintaan diberi jeda.

Buka `http://127.0.0.1:8080` di browser. Server berjalan selama proses program
aktif; tekan `Ctrl+C` di terminal untuk menghentikannya.

Setelah website terbuka, form **Ambil data baru** dapat menjalankan scraping
berikutnya dari browser. Isi provinsi, jenjang, dan kata kunci prodi; beberapa
kata kunci dipisahkan dengan koma. Kolom kosong berarti tanpa filter, sehingga
semua cakupan yang tersedia akan diambil. Hasilnya memperbarui tabel dan
ringkasan di halaman, serta menulis ulang `mentah.json`, `prodi.csv`, dan
`ringkasan.json` di folder `-out`. Scraping dari browser tetap memerlukan
internet dan memakai pengaturan jeda serta retry yang sama.

### Jalankan dari data tersimpan (offline)

Setelah scraping menghasilkan `mentah.json`, analisis dan website dapat
dijalankan tanpa koneksi internet:

```bash
go run . -load hasil-prodi/mentah.json -out hasil-prodi -serve 127.0.0.1:8080
```

Mode ini memakai data tersimpan, lalu membuat ulang `prodi.csv` dan
`ringkasan.json`.

### Perbarui akreditasi saja

Untuk memakai data prodi lama tetapi mengambil akreditasi terbaru dari BAN-PT:

```bash
go run . -load hasil-prodi/mentah.json -akreditasi -out hasil-prodi
```

Mode ini memerlukan internet. Hasil `mentah.json` terbaru ditulis ke folder
`-out`; gunakan folder yang sama dengan lokasi data lama jika ingin memperbarui
berkas tersebut.

### Perintah lain

```bash
# Bantuan dan daftar semua flag
go run . -h

# Ubah cakupan; kata kunci prodi dipisahkan dengan koma
go run . -prov "Jawa Tengah" -jenjang S1 -prodi "informatika,sistem informasi"

# Ambil semua provinsi, jenjang, dan nama prodi
go run . -prov "" -jenjang "" -prodi "" -out hasil-semua

# Build executable lalu jalankan
go build -o mahasiswa .
./mahasiswa -load hasil-prodi/mentah.json -out hasil-prodi -serve 127.0.0.1:8080

# Entry point alternatif
go run ./cmd/mahasiswa -h

# Jalankan pengujian
go test ./...
go test -race ./...
```

`-serve` memulai website setelah pengambilan/analisis selesai. Gunakan alamat
loopback seperti `127.0.0.1:8080` untuk pemakaian lokal.

### Opsi

| Flag | Default | Keterangan |
|---|---|---|
| `-prov` | `Jawa Timur` | Filter provinsi; kosong berarti semua provinsi. |
| `-jenjang` | `S1` | Filter jenjang; kosong berarti semua jenjang. |
| `-prodi` | `informatika,sistem informasi,ilmu komputer` | Kata kunci nama prodi, dipisahkan koma; pencocokan sebagian dan tidak peka huruf besar/kecil. |
| `-workers` | `4` | Jumlah worker untuk memproses dataset secara paralel. |
| `-retry` | `3` | Jumlah percobaan permintaan jaringan. |
| `-delay` | `700ms` | Jeda minimum antar-permintaan; nilai di bawah 700ms ditolak. |
| `-timeout` | `20s` | Timeout HTTP; klien memakai minimum 10 menit untuk mendukung unduhan XLSX besar. |
| `-out` | `hasil` | Folder keluaran. |
| `-load` | — | Baca `mentah.json` yang sudah ada, tanpa mengambil ulang dataset PDDikti. |
| `-akreditasi` | `false` | Bersama `-load`, ambil ulang akreditasi BAN-PT. |
| `-serve` | — | Alamat server web, misalnya `127.0.0.1:8080`; kosong berarti tidak menjalankan server. |
| `-base` | `https://data.kemdiktisaintek.go.id` | URL dasar Portal Data Kemdiktisaintek. |
| `-banpt` | URL direktori BAN-PT | URL sumber data akreditasi. |

### Berkas dan API

Folder `-out` berisi:

| Berkas | Isi |
|---|---|
| `mentah.json` | Data prodi hasil pengambilan sebelum skor dihitung. Dibuat saat scraping atau pembaruan akreditasi. |
| `prodi.csv` | Peringkat, predikat skor, skor, akreditasi, serta jumlah mahasiswa dan dosen. |
| `ringkasan.json` | Jumlah prodi dan distribusi akreditasi, predikat skor, kelompok perguruan tinggi, dan kabupaten/kota. |

Selain halaman utama `/`, server menyediakan:

| Endpoint | Isi |
|---|---|
| `GET /api/prodi` | Daftar prodi lengkap, termasuk indikator dan skor. |
| `GET /api/ringkasan` | Ringkasan jumlah prodi dan distribusi data. |
| `POST /api/scrape` | Menjalankan scraping baru dengan JSON `{ "provinsi": "", "jenjang": "", "prodi": "" }`; hanya menerima koneksi lokal. |

Contoh mengambil ringkasan saat server berjalan:

```bash
curl http://127.0.0.1:8080/api/ringkasan
```

## Cara kerja pengambilan data

1. Program mengambil data akreditasi dari direktori prodi BAN-PT dan memilih SK
   dengan tahun terbaru untuk setiap kombinasi kampus, nama prodi, dan jenjang.
2. Program menelusuri katalog dataset Portal Data Kemdiktisaintek, mencari
   dataset program studi, mahasiswa terdaftar, dosen, mahasiswa baru, dan lulusan,
   lalu mengunduh XLSX-nya.
3. Baris XLSX dijumlahkan per prodi. Kunci pencocokan internal mencakup kode PT,
   kode prodi, dan nama prodi karena kode prodi saja tidak unik antar-kampus.
4. Data dibatasi menurut flag cakupan, dicocokkan dengan akreditasi, dinilai,
   diringkas, lalu ditulis ke berkas keluaran dan (jika `-serve` dipakai)
   disajikan di website.

Pengambilan data memakai retry, pembatasan laju permintaan, User-Agent yang
menjelaskan aplikasi, dan dukungan pembatalan melalui Ctrl+C. Jangan menurunkan
`-delay` di bawah batas minimum.

## Skor dan batasan data

Skor CSV/API adalah skor komposit 0–100 dari tiga indikator: rasio mahasiswa
terdaftar terhadap dosen tetap, persentase dosen tidak tetap, dan jumlah dosen
tetap. Bobot dan kurvanya didefinisikan di
`internal/analysis/indicators.go`. Predikat skor
(Unggul, Baik Sekali, Baik, atau Kurang) hanya ringkasan indikator tersebut;
**bukan status atau keputusan akreditasi resmi**. Status akreditasi yang
ditampilkan pada website berasal dari direktori BAN-PT.

Jumlah mahasiswa bersumber dari data mahasiswa terdaftar, bukan mahasiswa aktif.
Dosen tetap dipakai sebagai pendekatan jumlah dosen program studi; data dosen
homebase dan kesesuaian bidang keahlian tidak tersedia dalam dataset yang
digunakan. Karena itu skor merupakan indikator administratif, bukan penilaian
mutu pembelajaran. Jika data indikator tidak valid atau tidak tersedia, prodi
tetap ditampilkan dan ditandai memiliki data tidak lengkap.

Data sumber berupa agregat institusi/program studi, bukan data perorangan.
Program tidak mencoba melewati CAPTCHA atau login. Akreditasi yang tidak dapat
dicocokkan berdasarkan nama kampus, nama prodi, dan jenjang ditampilkan sebagai
"Tidak ditemukan"; nama tidak ditebak atau dicocokkan secara fuzzy.

## Struktur utama

```text
cmd/mahasiswa/       Entry point alternatif untuk menjalankan CLI
internal/
  app/               Flag, orkestrasi proses, dan mode offline/online
  analysis/          Filter cakupan, indikator, skor, dan peringkat
  fp/                Helper generik: Result, Map, Filter, Reduce, dan lainnya
  model/             Tipe Prodi dan skor
  report/            Ringkasan serta baca/tulis JSON dan CSV
  scraper/           Pengambilan HTTP, katalog, dataset, BAN-PT, dan XLSX
  web/               Handler HTTP dan index.html yang di-embed
main.go              Entry point agar `go run .` tetap tersedia
```

Setiap folder `internal/` adalah package Go terpisah. Untuk menjalankan aplikasi,
gunakan `go run .` atau `go run ./cmd/mahasiswa`.
File pengujian (`*_test.go`) berada di folder package yang diuji.
