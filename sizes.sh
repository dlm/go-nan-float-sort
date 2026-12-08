#!/usr/bin/env bash
# Prints the machine-code size of the sort functions linked into small
# programs that sort a few element types with slices.Sort, SortFused and
# SortFusedFloat. Run from the repository root: ./sizes.sh
#
# The programs are written to _sizes (ignored by ./... patterns)
# and removed afterwards. Sizes are summed from `go tool nm -size` over the
# pdqsort functions (and the entry points), so the rest of the binary, and
# the read-only dictionaries of generic code, don't count.
set -euo pipefail

cd "$(dirname "$0")"
dir=_sizes
trap 'rm -rf "$dir"' EXIT
rm -rf "$dir"

pkg=github.com/dlm/go-nan-float-sort
funcs='insertionSort|siftDown|heapSort|pdqsort|partition|partitionEqual|partialInsertionSort|breakPatterns|choosePivot|order2|median|medianAdjacent|reverseRange|swapRange|stable|symMerge|rotate'
pattern="\\.(($funcs)(Ordered|Aware|Plain)(From)?|Sort(Prepass|Fused|FusedFloat)?)\\["

# program <name> <import> <sort func> <types...>
program() {
	local name=$1 imp=$2 sort=$3
	shift 3
	mkdir -p "$dir/$name"
	{
		printf 'package main\n\nimport (\n\t"os"\n\n\t"%s"\n)\n\n' "$imp"
		[[ " $* " == *" celsius "* ]] && printf 'type celsius float64\n\n'
		printf 'func main() {\n'
		for t in "$@"; do
			printf '\t{\n\t\ts := make([]%s, len(os.Args))\n\t\t%s(s)\n\t\tprintln(s[0])\n\t}\n' "$t" "$sort"
		done
		printf '}\n'
	} >"$dir/$name/main.go"
}

sets=("int" "float64" "celsius" "string" "int float64 string" "int int32 uint8 float64 float32 string")
printf '%-40s %8s %8s %12s\n' "types" "std" "fused" "fused-float"
for set in "${sets[@]}"; do
	tag=${set// /-}
	program "std-$tag" slices slices.Sort $set
	program "fused-$tag" "$pkg" nanfloatsort.SortFused $set
	program "fusedfloat-$tag" "$pkg" nanfloatsort.SortFusedFloat $set
	row=()
	for v in std fused fusedfloat; do
		go build -o "$dir/$v-$tag.bin" "./$dir/$v-$tag"
		row+=("$(go tool nm -size "$dir/$v-$tag.bin" | P="$pattern" awk '$3 == "T" && $4 ~ ENVIRON["P"] { s += $2 } END { print s + 0 }')")
	done
	printf '%-40s %8d %8d %12d\n' "$set" "${row[@]}"
done
