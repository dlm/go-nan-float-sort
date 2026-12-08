Title: slices: Sort on floats does NaN checks in every comparison; most could use plain <

### Summary

On float element types, `slices.Sort` (and so `sort.Float64s`, which calls it) compares with `cmp.Less`, which checks both operands for NaN on every call. On amd64 that is three compares and five branches where `<` needs one of each. For ints and strings the checks fold away, so only floats pay.

Observe that after one partition around a non-NaN pivot, nothing right of the pivot can be NaN. That is, for any non-NaN `p`, `cmp.Less(NaN, p)` is true, so all NaNs go left. So `pdqsortOrdered` could hand every partition right of a non-NaN pivot to a copy that compares with plain `<`. Only the leftmost chain of partitions can still hold NaNs. On typical inputs that chain roughly halves at each step, so about 2n comparisons stay NaN-aware. When it shrinks slowly (bad pivots, or many NaNs), those comparisons are just the NaN-aware ones `slices.Sort` does today. The order is unchanged (NaNs first, then the rest as today).

On random float64 I found that an implementation that uses that observation takes 8–11% less time from n=1K to 10M on Intel, and 7–10% on an M1 Pro. With 1% NaNs or few unique values it's 8–13% on Intel and 6–9% on M1. At n=16 the gain is 1–3%. Sorted and reversed input is mostly level. The cost is about 4 KB more sort code per float type (see "Code size").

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
		// Continue on the right as the loop would, with this partition's flags.
		pdqsortPlainFromOrdered(data, mid+1, b, limit, leftLen >= balanceThreshold, wasPartitioned)
		return
	}
	wasBalanced = rightLen >= balanceThreshold
	pdqsortPlainOrdered(data, mid+1, b, limit)
	b = mid
	continue
}
```

`pdqsortPlainOrdered` and its helpers are the same code with `cmp.Less(a, b)` replaced by `a < b`. `pdqsortPlainFromOrdered` is its loop with `wasBalanced` and `wasPartitioned` as parameters, so the larger right side continues with the state stock code would carry; `pdqsortPlainOrdered` calls it with both true. The plain copy's duplicate check compares against `data[a-1]`, which right after the hand-off is the non-NaN pivot. A NaN pivot sends everything right, so both sides stay NaN-aware. The recursion bound still holds: each copy recurses only into the smaller side, and the plain copy never calls back, so the depth is at most about 2 lg(n).

The change would go in `sort/gen_sort_variants.go`. It would add `pdqsortPlainOrdered` and its helpers as a new variant and emit the hand-off only in the `Ordered` variant. `Sort` itself gains a test that sends non-float types straight to the plain copy; see "Code size".

### Results

In the results tables below, `std` is `slices.Sort` and `fused-float` is the change above with a test so that only float types link the NaN-aware copy (see "Code size"). Go 1.26.10, `-count 10`, on AC power. Each timed iteration copies an input into a buffer and sorts it, so the times include the same copy for both. Both run side by side in one test binary, which makes them sensitive to code layout; for a change to `slices`, I'd compare a stock and a patched standard library instead.

I found that when repeatedly sorting the same input of fewer than 100K elements, it seems that the branch predictor learns the sort's branching pattern, which inflates both the speed and the gain of `fused-float`. To address this, each benchmark rotates through up to 16,384 different inputs (about 1M elements in total), one per sort (sorted and reversed inputs are the same every time, so rotation doesn't change them). `BenchmarkDistinct` in the repository provides experimental data for this finding. I am writing it up in more detail; I'll add a link when it's done.

Intel Core Ultra X7 358H (linux/amd64):

```
goos: linux
goarch: amd64
pkg: github.com/dlm/go-nan-float-sort
cpu: Intel(R) Core(TM) Ultra X7 358H
                                      │     std     │             fused-float             │
                                      │   sec/op    │   sec/op     vs base                │
