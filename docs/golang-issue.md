Title: slices: Sort on floats does NaN checks in every comparison; most could use plain <

### Summary

On float element types, `slices.Sort` (and so `sort.Float64s`, which calls it) compares with `cmp.Less`, which checks both operands for NaN on every call. On amd64 that is three compares and five branches where `<` needs one of each. For ints and strings the checks fold away, so only floats pay.

Observe that after one partition around a non-NaN pivot, nothing right of the pivot can be NaN. That is, for any non-NaN `p`, `cmp.Less(NaN, p)` is true, so all NaNs go left. So `pdqsortOrdered` could hand every partition right of a non-NaN pivot to a copy that compares with plain `<`. Only the leftmost chain of partitions can still hold NaNs. On typical inputs that chain roughly halves at each step, so about 2n comparisons stay NaN-aware. When it shrinks slowly (bad pivots, or many NaNs), those comparisons are just the NaN-aware ones `slices.Sort` does today. The order is unchanged (NaNs first, then the rest as today).

On random float64 I found that an implementation that uses that observation takes 10–14% less time from n=1K to 10M on Intel, and 7–8% on an M1 Pro. With 1% NaNs or few unique values it's 8–14% on Intel and 6–8% on M1. At n=16 the gain is 1–3%. Sorted and reversed input is mostly level. The cost is about 4 KB more sort code per float type, about twice today's (see "Code size").

A stdlib-only proof of concept, with tests against `slices.Sort` and benchmarks, is at https://github.com/dlm/go-nan-float-sort. Its sorts are generated from `$GOROOT/src/slices/zsortordered.go`.

### The change

`slices.Sort` runs `pdqsortOrdered` (in `slices/zsortordered.go`). Its loop partitions the range around a pivot, recurses into the smaller side, and loops on the larger one, carrying a little state from one pass to the next: `limit` and two flags, `wasBalanced` and `wasPartitioned`.

The change adds `pdqsortPlainOrdered`, a copy of `pdqsortOrdered` and its helpers that compares with `<`. After each partition around a non-NaN pivot, the right side goes to the plain copy (the *hand-off*) and the left side stays NaN-aware. Otherwise the sort runs as today. If the right side is smaller, the plain copy sorts it in a recursive call. If it's larger, the plain copy continues the loop there, from the same state; `pdqsortPlainFromOrdered` takes the flags as parameters for that.

In `pdqsortOrdered`, the diff is:

```diff
 		leftLen, rightLen := mid-a, b-mid
 		balanceThreshold := length / 8
+		if !isNaN(data[mid]) {
+			// Everything right of a non-NaN pivot is >= it, so NaN-free:
+			// sort it with plain <. Only the left side can still hold NaNs.
+			if leftLen < rightLen {
+				// The loop would continue on the right: the plain copy does,
+				// with this partition's flags.
+				pdqsortOrdered(data, a, mid, limit)
+				pdqsortPlainFromOrdered(data, mid+1, b, limit, leftLen >= balanceThreshold, wasPartitioned)
+				return
+			}
+			// As in the else branch below, with the plain copy on the right.
+			wasBalanced = rightLen >= balanceThreshold
+			pdqsortPlainOrdered(data, mid+1, b, limit)
+			b = mid
+			continue
+		}
 		if leftLen < rightLen {
 			wasBalanced = leftLen >= balanceThreshold
```

**Why the output is the same.** Everything right of a non-NaN pivot is NaN-free, so on that side `<` and `cmp.Less` agree, and the plain copy makes the same moves today's code would. The one subtle spot is pdqsort's check for runs of equal values. It compares the pivot with `data[a-1]`, which is just outside the range. In the plain copy that element is always the hand-off pivot or an element of the handed-off range, so it's never NaN. A NaN pivot sends everything right, so there's no hand-off. The PoC's tests check the output against `slices.Sort` on random inputs mixed with NaNs, signed zeros, infinities and duplicates, and on non-float types.

**Recursion depth at most doubles.** A stack is a chain of NaN-aware calls followed by a chain of plain ones, each at most about lg(n) deep.

The change would go in `sort/gen_sort_variants.go`. The plain copy would be a new variant, and the hand-off only in the `Ordered` variant that `slices.Sort` uses.

### Results

