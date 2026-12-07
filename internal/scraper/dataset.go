package scraper

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"mahasiswa-scraper/internal/fp"
	"mahasiswa-scraper/internal/model"
)

var reYear = regexp.MustCompile(`(19|20)[0-9]{2}`)

// Dataset describes an XLSX dataset and how each row updates a program.
type Dataset struct {
	Name string
	Slug *regexp.Regexp
	Add  func(p model.Prodi, r Row, year int) (model.Prodi, error)
}

var Datasets = []Dataset{
	{"Program Studi", regexp.MustCompile(`^data-program-studi-pendidikan-tinggi-tahun-\d{4}$`),
		func(p model.Prodi, _ Row, _ int) (model.Prodi, error) { return p, nil }},
	{"Mahasiswa Terdaftar", regexp.MustCompile(`^data-jumlah-mahasiswa-tahun-\d{4}$`),
		func(p model.Prodi, r Row, _ int) (model.Prodi, error) {
			n, err := r.Int("jumlah_mhs")
			p.Mahasiswa += n
			return p, err
		}},
	{"Dosen", regexp.MustCompile(`^data-jumlah-dosen-tahun-\d{4}$`),
		func(p model.Prodi, r Row, _ int) (model.Prodi, error) {
			if r["nm_stat_aktif"] != "Aktif" {
				return p, nil
			}
			n, err := r.Int("jumlah_dosen")
			switch r["kelompok_dosen"] {
			case "Tetap":
				p.DosenTetap += n
			case "Tidak Tetap":
				p.DosenTidakTetap += n
			}
			return p, err
		}},
	{"Mahasiswa Baru", regexp.MustCompile(`^data-jumlah-mahasiswa-baru-tahun-\d{4}$`),
		func(p model.Prodi, r Row, year int) (model.Prodi, error) {
			n, err := r.Int("jumlah_mhs_baru")
			p.Maba += n
			p.TahunData = year
			return p, err
		}},
	{"Mahasiswa Lulus", regexp.MustCompile(`^data-jumlah-mahasiswa-lulus-tahun-\d{4}$`),
		func(p model.Prodi, r Row, _ int) (model.Prodi, error) {
			n, err := r.Int("jumlah_mhs_lulus")
			p.Lulusan += n
			return p, err
		}},
}

func pickSlug(ds Dataset, slugs []string) fp.Result[string] {
	matches := fp.SortedBy(fp.Filter(slugs, ds.Slug.MatchString), func(a, b string) bool { return a > b })
	if len(matches) == 0 {
		return fp.Err[string](fmt.Errorf("dataset %q tidak ada di katalog", ds.Name))
	}
	return fp.Ok(matches[0])
}

func (r Row) col(names ...string) string {
	v, _ := fp.FindFirst(fp.Map(names, func(n string) string { return r[n] }), func(s string) bool { return s != "" })
	return v
}

func identity(r Row) model.Prodi {
	return model.Prodi{
		KodePT:    r.col("npsn", "kode_pt"),
		NamaPT:    r.col("nama_pt"),
		Kelompok:  r.col("kelompok_3"),
		KodeProdi: r.col("kode_prodi"),
		Nama:      r.col("nm_prodi", "nama_prodi"),
		Jenjang:   r.col("nm_jenj_didik", "jenjang_prodi"),
		Provinsi:  strings.TrimPrefix(r.col("provinsi_pt"), "Prov. "),
		Kabupaten: r.col("Kabupaten_pt", "kabupaten_pt"),
	}
}

func mergeIdentity(p, id model.Prodi) model.Prodi {
	fill := func(dst *string, src string) {
		if *dst == "" {
			*dst = src
		}
	}
	fill(&p.KodePT, id.KodePT)
	fill(&p.NamaPT, id.NamaPT)
	fill(&p.Kelompok, id.Kelompok)
	fill(&p.KodeProdi, id.KodeProdi)
	fill(&p.Nama, strings.TrimSpace(id.Nama))
	fill(&p.Jenjang, id.Jenjang)
	fill(&p.Provinsi, id.Provinsi)
	fill(&p.Kabupaten, id.Kabupaten)
	return p
}

// Aggregate folds one XLSX into per-program totals, keeping only matching rows.
func Aggregate(ds Dataset, year int, keep func(model.Prodi) bool) func([]byte) fp.Result[map[string]model.Prodi] {
	return func(xlsx []byte) fp.Result[map[string]model.Prodi] {
		return FoldSheet(xlsx, map[string]model.Prodi{}, func(acc map[string]model.Prodi, r Row) (map[string]model.Prodi, error) {
			id := identity(r)
			if id.KodeProdi == "" || !keep(id) {
				return acc, nil
			}
			p, err := ds.Add(mergeIdentity(acc[id.Key()], id), r, year)
			if err != nil {
				return acc, fmt.Errorf("%s: %w", ds.Name, err)
			}
			acc[id.Key()] = p
			return acc, nil
		})
	}
}

func mergeCounts(a, b model.Prodi) model.Prodi {
	p := mergeIdentity(a, b)
	p.Mahasiswa += b.Mahasiswa
	p.DosenTetap += b.DosenTetap
	p.DosenTidakTetap += b.DosenTidakTetap
	p.Maba += b.Maba
	p.Lulusan += b.Lulusan
	if b.TahunData > p.TahunData {
		p.TahunData = b.TahunData
	}
	return p
}

// Collect downloads and aggregates the latest matching dataset for each category.
func Collect(ctx context.Context, fetch Fetcher, base string, workers int, keep func(model.Prodi) bool) fp.Result[[]model.Prodi] {
	catalog := FetchAllPages(ctx, fetch, func(n int) string { return fmt.Sprintf("%s/dataset?page=%d", base, n) },
		ParseCatalog, 1, 50)

	return fp.Then(catalog, func(slugs []string) fp.Result[[]model.Prodi] {
		parts := fp.ParallelMap(workers, Datasets, func(ds Dataset) fp.Result[map[string]model.Prodi] {
			return fp.Then(pickSlug(ds, slugs), func(slug string) fp.Result[map[string]model.Prodi] {
				year, _ := strconv.Atoi(reYear.FindString(slug))
				page := fetch(ctx, base+"/dataset/"+slug)
				file := fp.Then(fp.Then(page, ParseDownloadPath), func(path string) fp.Result[[]byte] { return fetch(ctx, base+path) })
				return fp.Then(file, Aggregate(ds, year, keep))
			})
		})
		merged := fp.Reduce(parts, fp.Ok(map[string]model.Prodi{}), func(acc fp.Result[map[string]model.Prodi], r fp.Result[map[string]model.Prodi]) fp.Result[map[string]model.Prodi] {
			return fp.Then(acc, func(m map[string]model.Prodi) fp.Result[map[string]model.Prodi] {
				return fp.Then(r, func(part map[string]model.Prodi) fp.Result[map[string]model.Prodi] {
					for k, p := range part {
						m[k] = mergeCounts(m[k], p)
					}
					return fp.Ok(m)
				})
			})
		})
		return fp.Then(merged, func(m map[string]model.Prodi) fp.Result[[]model.Prodi] {
			ps := make([]model.Prodi, 0, len(m))
			for _, p := range m {
				ps = append(ps, p)
			}
			return fp.Ok(fp.SortedBy(ps, func(a, b model.Prodi) bool { return a.Key() < b.Key() }))
		})
	})
}