Float64/random/n=16-16                  233.8n ± 2%   229.3n ± 3%   -1.95% (p=0.006 n=10)
Float64/random/n=1000-16                39.81µ ± 2%   36.65µ ± 1%   -7.96% (p=0.000 n=10)
Float64/random/n=100000-16              6.481m ± 2%   5.892m ± 1%   -9.08% (p=0.000 n=10)
Float64/random/n=10000000-16            904.2m ± 3%   802.5m ± 3%  -11.25% (p=0.000 n=10)
Float64/sorted/n=16-16                  18.14n ± 3%   18.04n ± 5%        ~ (p=0.566 n=10)
Float64/sorted/n=1000-16                746.9n ± 3%   742.7n ± 3%        ~ (p=0.670 n=10)
Float64/sorted/n=100000-16              78.35µ ± 2%   78.30µ ± 1%        ~ (p=1.000 n=10)
Float64/sorted/n=10000000-16            14.65m ± 1%   14.48m ± 0%   -1.12% (p=0.019 n=10)
Float64/reversed/n=16-16                41.26n ± 3%   37.99n ± 3%   -7.93% (p=0.000 n=10)
Float64/reversed/n=1000-16              973.2n ± 2%   977.9n ± 3%        ~ (p=0.105 n=10)
Float64/reversed/n=100000-16            104.6µ ± 2%   103.2µ ± 2%        ~ (p=0.143 n=10)
Float64/reversed/n=10000000-16          18.34m ± 1%   18.35m ± 1%        ~ (p=0.971 n=10)
Float64/few-unique/n=16-16              232.4n ± 3%   227.8n ± 2%   -1.98% (p=0.008 n=10)
Float64/few-unique/n=1000-16            17.64µ ± 3%   16.06µ ± 3%   -8.99% (p=0.000 n=10)
Float64/few-unique/n=100000-16          1.595m ± 3%   1.435m ± 3%  -10.06% (p=0.000 n=10)
Float64/few-unique/n=10000000-16        169.5m ± 3%   155.5m ± 2%   -8.28% (p=0.000 n=10)
Float64/random-1pct-nan/n=16-16         240.0n ± 2%   232.8n ± 2%   -3.00% (p=0.005 n=10)
Float64/random-1pct-nan/n=1000-16       40.43µ ± 2%   36.61µ ± 2%   -9.46% (p=0.000 n=10)
Float64/random-1pct-nan/n=100000-16     6.481m ± 2%   5.815m ± 2%  -10.27% (p=0.000 n=10)
Float64/random-1pct-nan/n=10000000-16   912.6m ± 2%   795.8m ± 2%  -12.80% (p=0.000 n=10)
Int64/random/n=100000-16                4.908m ± 1%   4.724m ± 3%   -3.76% (p=0.000 n=10)
geomean                                 115.4µ        109.3µ        -5.33%
```

Apple M1 Pro (darwin/arm64):

```
goos: darwin
goarch: arm64
pkg: github.com/dlm/go-nan-float-sort
cpu: Apple M1 Pro
                                      │     std      │             fused-float             │
                                      │    sec/op    │   sec/op     vs base                │
