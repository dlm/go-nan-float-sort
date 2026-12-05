Title: slices: Sort on floats does NaN checks in every comparison; most could use plain <

### Summary

On float element types, `slices.Sort` compares with `cmp.Less`, which checks both operands for NaN on every call. That is three compares and five branches where `<` needs one of each. For ints and strings the checks fold away, so only floats pay.

Observe that after one partition around a non-NaN pivot, nothing right of the pivot can be NaN. That is, for any non-NaN `p`, `cmp.Less(NaN, p)` is true, so all NaNs go left. So `pdqsortOrdered` could hand every partition right of a non-NaN pivot to a copy that compares with plain `<`. Only the leftmost chain of partitions can still hold NaNs. On typical inputs that chain roughly halves at each step, so about 2n comparisons stay NaN-aware. When it shrinks slowly (bad pivots, or many NaNs), those comparisons are just the NaN-aware ones `slices.Sort` does today. The order is unchanged (NaNs first, then the rest as today).

On random float64 I found that an implementation that uses that observation takes 9–11% less time at every size from n=16 to 10M on Intel, and 7–9% on an M1 Pro. With 1% NaNs or few unique values it's 8–12% on Intel and 6–9% on M1. Sorted and reversed input is level.

A stdlib-only proof of concept, with tests against `slices.Sort` and benchmarks, is at https://github.com/dlm/go-nan-float-sort. Its sorts are generated from `$GOROOT/src/slices/zsortordered.go`.

### The change

In the generated `pdqsortOrdered`, right after the partition:

```go
leftLen, rightLen := mid-a, b-mid
balanceThreshold := length / 8
if !isNaN(data[mid]) {
	// Everything right of a non-NaN pivot is >= it, so NaN-free:
	// sort it with plain <. Only the left side can still hold NaNs.
	if leftLen < rightLen {
		pdqsortOrdered(data, a, mid, limit)
		pdqsortPlainOrdered(data, mid+1, b, limit)
		return
	}
	wasBalanced = rightLen >= balanceThreshold
	pdqsortPlainOrdered(data, mid+1, b, limit)
	b = mid
	continue
}
```

`pdqsortPlainOrdered` and its helpers are the same code with `cmp.Less(a, b)` replaced by `a < b`. A NaN pivot sends everything right, so both sides stay NaN-aware. The recursion bound still holds: each copy recurses only into the smaller side, and the plain copy never calls back, so the depth is at most about 2 lg(n).

The change would go in `sort/gen_sort_variants.go`. It would add `pdqsortPlainOrdered` and its helpers as a new variant and emit the hand-off only in the `Ordered` variant.


### Results

In the results tables below, `std` is `slices.Sort` and `fused-float` is the change above with a test so that only float types link the NaN-aware copy (see "Code size"). Go 1.26.10, `-count 10`, on AC power.

I found that when repeatedly sorting the same input of fewer than 100K elements, it seems that the branch predictor learns the sort's branching pattern, which inflates both the speed and the gain of `fused-float`. To address this, each benchmark rotates through up to 64 different inputs, one per sort. `BenchmarkDistinct` in the repository provides experimental data for this finding. I am writing it up in more detail; I'll add a link when it's done.

Intel Core Ultra X7 358H (linux/amd64):

