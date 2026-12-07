package analysis

// score.go — skor komposit, predikat, peringkat, dan pipeline
// analisis. Semua fungsi PURE (tidak ada I/O, input tidak diubah).

import (
	"strings"

	"mahasiswa-scraper/internal/fp"
	"mahasiswa-scraper/internal/model"
)

// ScoreProdi mengembalikan FUNGSI (closure atas inds) yang menilai satu prodi
// dan mengembalikan salinan baru berisi skornya.
func ScoreProdi(inds []Indicator) func(model.Prodi) model.Prodi {
	return func(p model.Prodi) model.Prodi {
		type evaluated struct {
			ind   Indicator
			value fp.Result[float64]
			score fp.Result[float64]
		}
		evs := fp.Map(inds, func(ind Indicator) evaluated {
			return evaluated{ind, ind.Measure(p), ind.Eval(p)}
		})

		detail := fp.Map(evs, func(e evaluated) model.IndicatorScore {
			d := model.IndicatorScore{Nama: e.ind.Name}
			if _, err := e.score.Unwrap(); err != nil {
				d.Error = err.Error()
				return d
			}
			d.Nilai, d.Skor = e.value.OrElse(0), e.score.OrElse(0)
			return d
		})

		valid := fp.Filter(evs, func(e evaluated) bool { return e.score.IsOk() })
		sumW := fp.Reduce(valid, 0.0, func(acc float64, e evaluated) float64 { return acc + e.ind.Weight })
		total := 0.0
		if sumW > 0 {
			total = fp.Reduce(valid, 0.0, func(acc float64, e evaluated) float64 {
				return acc + e.ind.Weight*e.score.OrElse(0)
			}) / sumW
		}

		predikat := "Data kosong" // tidak ada indikator valid: tidak adil diberi "Kurang"
		if len(valid) > 0 {
			predikat = Predikat(total)
		}

		return p.WithScore(model.Score{
			Total:            total,
			Predikat:         predikat,
			Detail:           detail,
			DataTidakLengkap: len(valid) < len(evs),
		})
	}
}

// Scope = cakupan analisis (provinsi, jenjang, kata kunci nama prodi).
type Scope struct {
	Provinsi string
	Jenjang  string
	Keywords []string
}

// InScope returns a predicate that checks whether a program matches a scope.
func InScope(cfg Scope) func(model.Prodi) bool {
	kws := fp.Map(cfg.Keywords, model.NormalizeName)
	return func(p model.Prodi) bool {
		name := model.NormalizeName(p.Nama)
		return (cfg.Provinsi == "" || strings.EqualFold(p.Provinsi, cfg.Provinsi)) &&
			(cfg.Jenjang == "" || strings.EqualFold(p.Jenjang, cfg.Jenjang)) &&
			(len(kws) == 0 || fp.Any(kws, func(k string) bool { return strings.Contains(name, k) }))
	}
}

// rankByScore: urutan skor tertinggi dulu; seri -> nama PT lalu nama prodi.
// SortedBy menyalin, jadi input tidak berubah.
func rankByScore(ps []model.Prodi) []model.Prodi {
	return fp.SortedBy(ps, func(a, b model.Prodi) bool {
		if a.Skor.Total != b.Skor.Total {
			return a.Skor.Total > b.Skor.Total
		}
		if a.NamaPT != b.NamaPT {
			return a.NamaPT < b.NamaPT
		}
		return a.Nama < b.Nama
	})
}

// Analyze menyusun pipeline: dedupe -> saring cakupan -> skor -> peringkat.
func Analyze(cfg Scope, inds []Indicator) func([]model.Prodi) []model.Prodi {
	return fp.Pipe(
		func(ps []model.Prodi) []model.Prodi { return fp.UniqueBy(ps, model.Prodi.Key) },
		func(ps []model.Prodi) []model.Prodi { return fp.Filter(ps, InScope(cfg)) },
		func(ps []model.Prodi) []model.Prodi { return fp.Map(ps, ScoreProdi(inds)) },
		rankByScore,
	)
}
