// predictor-curve records the branch misses of each individual sort, to show
// whether the branch predictor learns a repeated input. It runs four cases
// on slices.Sort over random float64s:
//
//  1. one n=1000 input, sorted again and again
//  2. a new n=1000 input every sort (control)
//  3. after case 1, a new input B, sorted again and again (reset)
//  4. n=16, rotating through 64 inputs as BenchmarkFloat64 does
//
// Linux only (perf_event_open). Pin it to one core; on a hybrid CPU, a
// performance core, whose PMU is read from /sys/devices/cpu_core:
//
//	go build && taskset -c 2 ./predictor-curve
//
// The counters are read with two system calls around every sort, which may
// clear some branch history, so the floors are higher than in a benchmark.
package main

import (
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

type counter int

func open(pmuType, config uint64) counter {
	attr := unix.PerfEventAttr{
		Type:   unix.PERF_TYPE_HARDWARE,
		Config: pmuType<<32 | config, // hybrid CPU: pick the P-core PMU
		Bits:   unix.PerfBitExcludeKernel | unix.PerfBitExcludeHv,
	}
	attr.Size = uint32(unsafe.Sizeof(attr))
	fd, err := unix.PerfEventOpen(&attr, 0, -1, -1, 0)
	if err != nil {
		panic(err)
	}
	return counter(fd)
}

func (c counter) read() uint64 {
	var b [8]byte
	if _, err := unix.Read(int(c), b[:]); err != nil {
		panic(err)
	}
	return binary.LittleEndian.Uint64(b[:])
}

var misses, branches counter

// sort sorts a copy of src into buf and returns its branch misses and branches.
func sort(buf, src []float64) (uint64, uint64) {
	copy(buf, src)
	m0, b0 := misses.read(), branches.read()
	slices.Sort(buf)
	m1, b1 := misses.read(), branches.read()
	return m1 - m0, b1 - b0
}

func gen(r *rand.Rand, n int) []float64 {
	s := make([]float64, n)
	for i := range s {
		s[i] = r.Float64()
	}
	return s
}

func median(xs []uint64) uint64 {
	s := slices.Clone(xs)
	slices.Sort(s)
	return s[len(s)/2]
}

// report prints the misses at sort i (1-based) and the median of sorts i..i+9.
func report(name string, ms []uint64, at []int) {
	fmt.Println(name)
	for _, i := range at {
		if i > len(ms) {
			continue
		}
		end := min(i+9, len(ms))
		fmt.Printf("  sort %5d: %6d misses   (median of sorts %d-%d: %d)\n", i, ms[i-1], i, end, median(ms[i-1:end]))
	}
}

func main() {
	runtime.LockOSThread()
	debug.SetGCPercent(-1)
	t, _ := os.ReadFile("/sys/devices/cpu_core/type")
	pmu, _ := strconv.ParseUint(strings.TrimSpace(string(t)), 10, 64)
	misses = open(pmu, unix.PERF_COUNT_HW_BRANCH_MISSES)
	branches = open(pmu, unix.PERF_COUNT_HW_BRANCH_INSTRUCTIONS)

	// Overhead of the counter reads alone.
	var empty []uint64
	for range 1000 {
		m0 := misses.read()
		empty = append(empty, misses.read()-m0)
	}
	fmt.Printf("counter-read overhead: median %d misses\n\n", median(empty))

	r := rand.New(rand.NewPCG(1, 2))
	const n, reps = 1000, 2000
	buf := make([]float64, n)
	at := []int{1, 2, 3, 5, 10, 20, 50, 100, 200, 500, 1000, 1990}

	// 1 and 3: input A reps times, then a new input B reps times.
	a, b := gen(r, n), gen(r, n)
	var msA, msB []uint64
	var br uint64
	for range reps {
		m, bb := sort(buf, a)
		msA = append(msA, m)
		br = bb
	}
	for range reps {
		m, _ := sort(buf, b)
		msB = append(msB, m)
	}
	fmt.Printf("n=%d, about %d branches per sort\n\n", n, br)
	report("1. same input A, sorted again and again", msA, at)
	report("3. then switch to a new input B", msB, at)

	// 2: a fresh input every sort.
	fresh := make([][]float64, reps)
	for i := range fresh {
		fresh[i] = gen(r, n)
	}
	var msF []uint64
	for i := range reps {
		m, _ := sort(buf, fresh[i])
		msF = append(msF, m)
	}
	report("2. control: a new input every sort", msF, at)

	// 4: n=16, rotating through 64 inputs, as BenchmarkFloat64 does.
	const n16, k, passes = 16, 64, 200
	small := make([][]float64, k)
	for i := range small {
		small[i] = gen(r, n16)
	}
	buf16 := make([]float64, n16)
	fmt.Println("\n4. n=16, rotating through 64 inputs: average misses per sort in each pass")
	for p := 1; p <= passes; p++ {
		var sum uint64
		for i := range k {
			m, _ := sort(buf16, small[i])
			sum += m
		}
		switch p {
		case 1, 2, 3, 5, 10, 20, 50, 100, 200:
			fmt.Printf("  pass %3d: %.2f\n", p, float64(sum)/k)
		}
	}
}