```
goos: linux
goarch: amd64
pkg: github.com/dlm/go-nan-float-sort
cpu: Intel(R) Core(TM) Ultra X7 358H
                                      │     std     │             fused-float             │
                                      │   sec/op    │   sec/op     vs base                │
Float64/random/n=16-16                  60.69n ± 2%   54.76n ± 4%   -9.77% (p=0.000 n=10)
Float64/random/n=1000-16                39.58µ ± 2%   35.92µ ± 1%   -9.24% (p=0.000 n=10)
Float64/random/n=100000-16              6.478m ± 3%   5.805m ± 2%  -10.39% (p=0.000 n=10)
Float64/random/n=10000000-16            901.5m ± 4%   801.1m ± 1%  -11.14% (p=0.000 n=10)
Float64/sorted/n=16-16                  18.06n ± 2%   17.96n ± 7%        ~ (p=0.985 n=10)
Float64/sorted/n=1000-16                711.0n ± 4%   709.2n ± 2%        ~ (p=0.796 n=10)
Float64/sorted/n=100000-16              80.18µ ± 2%   77.91µ ± 3%   -2.82% (p=0.019 n=10)
Float64/sorted/n=10000000-16            13.83m ± 2%   13.89m ± 1%        ~ (p=0.796 n=10)
Float64/reversed/n=16-16                40.44n ± 4%   37.56n ± 2%   -7.13% (p=0.000 n=10)
Float64/reversed/n=1000-16              913.9n ± 2%   922.9n ± 4%        ~ (p=0.315 n=10)
Float64/reversed/n=100000-16            104.8µ ± 4%   106.2µ ± 3%        ~ (p=0.684 n=10)
Float64/reversed/n=10000000-16          18.37m ± 1%   18.42m ± 1%        ~ (p=0.529 n=10)
Float64/few-unique/n=16-16              63.84n ± 3%   56.62n ± 2%  -11.31% (p=0.000 n=10)
Float64/few-unique/n=1000-16            17.03µ ± 2%   15.50µ ± 3%   -9.02% (p=0.000 n=10)
Float64/few-unique/n=100000-16          1.595m ± 4%   1.468m ± 2%   -7.97% (p=0.000 n=10)
Float64/few-unique/n=10000000-16        175.4m ± 4%   162.1m ± 2%   -7.58% (p=0.000 n=10)
Float64/random-1pct-nan/n=16-16         61.11n ± 2%   55.22n ± 1%   -9.65% (p=0.000 n=10)
Float64/random-1pct-nan/n=1000-16       40.64µ ± 3%   36.33µ ± 4%  -10.59% (p=0.000 n=10)
Float64/random-1pct-nan/n=100000-16     6.617m ± 2%   5.839m ± 2%  -11.77% (p=0.000 n=10)
Float64/random-1pct-nan/n=10000000-16   895.4m ± 5%   792.2m ± 4%  -11.52% (p=0.000 n=10)
geomean                                 77.66µ        72.60µ        -6.51%
```

Apple M1 Pro (darwin/arm64):

```
goos: darwin
goarch: arm64
pkg: github.com/dlm/go-nan-float-sort
cpu: Apple M1 Pro
                                      │     std     │             fused-float             │
                                      │   sec/op    │   sec/op     vs base                │
Float64/random/n=16-10                  77.14n ± 0%   71.90n ± 0%   -6.79% (p=0.000 n=10)
Float64/random/n=1000-10                42.89µ ± 0%   39.52µ ± 0%   -7.87% (p=0.000 n=10)
Float64/random/n=100000-10              7.164m ± 0%   6.585m ± 0%   -8.08% (p=0.000 n=10)
Float64/random/n=10000000-10            994.7m ± 0%   905.2m ± 0%   -8.99% (p=0.000 n=10)
Float64/sorted/n=16-10                  22.42n ± 0%   22.90n ± 0%   +2.14% (p=0.000 n=10)
Float64/sorted/n=1000-10                939.9n ± 0%   940.8n ± 0%        ~ (p=0.516 n=10)
Float64/sorted/n=100000-10              91.75µ ± 4%   95.08µ ± 1%        ~ (p=0.052 n=10)
Float64/sorted/n=10000000-10            9.859m ± 1%   9.919m ± 1%        ~ (p=0.143 n=10)
Float64/reversed/n=16-10                60.74n ± 0%   53.75n ± 0%  -11.50% (p=0.000 n=10)
Float64/reversed/n=1000-10              1.180µ ± 0%   1.181µ ± 0%        ~ (p=0.143 n=10)
Float64/reversed/n=100000-10            119.6µ ± 4%   118.3µ ± 0%        ~ (p=0.143 n=10)
Float64/reversed/n=10000000-10          12.50m ± 1%   12.52m ± 1%        ~ (p=0.247 n=10)
Float64/few-unique/n=16-10              79.22n ± 0%   73.45n ± 0%   -7.29% (p=0.000 n=10)
Float64/few-unique/n=1000-10            19.24µ ± 0%   17.46µ ± 0%   -9.26% (p=0.000 n=10)
Float64/few-unique/n=100000-10          1.769m ± 0%   1.666m ± 0%   -5.80% (p=0.000 n=10)
Float64/few-unique/n=10000000-10        188.0m ± 0%   176.8m ± 0%   -5.94% (p=0.000 n=10)
Float64/random-1pct-nan/n=16-10         76.61n ± 0%   72.20n ± 0%   -5.75% (p=0.000 n=10)
Float64/random-1pct-nan/n=1000-10       42.85µ ± 0%   39.77µ ± 1%   -7.20% (p=0.000 n=10)
Float64/random-1pct-nan/n=100000-10     7.157m ± 0%   6.597m ± 0%   -7.83% (p=0.000 n=10)
Float64/random-1pct-nan/n=10000000-10   987.3m ± 0%   899.4m ± 0%   -8.90% (p=0.000 n=10)
geomean                                 86.63µ        82.40µ        -4.87%
```

