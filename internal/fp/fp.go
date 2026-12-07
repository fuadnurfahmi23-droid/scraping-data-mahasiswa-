package fp

// fp.go — "kotak perkakas" pemrograman fungsional (generik, Go 1.18+).
//
// Fungsi di file ini pure DARI SISI PEMANGGIL: output hanya bergantung pada
// input, argumen tidak diubah, dan tidak ada I/O. Di dalamnya boleh ada mutasi
// LOKAL (mis. map `seen` di UniqueBy, `index` di CountBy) yang tidak terlihat
// dari luar. Pengecualian: Retry (menunggu waktu) dan ParallelMap (goroutine).

import (
	"context"
	"sort"
	"sync"
	"time"
)

// ============================================================
// Materi: ERROR HANDLING FUNGSIONAL
// Result[T] membungkus "nilai ATAU error" dalam satu tipe, sehingga
// langkah-langkah bisa dirangkai tanpa `if err != nil` berulang-ulang.
// ============================================================

type Result[T any] struct {
	val T
	err error
}

func Ok[T any](v T) Result[T]          { return Result[T]{val: v} }
func Err[T any](e error) Result[T]     { return Result[T]{err: e} }
func (r Result[T]) IsOk() bool         { return r.err == nil }
func (r Result[T]) Unwrap() (T, error) { return r.val, r.err }

// OrElse mengembalikan nilai bawaan jika Result berisi error.
func (r Result[T]) OrElse(def T) T {
	if r.err != nil {
		return def
	}
	return r.val
}

// Try mengubah fungsi gaya Go `(T, error)` menjadi Result[T].
func Try[T any](f func() (T, error)) Result[T] {
	v, err := f()
	if err != nil {
		return Err[T](err)
	}
	return Ok(v)
}

// Then (a.k.a. FlatMap/bind): jalankan f HANYA jika r sukses.
// Jika r sudah error, error itu diteruskan apa adanya.
func Then[T, U any](r Result[T], f func(T) Result[U]) Result[U] {
	if r.err != nil {
		return Err[U](r.err)
	}
	return f(r.val)
}

// ============================================================
// Materi: HIGHER ORDER FUNCTION + TRANSFORMASI DATA (Map, Filter, Reduce)
// Semua fungsi menerima fungsi lain sebagai argumen, dan SELALU
// mengembalikan slice/nilai BARU (tidak memodifikasi input -> immutability).
// ============================================================

func Map[T, U any](xs []T, f func(T) U) []U {
	out := make([]U, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

func Filter[T any](xs []T, keep func(T) bool) []T {
	out := make([]T, 0, len(xs))
	for _, x := range xs {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}

func Reduce[T, A any](xs []T, init A, f func(A, T) A) A {
	acc := init
	for _, x := range xs {
		acc = f(acc, x)
	}
	return acc
}

func Any[T any](xs []T, pred func(T) bool) bool {
	for _, x := range xs {
		if pred(x) {
			return true
		}
	}
	return false
}

func FindFirst[T any](xs []T, pred func(T) bool) (T, bool) {
	for _, x := range xs {
		if pred(x) {
			return x, true
		}
	}
	var zero T
	return zero, false
}

// Flatten meratakan [][]T menjadi []T.
func Flatten[T any](xss [][]T) []T {
	return Reduce(xss, []T{}, func(acc []T, xs []T) []T { return append(acc, xs...) })
}

// UniqueBy membuang elemen duplikat berdasarkan kunci; elemen pertama dipertahankan.
func UniqueBy[T any, K comparable](xs []T, key func(T) K) []T {
	seen := make(map[K]struct{}, len(xs))
	return Filter(xs, func(x T) bool {
		k := key(x)
		if _, dup := seen[k]; dup {
			return false
		}
		seen[k] = struct{}{}
		return true
	})
}

// SortedBy mengembalikan SALINAN yang sudah diurutkan (input tidak diubah).
func SortedBy[T any](xs []T, less func(a, b T) bool) []T {
	out := append([]T(nil), xs...) // salin dulu -> immutability
	sort.SliceStable(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

// Counted = pasangan (kunci, jumlah) hasil penghitungan.
type Counted[K comparable] struct {
	Key   K
	Count int
}

// CountBy menghitung berapa elemen per kunci. Urutan hasil = urutan kemunculan
// pertama, jadi deterministik (tidak bergantung pada urutan iterasi map).
func CountBy[T any, K comparable](xs []T, key func(T) K) []Counted[K] {
	index := map[K]int{}
	return Reduce(xs, []Counted[K]{}, func(acc []Counted[K], x T) []Counted[K] {
		k := key(x)
		if i, ok := index[k]; ok {
			acc[i].Count++
			return acc
		}
		index[k] = len(acc)
		return append(acc, Counted[K]{Key: k, Count: 1})
	})
}

// Pipe menggabungkan beberapa fungsi func(T) T menjadi satu fungsi baru
// yang menjalankannya berurutan dari kiri ke kanan.
// Ini adalah fungsi yang MENGEMBALIKAN fungsi (higher-order + first-class).
func Pipe[T any](fns ...func(T) T) func(T) T {
	return func(x T) T {
		return Reduce(fns, x, func(acc T, f func(T) T) T { return f(acc) })
	}
}

// ============================================================
// Materi: REKURSI
// Retry memanggil dirinya sendiri dengan sisa percobaan - 1 dan
// jeda 2x lebih lama (exponential backoff). Base case: berhasil,
// percobaan habis, atau context dibatalkan.
// ============================================================

// YearRange returns every year from from through to.
func YearRange(from, to int) []int {
	if from > to {
		return []int{}
	}
	return append([]int{from}, YearRange(from+1, to)...)
}

func Retry[T any](ctx context.Context, attempts int, delay time.Duration, f func() Result[T]) Result[T] {
	r := f()
	if r.IsOk() || attempts <= 1 || ctx.Err() != nil { // base case
		return r
	}
	select {
	case <-ctx.Done():
		return r
	case <-time.After(delay):
	}
	return Retry(ctx, attempts-1, delay*2, f) // langkah rekursif
}

// ============================================================
// Materi: FUNCTIONAL CONCURRENCY
// ParallelMap = Map yang dikerjakan banyak goroutine (worker pool).
// Tidak ada variabel bersama yang diubah-ubah: setiap worker hanya
// menulis ke slot out[i] miliknya sendiri, dan urutan hasil = urutan input.
// ============================================================

func ParallelMap[T, U any](workers int, in []T, f func(T) U) []U {
	if workers < 1 {
		workers = 1
	}
	out := make([]U, len(in))
	jobs := make(chan int)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				out[i] = f(in[i])
			}
		}()
	}
	for i := range in {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return out
}
