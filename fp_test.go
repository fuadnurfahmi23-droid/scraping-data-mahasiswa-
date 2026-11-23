package main

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestMapFilterReduce(t *testing.T) {
	xs := []int{1, 2, 3, 4, 5}
	orig := append([]int(nil), xs...)

	sq := Map(xs, func(x int) int { return x * x })
	if !reflect.DeepEqual(sq, []int{1, 4, 9, 16, 25}) {
		t.Fatalf("Map salah: %v", sq)
	}
	even := Filter(xs, func(x int) bool { return x%2 == 0 })
	if !reflect.DeepEqual(even, []int{2, 4}) {
		t.Fatalf("Filter salah: %v", even)
	}
	sum := Reduce(xs, 0, func(a, x int) int { return a + x })
	if sum != 15 {
		t.Fatalf("Reduce salah: %d", sum)
	}
	if !reflect.DeepEqual(xs, orig) {
		t.Fatalf("input berubah (melanggar immutability): %v", xs)
	}
}

func TestUniqueBySortedByCountBy(t *testing.T) {
	xs := []string{"b", "a", "b", "c", "a", "b"}
	if got := UniqueBy(xs, func(s string) string { return s }); !reflect.DeepEqual(got, []string{"b", "a", "c"}) {
		t.Fatalf("UniqueBy salah: %v", got)
	}

	sorted := SortedBy(xs, func(a, b string) bool { return a < b })
	if !reflect.DeepEqual(sorted, []string{"a", "a", "b", "b", "b", "c"}) {
		t.Fatalf("SortedBy salah: %v", sorted)
	}
	if xs[0] != "b" { // input tidak boleh berubah
		t.Fatalf("SortedBy mengubah input: %v", xs)
	}

	counts := CountBy(xs, func(s string) string { return s })
	want := []Counted[string]{{"b", 3}, {"a", 2}, {"c", 1}}
	if !reflect.DeepEqual(counts, want) {
		t.Fatalf("CountBy salah: %v", counts)
	}
}

func TestPipeAndFlatten(t *testing.T) {
	inc := func(x int) int { return x + 1 }
	dbl := func(x int) int { return x * 2 }
	if got := Pipe(inc, dbl)(3); got != 8 { // (3+1)*2
		t.Fatalf("Pipe salah: %d", got)
	}
	if got := Flatten([][]int{{1}, {}, {2, 3}}); !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Fatalf("Flatten salah: %v", got)
	}
}

func TestResult(t *testing.T) {
	boom := errors.New("boom")
	ok := Then(Ok(2), func(x int) Result[int] { return Ok(x * 10) })
	if v, err := ok.Unwrap(); err != nil || v != 20 {
		t.Fatalf("Then sukses salah: %v %v", v, err)
	}
	called := false
	bad := Then(Err[int](boom), func(x int) Result[int] { called = true; return Ok(x) })
	if called || !errors.Is(bad.err, boom) {
		t.Fatal("Then harus melewati fungsi saat sudah error")
	}
	if Err[int](boom).OrElse(7) != 7 {
		t.Fatal("OrElse salah")
	}
	if r := Try(func() (int, error) { return 0, boom }); r.IsOk() {
		t.Fatal("Try harus menangkap error")
	}
}

func TestRetryRecursive(t *testing.T) {
	var calls int32
	flaky := func() Result[string] {
		if atomic.AddInt32(&calls, 1) < 3 {
			return Err[string](errors.New("gagal"))
		}
		return Ok("berhasil")
	}
	r := Retry(context.Background(), 5, time.Millisecond, flaky)
	if v, err := r.Unwrap(); err != nil || v != "berhasil" || calls != 3 {
		t.Fatalf("Retry salah: v=%q err=%v calls=%d", v, err, calls)
	}

	calls = 0
	always := func() Result[int] { atomic.AddInt32(&calls, 1); return Err[int](errors.New("x")) }
	if r := Retry(context.Background(), 3, time.Millisecond, always); r.IsOk() || calls != 3 {
		t.Fatalf("Retry harus berhenti setelah 3 percobaan, calls=%d", calls)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls = 0
	Retry(ctx, 10, time.Hour, always)
	if calls != 1 {
		t.Fatalf("Retry harus berhenti jika context batal, calls=%d", calls)
	}
}

func TestParallelMapKeepsOrderAndRunsConcurrently(t *testing.T) {
	in := make([]int, 40)
	for i := range in {
		in[i] = i
	}
	var running, peak int32
	out := ParallelMap(8, in, func(x int) int {
		cur := atomic.AddInt32(&running, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if cur <= p || atomic.CompareAndSwapInt32(&peak, p, cur) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		atomic.AddInt32(&running, -1)
		return x * 2
	})
	for i, v := range out {
		if v != i*2 {
			t.Fatalf("urutan hasil rusak di indeks %d: %d", i, v)
		}
	}
	if peak < 2 {
		t.Fatalf("seharusnya berjalan paralel, peak=%d", peak)
	}
}

func TestYearRangeRecursive(t *testing.T) {
	if got := YearRange(2023, 2026); !reflect.DeepEqual(got, []int{2023, 2024, 2025, 2026}) {
		t.Fatalf("YearRange salah: %v", got)
	}
	if got := YearRange(2026, 2023); len(got) != 0 {
		t.Fatalf("YearRange terbalik harus kosong: %v", got)
	}
}
