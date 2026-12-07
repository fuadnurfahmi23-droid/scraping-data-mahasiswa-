package scraper

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mahasiswa-scraper/internal/analysis"
	"mahasiswa-scraper/internal/fp"
	"mahasiswa-scraper/internal/model"
)

type Prodi = model.Prodi

func TestChainOrder(t *testing.T) {
	var trace []string
	mw := func(name string) Middleware {
		return func(next Fetcher) Fetcher {
			return func(ctx context.Context, u string) fp.Result[[]byte] {
				trace = append(trace, name)
				return next(ctx, u)
			}
		}
	}
	base := func(ctx context.Context, u string) fp.Result[[]byte] { return fp.Ok([]byte("ok")) }
	Chain(base, mw("A"), mw("B"), mw("C"))(context.Background(), "x")
	if strings.Join(trace, "") != "ABC" {
		t.Fatalf("urutan middleware salah: %v", trace)
	}
}

func TestRateLimitSpacesRequests(t *testing.T) {
	base := func(ctx context.Context, u string) fp.Result[[]byte] { return fp.Ok([]byte(nil)) }
	f := Chain(base, WithRateLimit(30*time.Millisecond))
	start := time.Now()
	fp.ParallelMap(4, make([]int, 5), func(int) int { f(context.Background(), "x"); return 0 })
	if d := time.Since(start); d < 100*time.Millisecond { // 5 request -> minimal 4 jeda x 30ms
		t.Fatalf("rate limit tidak bekerja, total hanya %v", d)
	}
}

