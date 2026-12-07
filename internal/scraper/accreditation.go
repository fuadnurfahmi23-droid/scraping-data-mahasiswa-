package scraper

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"mahasiswa-scraper/internal/fp"
	"mahasiswa-scraper/internal/model"
)

// Akreditasi contains the BAN-PT fields used to match a program.
type Akreditasi struct {
	NamaPT, Prodi, Jenjang, Peringkat string
	TahunSK                           int
}

var strataToJenjang = map[string]string{"D-I": "D1", "D-II": "D2", "D-III": "D3", "D-IV": "D4"}

// ParseBANPT parses the BAN-PT directory response.
func ParseBANPT(data []byte) fp.Result[[]Akreditasi] {
	return fp.Try(func() ([]Akreditasi, error) {
		var raw struct {
			Data [][]string `json:"data"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, fmt.Errorf("JSON BAN-PT tidak valid: %w", err)
		}
		if len(raw.Data) == 0 {
			return nil, errors.New("direktori BAN-PT kosong")
		}
		rows := fp.Filter(raw.Data, func(r []string) bool { return len(r) >= 7 })
		return fp.Map(rows, func(r []string) Akreditasi {
			year, _ := strconv.Atoi(r[5])
			jenjang := r[2]
			if j, ok := strataToJenjang[jenjang]; ok {
				jenjang = j
			}
			return Akreditasi{NamaPT: html.UnescapeString(r[0]), Prodi: html.UnescapeString(r[1]),
				Jenjang: jenjang, Peringkat: titleCase(r[6]), TahunSK: year}
		}), nil
	})
}

func titleCase(s string) string {
	return strings.Join(fp.Map(strings.Fields(strings.ToLower(s)), func(w string) string {
		return strings.ToUpper(w[:1]) + w[1:]
	}), " ")
}

func matchKey(namaPT, prodi, jenjang string) string {
	alnum := func(s string) string {
		return strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				return r
			}
			return -1
		}, strings.ToLower(s))
	}
	return alnum(namaPT) + "|" + alnum(prodi) + "|" + jenjang
}

// WithAkreditasi joins each program to its latest matching accreditation record.
func WithAkreditasi(aks []Akreditasi) func(model.Prodi) model.Prodi {
	latest := fp.Reduce(aks, map[string]Akreditasi{}, func(m map[string]Akreditasi, a Akreditasi) map[string]Akreditasi {
		k := matchKey(a.NamaPT, a.Prodi, a.Jenjang)
		if old, ok := m[k]; !ok || a.TahunSK > old.TahunSK {
			m[k] = a
		}
		return m
	})
	return func(p model.Prodi) model.Prodi {
		p.Akreditasi = latest[matchKey(p.NamaPT, p.Nama, p.Jenjang)].Peringkat
		return p
	}
}
