package analysis

import (
	"math"
	"testing"

	"mahasiswa-scraper/internal/fp"
	"mahasiswa-scraper/internal/model"
)

type Prodi = model.Prodi
type Score = model.Score

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestCurves(t *testing.T) {
	cases := []struct {
		name  string
		curve Curve
		x     float64
		want  float64
	}{
		// Butir 13 RMD: <10 naik, 10..20 penuh, 20..30 turun, >30 nol.
		{"RMD 0", CurveRMD, 0, 0},
		{"RMD 5", CurveRMD, 5, 50},
		{"RMD 15", CurveRMD, 15, 100},
		{"RMD 25", CurveRMD, 25, 50}, // (60-2*25)/5 = 2 -> 50
		{"RMD 30", CurveRMD, 30, 0},
		{"RMD 80", CurveRMD, 80, 0},
		// Butir 17 PDTT: <=10% penuh, 40% -> skor 2 (50), >40% nol.
		{"PDTT 0", CurvePDTT, 0, 100},
		{"PDTT 25", CurvePDTT, 25, 75}, // (14-20*0.25)/3 = 3 -> 75
		{"PDTT 40", CurvePDTT, 40, 50},
		{"PDTT 40.1", CurvePDTT, 40.1, 0},
		// Butir A.4.4 NDTPS: <3 nol, 3 -> 2 (50), >=12 penuh.
		{"NDTPS 2", CurveNDTPS, 2, 0},
		{"NDTPS 3", CurveNDTPS, 3, 50},
		{"NDTPS 6", CurveNDTPS, 6, 50 + 3*50.0/9}, // (2*6+12)/9 = 2.667 -> 66.7
		{"NDTPS 12", CurveNDTPS, 12, 100},
		{"NDTPS 40", CurveNDTPS, 40, 100},
	}
	for _, c := range cases {
		if got := c.curve.Scale()(c.x); !near(got, c.want) {
			t.Errorf("%s: dapat %.3f, ingin %.3f", c.name, got, c.want)
		}
	}
}

func TestMeasures(t *testing.T) {
	cases := []struct {
		name    string
		measure func(Prodi) fp.Result[float64]
		p       Prodi
		want    float64
		wantErr bool
	}{
		{"rasio normal", RasioMhsDosen, Prodi{Mahasiswa: 300, DosenTetap: 12}, 25, false},
		{"rasio dosen tetap 0", RasioMhsDosen, Prodi{Mahasiswa: 300, DosenTidakTetap: 4}, 0, true},
		{"rasio data kosong", RasioMhsDosen, Prodi{}, 0, true},
		{"rasio mhs negatif", RasioMhsDosen, Prodi{Mahasiswa: -1, DosenTetap: 2}, 0, true},
		{"pdtt normal", PersenDTT, Prodi{DosenTetap: 6, DosenTidakTetap: 2}, 25, false},
		{"pdtt tanpa dtt", PersenDTT, Prodi{DosenTetap: 6}, 0, false},
		{"pdtt kosong", PersenDTT, Prodi{}, 0, true},
		{"ndtps normal", JumlahDosenTetap, Prodi{DosenTetap: 7}, 7, false},
		{"ndtps nol tapi ada dtt", JumlahDosenTetap, Prodi{DosenTidakTetap: 3}, 0, false},
		{"ndtps kosong", JumlahDosenTetap, Prodi{}, 0, true},
	}
	for _, c := range cases {
		got, err := c.measure(c.p).Unwrap()
		if (err != nil) != c.wantErr || (!c.wantErr && !near(got, c.want)) {
			t.Errorf("%s: dapat %v, %v", c.name, got, err)
		}
	}
}

func TestIndicatorEvalPropagatesError(t *testing.T) {
	ind := DefaultIndicators[0]
	if ind.Eval(Prodi{}).IsOk() {
		t.Error("Eval harus meneruskan Err dari Measure")
	}
	if s := ind.Eval(Prodi{Mahasiswa: 150, DosenTetap: 10}).OrElse(-1); s != 100 {
		t.Errorf("RMD 15 harus skor 100, dapat %v", s)
	}
}

func TestPredikat(t *testing.T) {
	cases := map[float64]string{100: "Unggul", 90.25: "Unggul", 90.2: "Baik Sekali", 75.25: "Baik Sekali",
		75.2: "Baik", 50: "Baik", 49.9: "Kurang", 0: "Kurang"}
	for total, want := range cases {
		if got := Predikat(total); got != want {
			t.Errorf("Predikat(%v) = %q, ingin %q", total, got, want)
		}
	}
}