// makeXLSX membuat berkas XLSX kecil di memori (teks lewat sharedStrings, angka
// sebagai nilai biasa, dan satu sel inlineStr) untuk fixture tanpa internet.
func makeXLSX(t *testing.T, rows [][]string) []byte {
	t.Helper()
	var shared []string
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for i, row := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, i+1)
		for j, v := range row {
			ref := fmt.Sprintf("%c%d", 'A'+j, i+1)
			switch {
			case v == "":
			case strings.HasPrefix(v, "inline:"):
				fmt.Fprintf(&sheet, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, strings.TrimPrefix(v, "inline:"))
			case strings.Trim(v, "0123456789") == "":
				fmt.Fprintf(&sheet, `<c r="%s"><v>%s</v></c>`, ref, v)
			default:
				fmt.Fprintf(&sheet, `<c r="%s" t="s"><v>%d</v></c>`, ref, len(shared))
				shared = append(shared, v)
			}
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)

	var ss strings.Builder
	ss.WriteString(`<?xml version="1.0"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	for _, s := range shared {
		var esc bytes.Buffer
		_ = xml.EscapeText(&esc, []byte(s))
		fmt.Fprintf(&ss, `<si><t>%s</t></si>`, esc.String())
	}
	ss.WriteString(`</sst>`)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"xl/sharedStrings.xml": ss.String(), "xl/worksheets/sheet1.xml": sheet.String()} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFoldSheet(t *testing.T) {
	data := makeXLSX(t, [][]string{
		{"nama", "jumlah", "ket"},
		{"A & B", "3", "inline:x"},
		{" C ", "", ""},
	})
	rows, err := FoldSheet(data, []Row(nil), func(acc []Row, r Row) ([]Row, error) { return append(acc, r), nil }).Unwrap()
	if err != nil || len(rows) != 2 {
		t.Fatalf("FoldSheet: %v %v", rows, err)
	}
	if rows[0]["nama"] != "A & B" || rows[0]["ket"] != "x" || rows[1]["nama"] != "C" {
		t.Errorf("isi baris salah: %+v", rows)
	}
	if n, err := rows[0].Int("jumlah"); n != 3 || err != nil {
		t.Errorf("Int = %d, %v", n, err)
	}
	if n, err := rows[1].Int("jumlah"); n != 0 || err != nil {
		t.Errorf("sel kosong harus 0 tanpa error: %d, %v", n, err)
	}
	if _, err := (Row{"x": "abc"}).Int("x"); err == nil {
		t.Error("bukan angka harus error, bukan diam-diam 0")
	}
	if FoldSheet([]byte("bukan zip"), 0, func(a int, _ Row) (int, error) { return a, nil }).IsOk() {
		t.Error("berkas rusak harus Err")
	}
	stop := errors.New("stop")
	if _, err := FoldSheet(data, 0, func(a int, _ Row) (int, error) { return a, stop }).Unwrap(); !errors.Is(err, stop) {
		t.Errorf("error dari f harus diteruskan: %v", err)
	}
}

func TestParseCatalogAndDownload(t *testing.T) {
	html := []byte(`<a href="https://x/dataset/data-a-2025">a</a><a href="/dataset/data-a-2025">lagi</a>
		<a href="https://x/dataset?page=2">2</a><a href="/dataset/data-b">b</a>`)
	slugs := ParseCatalog(html).OrElse(nil)
	if strings.Join(slugs, ",") != "data-a-2025,data-b" {
		t.Errorf("slug salah: %v", slugs)
	}
	if p := ParseDownloadPath([]byte(`href="https://x/download/datasets/7"`)).OrElse(""); p != "/download/datasets/7" {
		t.Errorf("path unduhan salah: %q", p)
	}
	if ParseDownloadPath([]byte("tidak ada")).IsOk() {
		t.Error("tanpa tautan harus Err")
	}
}

func TestPickSlugTakesLatestYear(t *testing.T) {
	ds := Datasets[1] // Mahasiswa Terdaftar
	slugs := []string{"data-jumlah-mahasiswa-tahun-2024", "data-jumlah-mahasiswa-baru-tahun-2026", "data-jumlah-mahasiswa-tahun-2025"}
	if s := pickSlug(ds, slugs).OrElse(""); s != "data-jumlah-mahasiswa-tahun-2025" {
		t.Errorf("pickSlug = %q", s)
	}
	if pickSlug(ds, nil).IsOk() {
		t.Error("dataset tidak ada harus Err")
	}
}

func TestFetchAllPagesRecursive(t *testing.T) {
	pages := map[string]string{"p1": "a,b", "p2": "c", "p3": ""}
	var calls int32
	fetch := func(ctx context.Context, u string) fp.Result[[]byte] {
		atomic.AddInt32(&calls, 1)
		return fp.Ok([]byte(pages[u]))
	}
	split := func(b []byte) fp.Result[[]string] {
		return fp.Ok(fp.Filter(strings.Split(string(b), ","), func(s string) bool { return s != "" }))
	}
	url := func(n int) string { return fmt.Sprintf("p%d", n) }

	got, err := FetchAllPages(context.Background(), fetch, url, split, 1, 10).Unwrap()
	if err != nil || strings.Join(got, "") != "abc" || calls != 3 {
		t.Fatalf("FetchAllPages = %v, %v, %d panggilan", got, err, calls)
	}
	if FetchAllPages(context.Background(), fetch, url, split, 1, 1).IsOk() {
		t.Error("melewati maxPage harus Err")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if FetchAllPages(ctx, fetch, url, split, 1, 10).IsOk() {
		t.Error("ctx batal harus Err")
	}
}

// fakePortal meniru portal data: katalog 2 halaman, halaman detail, dan unduhan XLSX.
// Permintaan pertama ke tiap unduhan gagal 503 untuk menguji retry.
func fakePortal(t *testing.T) *httptest.Server {
	head := []string{"npsn", "nama_pt", "kelompok_3", "kode_prodi", "nm_prodi", "nm_jenj_didik", "provinsi_pt", "Kabupaten_pt"}
	row := func(pt, prodi, nama, jenjang, prov string, extra ...string) []string {
		return append([]string{pt, "Univ " + pt, "PTS", prodi, nama, jenjang, prov, "Kota X"}, extra...)
	}
	files := map[string][]byte{
		"1": makeXLSX(t, [][]string{head,
			row("001", "55201", "Informatika", "S1", "Prov. Jawa Timur"),
			row("002", "55201", "Informatika", "S1", "Prov. Jawa Tengah"),
			row("001", "61201", "Manajemen", "S1", "Prov. Jawa Timur")}),
		"2": makeXLSX(t, [][]string{append(head, "jumlah_mhs"),
			row("001", "55201", "Informatika ", "S1", "Prov. Jawa Timur", "300"),
			row("001", "55201", "informatika", "S1", "Prov. Jawa Timur", "100"),
			row("002", "55201", "Informatika", "S1", "Prov. Jawa Tengah", "999")}),
		"3": makeXLSX(t, [][]string{{"kode_pt", "nama_pt", "kode_prodi", "nama_prodi", "jenjang_prodi", "provinsi_pt", "nm_stat_aktif", "kelompok_dosen", "jumlah_dosen"},
			{"001", "Univ 001", "55201", "Informatika", "S1", "Prov. Jawa Timur", "Aktif", "Tetap", "15"},
			{"001", "Univ 001", "55201", "Informatika", "S1", "Prov. Jawa Timur", "Aktif", "Tidak Tetap", "3"},
			{"001", "Univ 001", "55201", "Informatika", "S1", "Prov. Jawa Timur", "TUGAS BELAJAR", "Tetap", "4"},
			{"001", "Univ 001", "55201", "Informatika", "S1", "Prov. Jawa Timur", "Aktif", "Pengajar Non Dosen", "9"}}),
		"4": makeXLSX(t, [][]string{append(head, "jumlah_mhs_baru"), row("001", "55201", "Informatika", "S1", "Prov. Jawa Timur", "90")}),
		"5": makeXLSX(t, [][]string{append(head, "jumlah_mhs_lulus"), row("001", "55201", "Informatika", "S1", "Prov. Jawa Timur", "60")}),
	}
	catalog := map[string]string{
		"1": `<a href="/dataset/data-program-studi-pendidikan-tinggi-tahun-2025">x</a><a href="/dataset/data-jumlah-mahasiswa-tahun-2025">x</a><a href="/dataset/data-lain">x</a>`,
		"2": `<a href="/dataset/data-jumlah-dosen-tahun-2025">x</a><a href="/dataset/data-jumlah-mahasiswa-baru-tahun-2025">x</a><a href="/dataset/data-jumlah-mahasiswa-lulus-tahun-2025">x</a>`,
	}
	detail := map[string]string{
		"data-program-studi-pendidikan-tinggi-tahun-2025": "1", "data-jumlah-mahasiswa-tahun-2025": "2",
		"data-jumlah-dosen-tahun-2025": "3", "data-jumlah-mahasiswa-baru-tahun-2025": "4", "data-jumlah-mahasiswa-lulus-tahun-2025": "5",
	}
	var mu sync.Mutex
	failed := map[string]bool{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/dataset":
			_, _ = w.Write([]byte(catalog[r.URL.Query().Get("page")]))
		case strings.HasPrefix(r.URL.Path, "/dataset/"):
			id, ok := detail[strings.TrimPrefix(r.URL.Path, "/dataset/")]
			if !ok {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `<a href="https://asli.test/download/datasets/%s">Unduh</a>`, id)
		case strings.HasPrefix(r.URL.Path, "/download/datasets/"):
			id := strings.TrimPrefix(r.URL.Path, "/download/datasets/")
			mu.Lock()
			first := !failed[id]
			failed[id] = true
			mu.Unlock()
			if first {
				http.Error(w, "sibuk", http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write(files[id])
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestCollectEndToEnd(t *testing.T) {
	srv := fakePortal(t)
	defer srv.Close()
	fetch := Chain(HTTPFetcher(srv.Client(), "uji"), WithRetry(3, time.Millisecond), WithRateLimit(time.Millisecond))
	scope := analysis.Scope{Provinsi: "Jawa Timur", Jenjang: "S1", Keywords: []string{"informatika"}}

	ps, err := Collect(context.Background(), fetch, srv.URL, 2, analysis.InScope(scope)).Unwrap()
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 {
		t.Fatalf("harus 1 prodi dalam cakupan, dapat %d: %+v", len(ps), ps)
	}
	p := ps[0]
	want := Prodi{KodePT: "001", NamaPT: "Univ 001", Kelompok: "PTS", KodeProdi: "55201", Nama: "Informatika",
		Jenjang: "S1", Provinsi: "Jawa Timur", Kabupaten: "Kota X",
		Mahasiswa: 400, DosenTetap: 15, DosenTidakTetap: 3, Maba: 90, Lulusan: 60, TahunData: 2025}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("hasil agregasi salah:\n got  %+v\n want %+v", p, want)
	}
}

func TestCollectMissingDataset(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(`<a href="/dataset/data-lain">x</a>`))
		}
	}))
	defer srv.Close()
	_, err := Collect(context.Background(), HTTPFetcher(srv.Client(), "uji"), srv.URL, 2, func(Prodi) bool { return true }).Unwrap()
	if err == nil || !strings.Contains(err.Error(), "tidak ada di katalog") {
		t.Fatalf("harus gagal dengan pesan jelas, dapat %v", err)
	}
}

func TestHTTPFetcherReportsStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusForbidden)
	}))
	defer srv.Close()
	_, err := HTTPFetcher(srv.Client(), "uji")(context.Background(), srv.URL).Unwrap()
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("error harus memuat kode HTTP: %v", err)
	}
}

func TestParseBANPTAndJoin(t *testing.T) {
	data := []byte(`{"data": [
		["Universitas Hasyim Asy&#039;ari Tebuireng Jombang","Teknik Informatika","S1","07","sk1","2018","B","-","Masih berlaku"],
		["Universitas Hasyim Asy&#039;ari Tebuireng Jombang","Teknik Informatika","S1","07","sk2","2022","BAIK SEKALI","-","Masih berlaku"],
		["Politeknik X","Teknik Informatika","D-III","07","sk3","2023","Unggul","-","Masih berlaku"],
		["baris rusak"]]}`)
	aks, err := ParseBANPT(data).Unwrap()
	if err != nil || len(aks) != 3 {
		t.Fatalf("ParseBANPT: %v %v", aks, err)
	}
	if aks[0].NamaPT != "Universitas Hasyim Asy'ari Tebuireng Jombang" || aks[1].Peringkat != "Baik Sekali" || aks[2].Jenjang != "D3" {
		t.Errorf("normalisasi salah: %+v", aks)
	}
	join := WithAkreditasi(aks)
	cases := []struct {
		p    Prodi
		want string
	}{
		{Prodi{NamaPT: "Universitas Hasyim Asyari  Tebuireng Jombang", Nama: "teknik informatika", Jenjang: "S1"}, "Baik Sekali"}, // SK terbaru menang
		{Prodi{NamaPT: "Politeknik X", Nama: "Teknik Informatika", Jenjang: "D3"}, "Unggul"},
		{Prodi{NamaPT: "Politeknik X", Nama: "Teknik Informatika", Jenjang: "S1"}, ""}, // jenjang beda -> tidak ditemukan
	}
	for _, c := range cases {
		if got := join(c.p).Akreditasi; got != c.want {
			t.Errorf("%s/%s/%s: dapat %q, ingin %q", c.p.NamaPT, c.p.Nama, c.p.Jenjang, got, c.want)
		}
	}
	if ParseBANPT([]byte(`{"data": []}`)).IsOk() || ParseBANPT([]byte("<html>")).IsOk() {
		t.Error("data kosong/bukan JSON harus Err")
	}
}
