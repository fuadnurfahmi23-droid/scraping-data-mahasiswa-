package web

// server.go — cangkang web yang tipis (impure). Handler hanya mengirim data
// yang SUDAH dianalisis; tidak ada logika skor di sini.

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"sync"

	"mahasiswa-scraper/internal/model"
	"mahasiswa-scraper/internal/report"
)

//go:embed index.html
var indexHTML []byte

type ScrapeRequest struct {
	Provinsi string `json:"provinsi"`
	Jenjang  string `json:"jenjang"`
	Prodi    string `json:"prodi"`
}

type ScrapeFunc func(context.Context, ScrapeRequest) ([]model.Prodi, report.Ringkasan, error)

type serverData struct {
	mu        sync.RWMutex
	prodi     []model.Prodi
	ringkasan report.Ringkasan
	scraping  bool
}

// NewServer serves the current analysis and a browser-triggered scrape endpoint.
func NewServer(ps []model.Prodi, r report.Ringkasan, scrape ScrapeFunc) http.Handler {
	data := &serverData{prodi: ps, ringkasan: r}
	mux := http.NewServeMux()
	mux.HandleFunc("/", getOnly(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/" {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexHTML)
	}))
	mux.HandleFunc("/api/prodi", getOnly(func(w http.ResponseWriter, _ *http.Request) {
		prodi, _ := data.snapshot()
		writeJSON(w, prodi)
	}))
	mux.HandleFunc("/api/ringkasan", getOnly(func(w http.ResponseWriter, _ *http.Request) {
		_, ringkasan := data.snapshot()
		writeJSON(w, ringkasan)
	}))
	mux.HandleFunc("/api/scrape", data.scrapeHandler(scrape))
	return mux
}

func (d *serverData) snapshot() ([]model.Prodi, report.Ringkasan) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.prodi, d.ringkasan
}

func (d *serverData) scrapeHandler(scrape ScrapeFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "metode tidak diizinkan", http.StatusMethodNotAllowed)
			return
		}
		if !isLoopback(r.RemoteAddr) {
			http.Error(w, "scraping hanya dapat dimulai dari komputer lokal", http.StatusForbidden)
			return
		}
		if scrape == nil {
			http.Error(w, "scraping tidak tersedia", http.StatusServiceUnavailable)
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			http.Error(w, "Content-Type harus application/json", http.StatusUnsupportedMediaType)
			return
		}

		options, err := decodeScrapeRequest(w, r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		d.mu.Lock()
		if d.scraping {
			d.mu.Unlock()
			http.Error(w, "scraping sedang berjalan", http.StatusConflict)
			return
		}
		d.scraping = true
		d.mu.Unlock()
		defer func() {
			d.mu.Lock()
			d.scraping = false
			d.mu.Unlock()
		}()

		prodi, ringkasan, err := scrape(r.Context(), options)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		d.mu.Lock()
		d.prodi, d.ringkasan = prodi, ringkasan
		d.mu.Unlock()

		writeJSON(w, struct {
			JumlahProdi int              `json:"jumlah_prodi"`
			Ringkasan   report.Ringkasan `json:"ringkasan"`
		}{JumlahProdi: len(prodi), Ringkasan: ringkasan})
	}
}

func decodeScrapeRequest(w http.ResponseWriter, r *http.Request) (ScrapeRequest, error) {
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var options ScrapeRequest
	if err := decoder.Decode(&options); err != nil {
		return ScrapeRequest{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return ScrapeRequest{}, errors.New("hanya satu JSON object yang diizinkan")
		}
		return ScrapeRequest{}, err
	}
	return options, nil
}

func isLoopback(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(data)
}

// getOnly = middleware handler: tolak metode selain GET/HEAD.
func getOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "metode tidak diizinkan", http.StatusMethodNotAllowed)
			return
		}
		h(w, r)
	}
}
