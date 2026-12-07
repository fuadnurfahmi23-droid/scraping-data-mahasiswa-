package scraper

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"mahasiswa-scraper/internal/fp"
)

var (
	reDatasetSlug = regexp.MustCompile(`/dataset/([a-z0-9-]+)"`)
	reDownload    = regexp.MustCompile(`/download/datasets/[0-9]+`)
)

// FetchAllPages loads consecutive pages until parsing returns no items.
func FetchAllPages[T any](ctx context.Context, fetch Fetcher, pageURL func(int) string,
	parse func([]byte) fp.Result[[]T], page, maxPage int) fp.Result[[]T] {
	if err := ctx.Err(); err != nil {
		return fp.Err[[]T](err)
	}
	if page > maxPage {
		return fp.Err[[]T](fmt.Errorf("melewati batas %d halaman", maxPage))
	}
	return fp.Then(fp.Then(fetch(ctx, pageURL(page)), parse), func(items []T) fp.Result[[]T] {
		if len(items) == 0 {
			return fp.Ok(items)
		}
		return fp.Then(FetchAllPages(ctx, fetch, pageURL, parse, page+1, maxPage), func(rest []T) fp.Result[[]T] {
			return fp.Ok(append(items, rest...))
		})
	})
}

// ParseCatalog extracts unique dataset slugs from one catalog page.
func ParseCatalog(page []byte) fp.Result[[]string] {
	slugs := fp.Map(reDatasetSlug.FindAllSubmatch(page, -1), func(m [][]byte) string { return string(m[1]) })
	return fp.Ok(fp.UniqueBy(slugs, func(s string) string { return s }))
}

// ParseDownloadPath returns the first dataset download path on a detail page.
func ParseDownloadPath(page []byte) fp.Result[string] {
	match := reDownload.Find(page)
	if match == nil {
		return fp.Err[string](errors.New("tautan unduhan tidak ditemukan"))
	}
	return fp.Ok(string(match))
}
