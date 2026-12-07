package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mahasiswa-scraper/internal/analysis"
	"mahasiswa-scraper/internal/model"
	"mahasiswa-scraper/internal/report"
	"mahasiswa-scraper/internal/web"
)

type Prodi = model.Prodi

func sehat(nama string) Prodi {
	return Prodi{
		KodePT: "1", NamaPT: "PT " + nama, KodeProdi: "55201", Nama: nama,
		Jenjang: "S1", Provinsi: "Jawa Timur", Mahasiswa: 180, DosenTetap: 12,
	}
}

func TestServerEndpoints(t *testing.T) {
	ranked := analysis.Analyze(analysis.Scope{}, analysis.DefaultIndicators)([]Prodi{sehat("<script>alert(1)</script>")})
	srv := httptest.NewServer(web.NewServer(ranked, report.BuildRingkasan(ranked)))
	defer srv.Close()

	get := func(path string) (*http.Response, string) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}

	resp, body := get("/")
	if resp.StatusCode != 200 || !strings.Contains(body, "Program Studi &amp; Akreditasi") {
		t.Fatalf("GET / gagal: %d", resp.StatusCode)
	}
	if strings.Contains(body, ".innerHTML") {
		t.Error("halaman tidak boleh memakai innerHTML untuk data (XSS)")
	}

	resp, body = get("/api/prodi")
	var ps []Prodi
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") ||
		json.Unmarshal([]byte(body), &ps) != nil || len(ps) != 1 || ps[0].Skor.Total != 100 {
		t.Fatalf("GET /api/prodi salah: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(body, "<script>") {
		t.Error("JSON harus meng-escape < dan > ")
	}

	resp, body = get("/api/ringkasan")
	var r report.Ringkasan
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &r) != nil || r.JumlahProdi != 1 {
		t.Fatalf("GET /api/ringkasan salah: %d %s", resp.StatusCode, body)
	}

	if resp, _ := get("/tidak-ada"); resp.StatusCode != 404 {
		t.Errorf("path tak dikenal harus 404, dapat %d", resp.StatusCode)
	}
	post, err := http.Post(srv.URL+"/api/prodi", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	post.Body.Close()
	if post.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST harus 405, dapat %d", post.StatusCode)
	}
}

// Uji -load menyeluruh: tulis mentah.json, jalankan run(), periksa berkas keluaran.
func TestRunOffline(t *testing.T) {
	dir := t.TempDir()
	raw := filepath.Join(dir, "mentah.json")
	if err := report.WriteJSON(raw, []Prodi{sehat("Informatika"), {Nama: "Informatika Kosong", Jenjang: "S1", Provinsi: "Jawa Timur"}}); err != nil {
		t.Fatal(err)
	}
	cfg, err := parseFlags([]string{"-load", raw, "-out", dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := run(cfg); err != nil {
		t.Fatal(err)
	}
	csvData, err := os.ReadFile(filepath.Join(dir, "prodi.csv"))
	if err != nil || strings.Count(string(csvData), "\n") != 3 {
		t.Fatalf("prodi.csv salah: %v\n%s", err, csvData)
	}
	ring, err := os.ReadFile(filepath.Join(dir, "ringkasan.json"))
	if err != nil || !strings.Contains(string(ring), `"jumlah_prodi": 2`) {
		t.Fatalf("ringkasan.json salah: %v\n%s", err, ring)
	}
}

func TestParseFlagsRejectsLowDelay(t *testing.T) {
	if _, err := parseFlags([]string{"-delay", "100ms"}); err == nil {
		t.Error("-delay di bawah 700ms harus ditolak")
	}
	cfg, err := parseFlags(nil)
	if err != nil || cfg.Scope.Provinsi != "Jawa Timur" || len(cfg.Scope.Keywords) != 3 {
		t.Errorf("default salah: %+v %v", cfg, err)
	}
}

// -load -akreditasi: data lama dibaca, hanya akreditasi yang diambil (dari BAN-PT palsu), lalu disimpan.
func TestRunLoadUpdatesAkreditasi(t *testing.T) {
	banpt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data": [["PT Informatika","Informatika","S1","07","sk","2024","UNGGUL","-","Masih berlaku"]]}`))
	}))
	defer banpt.Close()

	dir := t.TempDir()
	raw := filepath.Join(dir, "mentah.json")
	if err := report.WriteJSON(raw, []Prodi{sehat("Informatika")}); err != nil {
		t.Fatal(err)
	}
	cfg, err := parseFlags([]string{"-load", raw, "-akreditasi", "-out", dir, "-banpt", banpt.URL, "-retry", "1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := run(cfg); err != nil {
		t.Fatal(err)
	}
	ps, err := report.ReadProdi(raw).Unwrap()
	if err != nil || len(ps) != 1 || ps[0].Akreditasi != "Unggul" || ps[0].DosenTetap != 12 {
		t.Fatalf("mentah.json harus berisi akreditasi baru dan data lama utuh: %+v %v", ps, err)
	}
}
