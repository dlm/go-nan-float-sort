package nanfloatsort

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

type celsius float64

var sorts = []struct {
	name string
	f64  func([]float64)
	i64  func([]int64)
}{
	{"std", slices.Sort[[]float64], slices.Sort[[]int64]},
	{"prepass", SortPrepass[[]float64], SortPrepass[[]int64]},
	{"fused", SortFused[[]float64], SortFused[[]int64]},
	{"fused-float", SortFusedFloat[[]float64], SortFusedFloat[[]int64]},
}

// same reports whether a and b hold the same values in order, counting
// any two NaNs as equal.
func same[E cmp.Ordered](a, b []E) bool {
	for i := range a {
		if !(a[i] == b[i] || (isNaN(a[i]) && isNaN(b[i]))) {
			return false
		}
	}
	return len(a) == len(b)
}

// check sorts s with every variant and compares against slices.Sort.
func check[E cmp.Ordered](t *testing.T, name string, s []E) {
	t.Helper()
	want := slices.Clone(s)
	slices.Sort(want)
	for impl, sort := range map[string]func([]E){
		"prepass": SortPrepass[[]E], "fused": SortFused[[]E], "fused-float": SortFusedFloat[[]E],
	} {
		got := slices.Clone(s)
		sort(got)
		if !same(want, got) {
			t.Fatalf("%s/%s: n=%d differs from slices.Sort", impl, name, len(s))
		}
	}
}

func TestInputs(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, in := range inputs {
		for _, n := range []int{0, 1, 2, 7, 12, 13, 50, 1000, 100_000} {
			check(t, in.name, in.gen(r, n))
		}
	}
	check(t, "specials", []float64{0, math.Copysign(0, -1), math.Inf(1), math.NaN(), math.Inf(-1), -1, math.NaN()})
}

// TestRandomSpecials mixes NaNs, signed zeros, infinities and duplicates
// at varying densities.
func TestRandomSpecials(t *testing.T) {
	specials := []float64{math.NaN(), 0, math.Copysign(0, -1), math.Inf(1), math.Inf(-1), 1, -1}
	r := rand.New(rand.NewPCG(3, 4))
	for iter := range 20000 {
		n := r.IntN(300)
		if iter%100 == 0 {
			n = r.IntN(20000)
		}
		density := r.Float64()
		s := make([]float64, n)
		for i := range s {
			if r.Float64() < density {
				s[i] = specials[r.IntN(len(specials))]
			} else {
				s[i] = float64(r.IntN(50))
			}
		}
		check(t, fmt.Sprintf("density=%.2f", density), s)
	}
}

// TestTypes covers a named float (same shape as float64, so it takes the
// NaN-aware path), float32, and non-float shapes that skip it.
func TestTypes(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for range 2000 {
		n := r.IntN(500)
		c := make([]celsius, n)
		f32 := make([]float32, n)
		i8 := make([]int8, n)
		u := make([]uint, n)
		s := make([]string, n)
		for i := range n {
			c[i] = celsius(r.NormFloat64())
			f32[i] = float32(r.NormFloat64())
			if r.IntN(4) == 0 {
				c[i] = celsius(math.NaN())
				f32[i] = float32(math.NaN())
			}
			i8[i] = int8(r.Int())
			u[i] = uint(r.Uint64())
			s[i] = string(rune('a' + r.IntN(26)))
		}
		check(t, "celsius", c)
		check(t, "float32", f32)
		check(t, "int8", i8)
		check(t, "uint", u)
		check(t, "string", s)
	}
}

type input struct {
	name string
	gen  func(r *rand.Rand, n int) []float64
}

var inputs = []input{
	{"random", func(r *rand.Rand, n int) []float64 {
		s := make([]float64, n)
		for i := range s {
			s[i] = r.Float64()
		}
		return s
	}},
	{"sorted", func(_ *rand.Rand, n int) []float64 {
		s := make([]float64, n)
		for i := range s {
			s[i] = float64(i)
		}
		return s
	}},
	{"reversed", func(_ *rand.Rand, n int) []float64 {
		s := make([]float64, n)
		for i := range s {
			s[i] = float64(n - i)
		}
		return s
	}},
	{"few-unique", func(r *rand.Rand, n int) []float64 {
		s := make([]float64, n)
		for i := range s {
			s[i] = float64(r.IntN(16))
		}
		return s
	}},
	{"random-1pct-nan", func(r *rand.Rand, n int) []float64 {
		s := make([]float64, n)
		for i := range s {
			s[i] = r.Float64()
			if r.IntN(100) == 0 {
				s[i] = math.NaN()
			}
		}
		return s
	}},
}

// distinct returns how many different inputs a benchmark of size n
// rotates through, one per sort: enough that the branch predictor can't
// memorize them (see BenchmarkDistinct), within about 1M elements in total.
// At n=16 the predictor learns all of 64 inputs, and misses only level off
// from about 16K (experiments/predictor-curve). From 100K up, nothing is
// memorized, so one is enough.
func distinct(n int) int {
	return max(1, min(16384, (1<<20)/max(n, 1)))
}

func BenchmarkFloat64(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, in := range inputs {
		for _, n := range []int{16, 1000, 100_000, 10_000_000} {
			srcs := make([][]float64, distinct(n))
			for i := range srcs {
				srcs[i] = in.gen(r, n)
			}
			for _, s := range sorts {
				b.Run(fmt.Sprintf("%s/n=%d/impl=%s", in.name, n, s.name), func(b *testing.B) {
					buf := make([]float64, n)
					b.SetBytes(int64(8 * n))
					i := 0
					for b.Loop() {
						copy(buf, srcs[i%len(srcs)])
						s.f64(buf)
						i++
					}
				})
			}
		}
	}
}

// BenchmarkInt64 sorts ints, where cmp.Less's NaN checks fold away, so any
// change comes from the rest of its cost (see README.md).
func BenchmarkInt64(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 2))
	src := make([]int64, 100_000)
	for i := range src {
		src[i] = r.Int64()
	}
	for _, s := range sorts {
		b.Run("random/n=100000/impl="+s.name, func(b *testing.B) {
			buf := make([]int64, len(src))
			b.SetBytes(int64(8 * len(src)))
			for b.Loop() {
				copy(buf, src)
				s.i64(buf)
			}
		})
	}
}
