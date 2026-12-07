package scraper

// xlsx.go — pembaca XLSX minimal dengan standard library saja.
// XLSX = arsip ZIP berisi XML: xl/sharedStrings.xml (tabel teks) dan
// xl/worksheets/sheetN.xml (baris & sel). Baris dibaca secara streaming dan
// dilipat (fold) satu per satu, jadi berkas ratusan MB tidak perlu jadi tabel utuh.
//
// shortcut: hanya membaca sheet pertama dan nilai mentah sel (tanpa format tanggal
// atau rumus); cukup untuk dataset PDDikti yang berupa tabel angka/teks polos.

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"mahasiswa-scraper/internal/fp"
)

// Row = satu baris data: nama kolom (dari baris judul) -> nilai (sudah di-trim).
type Row map[string]string

// Int membaca kolom angka. Kosong = 0; bukan angka = error (tidak diam-diam 0).
func (r Row) Int(name string) (int, error) {
	v := r[name]
	if v == "" {
		return 0, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, fmt.Errorf("kolom %s bukan angka: %q", name, v)
	}
	return int(f), nil
}

type xCell struct {
	Ref    string `xml:"r,attr"`
	Type   string `xml:"t,attr"`
	Value  string `xml:"v"`
	Inline string `xml:"is>t"`
}

type xRow struct {
	Cells []xCell `xml:"c"`
}

type xRun struct {
	Text string `xml:"t"`
}

type xSharedString struct {
	Text string `xml:"t"`
	Runs []xRun `xml:"r"` // teks ber-format dipecah menjadi beberapa run
}

// FoldSheet = Reduce atas baris-baris sheet pertama. Baris pertama = judul kolom.
// f boleh mengembalikan error untuk menghentikan lipatan (dibungkus Result).
func FoldSheet[A any](data []byte, init A, f func(A, Row) (A, error)) fp.Result[A] {
	return fp.Try(func() (A, error) {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return init, fmt.Errorf("bukan XLSX (zip) yang valid: %w", err)
		}
		shared, err := readSharedStrings(zr)
		if err != nil {
			return init, err
		}
		sheet, err := firstSheet(zr)
		if err != nil {
			return init, err
		}
		rc, err := sheet.Open()
		if err != nil {
			return init, err
		}
		defer rc.Close()

		acc := init
		var header map[string]string // huruf kolom -> nama kolom
		err = eachElement(rc, "row", func(d *xml.Decoder, se xml.StartElement) error {
			var xr xRow
			if err := d.DecodeElement(&xr, &se); err != nil {
				return err
			}
			cells := map[string]string{}
			for _, c := range xr.Cells {
				v, err := cellValue(c, shared)
				if err != nil {
					return err
				}
				cells[colLetters(c.Ref)] = strings.TrimSpace(v)
			}
			if header == nil {
				header = cells
				return nil
			}
			row := Row{}
			for col, name := range header {
				row[name] = cells[col]
			}
			next, err := f(acc, row)
			acc = next
			return err
		})
		return acc, err
	})
}

// eachElement memanggil fn untuk setiap elemen bernama name di aliran XML.
func eachElement(r io.Reader, name string, fn func(*xml.Decoder, xml.StartElement) error) error {
	d := xml.NewDecoder(r)
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("XML rusak: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == name {
			if err := fn(d, se); err != nil {
				return err
			}
		}
	}
}

func readSharedStrings(zr *zip.Reader) ([]string, error) {
	f, ok := fp.FindFirst(zr.File, func(f *zip.File) bool { return f.Name == "xl/sharedStrings.xml" })
	if !ok {
		return nil, nil // boleh tidak ada kalau semua sel berupa angka/inline
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	var out []string
	err = eachElement(rc, "si", func(d *xml.Decoder, se xml.StartElement) error {
		var si xSharedString
		if err := d.DecodeElement(&si, &se); err != nil {
			return err
		}
		out = append(out, si.Text+strings.Join(fp.Map(si.Runs, func(r xRun) string { return r.Text }), ""))
		return nil
	})
	return out, err
}

func firstSheet(zr *zip.Reader) (*zip.File, error) {
	if f, ok := fp.FindFirst(zr.File, func(f *zip.File) bool { return f.Name == "xl/worksheets/sheet1.xml" }); ok {
		return f, nil
	}
	if f, ok := fp.FindFirst(zr.File, func(f *zip.File) bool { return strings.HasPrefix(f.Name, "xl/worksheets/") }); ok {
		return f, nil
	}
	return nil, errors.New("XLSX tidak punya worksheet")
}

func cellValue(c xCell, shared []string) (string, error) {
	switch c.Type {
	case "s":
		i, err := strconv.Atoi(strings.TrimSpace(c.Value))
		if err != nil || i < 0 || i >= len(shared) {
			return "", fmt.Errorf("indeks shared string tidak valid di %s: %q", c.Ref, c.Value)
		}
		return shared[i], nil
	case "inlineStr":
		return c.Inline, nil
	default:
		return c.Value, nil
	}
}

// colLetters: "AB12" -> "AB".
func colLetters(ref string) string {
	return strings.TrimRightFunc(ref, func(r rune) bool { return r >= '0' && r <= '9' })
}