Float64/random/n=16-10                   242.9n ± 0%   239.7n ± 0%   -1.32% (p=0.000 n=10)
Float64/random/n=1000-10                 43.28µ ± 0%   40.46µ ± 0%   -6.52% (p=0.000 n=10)
Float64/random/n=100000-10               7.190m ± 0%   6.706m ± 1%   -6.73% (p=0.000 n=10)
Float64/random/n=10000000-10            1008.1m ± 0%   911.1m ± 1%   -9.62% (p=0.000 n=10)
Float64/sorted/n=16-10                   22.23n ± 0%   22.80n ± 0%   +2.56% (p=0.000 n=10)
Float64/sorted/n=1000-10                 942.1n ± 0%   942.3n ± 0%        ~ (p=0.985 n=10)
Float64/sorted/n=100000-10               91.22µ ± 5%   92.06µ ± 2%        ~ (p=0.363 n=10)
Float64/sorted/n=10000000-10             9.685m ± 0%   9.689m ± 0%        ~ (p=0.247 n=10)
Float64/reversed/n=16-10                 61.34n ± 0%   53.57n ± 0%  -12.65% (p=0.000 n=10)
Float64/reversed/n=1000-10               1.182µ ± 0%   1.184µ ± 0%   +0.17% (p=0.004 n=10)
Float64/reversed/n=100000-10             120.4µ ± 0%   116.6µ ± 0%   -3.16% (p=0.000 n=10)
Float64/reversed/n=10000000-10           12.41m ± 0%   12.49m ± 3%   +0.62% (p=0.000 n=10)
Float64/few-unique/n=16-10               242.7n ± 0%   238.0n ± 0%   -1.94% (p=0.000 n=10)
Float64/few-unique/n=1000-10             19.74µ ± 0%   18.46µ ± 0%   -6.51% (p=0.000 n=10)
Float64/few-unique/n=100000-10           1.755m ± 0%   1.653m ± 0%   -5.81% (p=0.000 n=10)
Float64/few-unique/n=10000000-10         179.6m ± 0%   167.5m ± 0%   -6.74% (p=0.000 n=10)
Float64/random-1pct-nan/n=16-10          244.6n ± 2%   240.9n ± 0%   -1.49% (p=0.000 n=10)
Float64/random-1pct-nan/n=1000-10        43.45µ ± 0%   40.64µ ± 0%   -6.47% (p=0.000 n=10)
Float64/random-1pct-nan/n=100000-10      7.164m ± 2%   6.630m ± 3%   -7.45% (p=0.000 n=10)
Float64/random-1pct-nan/n=10000000-10   1009.6m ± 0%   923.7m ± 0%   -8.51% (p=0.000 n=10)
Int64/random/n=100000-10                 5.604m ± 1%   5.468m ± 0%   -2.43% (p=0.000 n=10)
geomean                                  124.5µ        119.5µ        -4.04%
```

Ints get faster too. `BenchmarkInt64` (random, n=100K) takes 2–4% less time with the change, most likely because the float test sends ints straight to the plain copy. The NaN checks already fold away for ints, but not all of `cmp.Less`'s cost does: inside generic code, a load from the sort's dictionary and a nil check of it stay on every comparison. For int64, `partitionOrdered` is 427 bytes of code and the plain copy's is 395. Part of the float gain is probably the same overhead.

I also tried a NaN pre-pass: move NaNs to the front, then sort the rest with `<`. It gains about as much on random input, but it slows sorted and reversed input by up to 8% on Intel and 38% on M1. `pdqsort` already handles those in about one pass, and the extra pass isn't vectorized.

### Code size

The change adds a second copy of the sort. Without any additional modifications, generic code would link both copies for every element type, which doubles the size of sort code, even for types that don't need a NaN-aware sort, such as ints and strings. I limited the extra code to float types with the following float test:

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

Of the types in `cmp.Ordered`, only `~float32` and `~float64` can hold NaN, so correctness depends on them not reaching `pdqsortPlainOrdered` directly. As the spec fixes float sizes at 4 and 8 bytes and requires IEEE 754, float 1 always has a different bit representation from integer 1. For every other type in `cmp.Ordered`, either copy sorts correctly and so the float test can only affect code size.

The float test has some shortcomings. On 32-bit platforms strings are 8 bytes, so the test reads a string's header (pointer and length) as a `uint64`. That is never 1, so strings link both copies (about 6 KB more on 386) and take the NaN-aware one, which sorts them correctly. The tests pass on 386 with `-gcflags=all=-d=checkptr`. I couldn't find a version that rules them out and folds. The float test also relies on floats being 4 or 8 bytes, so a new float type of another size would need its own case. Additionally, the float test needs `unsafe`.

`./sizes.sh` builds small programs that sort the listed types and sums the size of their sort functions (linux/amd64):

| types sorted                                |    std | without float test | with float test |
|---------------------------------------------|-------:|-------------------:|----------------:|
| int                                         |  3,632 |              7,268 |           3,664 |
| float64                                     |  4,033 |              7,943 |           8,046 |
| int, float64, string                        | 14,941 |             29,640 |          18,866 |
| int, int32, uint8, float64, float32, string | 26,145 |             51,994 |          34,154 |

With the float test, each float type adds about 4 KB, and speed on floats is the same with or without it (within about 1%, and 3% at most). Non-float types keep a single copy, within 2% of today's size.

I tried two other tests. A type switch on `any(*new(E))` doesn't fold, because it reads the shape's dictionary. Arithmetic tests such as `f+1 == f` at 2^54 do fold, but need dozens of lines, because `cmp.Ordered` allows only `+`.

### Questions

- Is the extra code for float types acceptable for this speedup?
- Is `unsafe` acceptable in `slices` for the float test, or is there a preferred way? Ideally one that also folds for strings on 32-bit platforms.
- Separately, is the dictionary load `cmp.Less` leaves in generic code worth its own issue? I'm happy to look into it.

Related: #61027 (dual-pivot quicksort in `slices`).

I'd like to send the CL if this is wanted.
