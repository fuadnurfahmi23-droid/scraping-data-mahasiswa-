package web

// server.go — cangkang web yang tipis (impure). Handler hanya mengirim data
// yang SUDAH dianalisis; tidak ada logika skor di sini.

import (
	_ "embed"
	"encoding/json"
	"net/http"

	"mahasiswa-scraper/internal/model"
	"mahasiswa-scraper/internal/report"
)

//go:embed index.html
var indexHTML []byte

// NewServer membuat handler dari data hasil analisis (ditangkap closure).
func NewServer(ps []model.Prodi, r report.Ringkasan) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", getOnly(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/" {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexHTML)
	}))
	mux.HandleFunc("/api/prodi", getOnly(sendJSON(ps)))
	mux.HandleFunc("/api/ringkasan", getOnly(sendJSON(r)))
	return mux
}

func sendJSON(v any) http.HandlerFunc {
	data, err := json.Marshal(v) // sekali saja: datanya tidak berubah selama server hidup
	return func(w http.ResponseWriter, _ *http.Request) {
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(data)
	}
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