In the results tables below, `std` is `slices.Sort` and `fused-float` is the change above with a test so that only float types link the NaN-aware copy (see "Code size"). Go 1.26.10, `-count 10`, on AC power; the raw output of both runs is in [`results/`](https://github.com/dlm/go-nan-float-sort/tree/main/results). Each timed iteration copies an input into a buffer and sorts it, so the times include the same copy for both. Repeated runs moved individual rows by up to about 3 percentage points. Both run side by side in one test binary, which makes them sensitive to code layout; for a change to `slices`, I'd compare a stock and a patched standard library instead.

On both machines, when the same input of up to about 100K elements is sorted repeatedly, the branch predictor learns the sort's branch pattern, which inflates both the speed and the gain of `fused-float`. So each benchmark rotates through up to 16,384 inputs (about 1M elements in total), one per sort. `BenchmarkDistinct` in the repository measures the effect.

Intel Core Ultra X7 358H (linux/amd64):

```
goos: linux
goarch: amd64
pkg: github.com/dlm/go-nan-float-sort
cpu: Intel(R) Core(TM) Ultra X7 358H
                                      │     std     │             fused-float             │
                                      │   sec/op    │   sec/op     vs base                │
Float64/random/n=16-16                  234.9n ± 3%   227.8n ± 2%   -3.02% (p=0.007 n=10)
Float64/random/n=1000-16                39.81µ ± 2%   35.74µ ± 3%  -10.25% (p=0.000 n=10)
Float64/random/n=100000-16              6.552m ± 3%   5.746m ± 2%  -12.30% (p=0.000 n=10)
Float64/random/n=10000000-16            904.2m ± 3%   780.8m ± 3%  -13.64% (p=0.000 n=10)
Float64/sorted/n=16-16                  18.02n ± 1%   18.45n ± 3%   +2.36% (p=0.035 n=10)
Float64/sorted/n=1000-16                741.8n ± 3%   740.6n ± 2%        ~ (p=0.699 n=10)
Float64/sorted/n=100000-16              77.68µ ± 3%   79.25µ ± 3%   +2.02% (p=0.035 n=10)
Float64/sorted/n=10000000-16            14.23m ± 1%   14.31m ± 1%        ~ (p=0.190 n=10)
Float64/reversed/n=16-16                40.65n ± 3%   37.58n ± 4%   -7.55% (p=0.000 n=10)
Float64/reversed/n=1000-16              968.0n ± 4%   981.2n ± 2%        ~ (p=0.646 n=10)
Float64/reversed/n=100000-16            106.5µ ± 3%   103.4µ ± 3%   -2.87% (p=0.019 n=10)
Float64/reversed/n=10000000-16          17.59m ± 1%   17.48m ± 1%        ~ (p=0.052 n=10)
Float64/few-unique/n=16-16              235.4n ± 3%   228.8n ± 2%   -2.82% (p=0.001 n=10)
Float64/few-unique/n=1000-16            17.44µ ± 2%   15.66µ ± 3%  -10.24% (p=0.000 n=10)
Float64/few-unique/n=100000-16          1.592m ± 2%   1.427m ± 3%  -10.38% (p=0.000 n=10)
Float64/few-unique/n=10000000-16        169.2m ± 3%   155.6m ± 3%   -8.03% (p=0.000 n=10)
Float64/random-1pct-nan/n=16-16         239.1n ± 3%   232.7n ± 2%   -2.68% (p=0.004 n=10)
Float64/random-1pct-nan/n=1000-16       40.71µ ± 3%   36.12µ ± 3%  -11.27% (p=0.000 n=10)
Float64/random-1pct-nan/n=100000-16     6.572m ± 2%   5.722m ± 3%  -12.93% (p=0.000 n=10)
Float64/random-1pct-nan/n=10000000-16   902.4m ± 3%   779.7m ± 3%  -13.59% (p=0.000 n=10)
Int64/random/n=100000-16                4.917m ± 3%   4.898m ± 3%        ~ (p=0.315 n=10)
geomean                                 115.0µ        108.5µ        -5.71%
```

Apple M1 Pro (darwin/arm64):

```
goos: darwin
goarch: arm64
pkg: github.com/dlm/go-nan-float-sort
cpu: Apple M1 Pro
                                      │     std     │             fused-float             │
                                      │   sec/op    │   sec/op     vs base                │
Float64/random/n=16-10                  242.9n ± 0%   239.9n ± 0%   -1.21% (p=0.000 n=10)
Float64/random/n=1000-10                43.30µ ± 0%   40.40µ ± 0%   -6.70% (p=0.000 n=10)
Float64/random/n=100000-10              7.199m ± 0%   6.605m ± 0%   -8.26% (p=0.000 n=10)
Float64/random/n=10000000-10            997.0m ± 0%   917.8m ± 1%   -7.94% (p=0.000 n=10)
Float64/sorted/n=16-10                  22.26n ± 0%   23.14n ± 0%   +4.00% (p=0.000 n=10)
Float64/sorted/n=1000-10                953.5n ± 1%   941.1n ± 0%   -1.31% (p=0.000 n=10)
Float64/sorted/n=100000-10              95.29µ ± 0%   90.84µ ± 0%   -4.67% (p=0.000 n=10)
Float64/sorted/n=10000000-10            9.687m ± 0%   9.690m ± 0%        ~ (p=0.190 n=10)
Float64/reversed/n=16-10                61.30n ± 0%   53.38n ± 0%  -12.91% (p=0.000 n=10)
Float64/reversed/n=1000-10              1.183µ ± 0%   1.197µ ± 1%   +1.18% (p=0.000 n=10)
Float64/reversed/n=100000-10            121.8µ ± 0%   121.4µ ± 2%   -0.32% (p=0.000 n=10)
Float64/reversed/n=10000000-10          12.79m ± 3%   12.43m ± 0%   -2.82% (p=0.000 n=10)
Float64/few-unique/n=16-10              242.5n ± 0%   238.1n ± 0%   -1.81% (p=0.000 n=10)
Float64/few-unique/n=1000-10            19.75µ ± 0%   18.47µ ± 0%   -6.48% (p=0.000 n=10)
Float64/few-unique/n=100000-10          1.757m ± 0%   1.655m ± 0%   -5.79% (p=0.000 n=10)
Float64/few-unique/n=10000000-10        179.6m ± 0%   168.2m ± 0%   -6.38% (p=0.000 n=10)
Float64/random-1pct-nan/n=16-10         244.5n ± 0%   240.7n ± 0%   -1.51% (p=0.000 n=10)
Float64/random-1pct-nan/n=1000-10       43.48µ ± 0%   40.54µ ± 0%   -6.74% (p=0.000 n=10)
Float64/random-1pct-nan/n=100000-10     7.155m ± 0%   6.582m ± 0%   -8.02% (p=0.000 n=10)
Float64/random-1pct-nan/n=10000000-10   985.0m ± 0%   925.4m ± 0%   -6.05% (p=0.000 n=10)
Int64/random/n=100000-10                5.450m ± 3%   5.259m ± 1%   -3.51% (p=0.001 n=10)
geomean                                 124.7µ        119.4µ        -4.23%
```

Ints can get faster too. On Apple M1, `BenchmarkInt64` takes 3.5% less time (on Intel it's level), most likely because the float test sends ints straight to the plain copy. The NaN checks fold away for ints, but inside generic code a load from the sort's dictionary and a nil check of it stay on every comparison. Part of the float gain is probably the same overhead.

I also tried a NaN pre-pass: move NaNs to the front, then sort the rest with `<`. It gains about as much on random input, but it slows sorted and reversed input by up to 8% on Intel and 42% on M1. `pdqsort` already handles those in about one pass, and the extra pass isn't vectorized.

### Code size

The change adds a second copy of the sort. Without any additional modifications, generic code would link both copies for every element type, which doubles the size of sort code, even for types that don't need a NaN-aware sort, such as ints and strings. I limited the extra code to float types with the following float test. It's one way to do that; the change itself doesn't depend on it.

```go
func Sort[S ~[]E, E cmp.Ordered](x S) {
	n := len(x)
	limit := bits.Len(uint(n))
	mayBeNaN := false
	// Floats are only 4 or 8 bytes (the spec fixes their sizes). A new float
	// type of another size would fall through to the plain copy: add a case.
	switch unsafe.Sizeof(*new(E)) {
	case 4:
		one := E('\x01')
		mayBeNaN = *(*uint32)(unsafe.Pointer(&one)) != 1
	case 8:
		one := E('\x01')
		mayBeNaN = *(*uint64)(unsafe.Pointer(&one)) != 1
	}
	if mayBeNaN {
		pdqsortOrdered(x, 0, n, limit)
		return
	}
	pdqsortPlainOrdered(x, 0, n, limit)
}
```

For 4- and 8-byte types, `Sort` converts 1 to `E` and reads the bits back as an unsigned integer of the same size: an integer type reads back 1 and a float doesn't. The compiler builds one instance of `Sort` per shape and `mayBeNaN` folds to a constant in each, so the NaN-aware copy is only linked for types that may hold NaN. If it didn't fold, both copies would just be linked.

Only `~float32` and `~float64` can hold NaN, and the spec fixes them at 4 or 8 bytes in IEEE 754, so a float never reads back as 1. Any other type sorts correctly with either copy, so a wrong answer from the test costs only code size. That happens for strings on 32-bit platforms: a string is 8 bytes, and its header, read through `unsafe`, never reads as 1, so strings link both copies (about 6 KB more on 386). I couldn't find a version that rules them out and still folds.

`sizes.sh` in the repository builds small programs that sort the listed types and sums the size of their sort functions (linux/amd64):

| types sorted                                |    std | without float test | with float test |
|---------------------------------------------|-------:|-------------------:|----------------:|
| int                                         |  3,632 |              7,268 |           3,664 |
| float64                                     |  4,033 |              7,943 |           8,046 |
| int, float64, string                        | 14,941 |             29,640 |          18,866 |
| int, int32, uint8, float64, float32, string | 26,145 |             51,994 |          34,154 |

With the float test, each float type adds about 4 KB, and speed on floats is the same with or without it (within about 1%, and about 3% at most). Non-float types keep a single copy, within 2% of today's size.

I tried two other tests. A type switch on `any(*new(E))` doesn't fold, because it reads the shape's dictionary. Arithmetic tests such as `f+1 == f` at 2^54 do fold, but need dozens of lines, because `cmp.Ordered` allows only `+`.

### Questions

- Is the extra code for float types acceptable for this speedup?
- Is `unsafe` acceptable in `slices` for the float test, or is there a preferred way? Ideally one that also folds for strings on 32-bit platforms.
- Separately, is the dictionary load `cmp.Less` leaves in generic code worth its own issue? I'm happy to look into it.

Related: #61027 (dual-pivot quicksort in `slices`).

I'd like to send the CL if this is wanted.