`BenchmarkInt64` (random, n=100K) is also 3–4% faster with the change (steady on M1, one of two runs on Intel), because ints go to the plain copy. One observation from that: inside generic code, `cmp.Less` on ints still costs something. Its NaN checks fold away, but a load of its dictionary and a nil check of it stay on every comparison. For int64, `partitionOrdered` is 427 bytes and the plain copy's 395. Part of the float gain is probably the same overhead. I haven't dug into why the load survives, but I'd be glad to look into it if that would help.

The proof of concept benchmarks the copies side by side in one test binary, which also makes them sensitive to code layout. For a change to `slices`, I'd compare a stock and a patched toolchain instead.

A NaN pre-pass (move NaNs to the front, then sort with `<`) was also tried. It gains about as much on random input (more at n=16 on Intel), but it slows sorted and reversed input: by up to 12% on Intel and up to 38% on M1, because pdqsort already handles those in about one pass, and the extra pass isn't vectorized.

### Code size

Sort-code bytes linked into small programs (`./sizes.sh`, linux/amd64):

| types sorted | std | without float test | with float test |
|---|---|---|---|
| int | 3,632 | 7,130 | 3,577 |
| float64 | 4,033 | 7,820 | 7,923 |
| int, float64, string | 14,941 | 29,252 | 18,581 |
| int, int32, uint8, float64, float32, string | 26,145 | 51,239 | 33,583 |

Without a float test, every element type links both copies, which doubles the sort code. With it, non-float types keep a single copy and each float type adds about 3.9 KB. The test has to fold per shape:

```go
isFloat := false
switch unsafe.Sizeof(*new(E)) {
case 4:
	one := E('\x01')
	isFloat = *(*uint32)(unsafe.Pointer(&one)) != 1
case 8:
	one := E('\x01')
	isFloat = *(*uint64)(unsafe.Pointer(&one)) != 1
}
```

A type switch on `any(*new(E))` doesn't fold, because it reads the shape's dictionary. Arithmetic tests that fold, such as `f+1 == f` at 2^54, need dozens of lines, because `cmp.Ordered` allows only `+`. Correctness never depends on the folding. If the test didn't fold, both copies would be linked. I'm happy to use a better way to tell floats apart if there is one, or to drop the test and accept the larger size if that's preferred; speed on floats is the same either way (within about 1%).

### Questions

- Is the extra code for float types acceptable for this speedup?
- Is `unsafe` acceptable in `slices` for the float test, or is there a preferred way?
- Separately, is the dictionary load `cmp.Less` leaves in generic code worth its own issue? I'm happy to look into it.

Related: #61027 (dual-pivot quicksort in `slices`).

I'd like to send the CL if this is wanted.
