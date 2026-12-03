package nanfloatsort

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

// BenchmarkDistinct sorts random float64s, rotating through k different
// inputs, one per iteration. With k=1 every iteration sorts the same input,
// so the branch predictor can learn its branch sequence; with large k it
// can't.
func BenchmarkDistinct(b *testing.B) {
	for _, n := range []int{16, 1000, 100_000} {
		for _, k := range []int{1, 64} {
			r := rand.New(rand.NewPCG(1, 2))
			srcs := make([][]float64, k)
			for i := range srcs {
				srcs[i] = make([]float64, n)
				for j := range srcs[i] {
					srcs[i][j] = r.Float64()
				}
			}
			for _, s := range sorts {
				if s.name != "std" && s.name != "fused" {
					continue
				}
				b.Run(fmt.Sprintf("n=%d/k=%d/impl=%s", n, k, s.name), func(b *testing.B) {
					buf := make([]float64, n)
					b.SetBytes(int64(8 * n))
					i := 0
					for b.Loop() {
						copy(buf, srcs[i%k])
						s.f64(buf)
						i++
					}
				})
			}
		}
	}
}
