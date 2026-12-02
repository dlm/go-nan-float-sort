# this is the default so that when you run `just` you get a nice interface
# for selecting a command
chose-a-command:
	just --choose

lint-nix-files:
	@echo "linting nix files"
	@out=0; \
		for i in $(find . -name '*.nix'); do \
			cat $i | nixfmt -c --filename "##$i" || out=$(( out + 1 ));  \
		done; \
		exit $out

lint: lint-nix-files
	golangci-lint run --config golangci.yaml ./...

# regenerate aware_gen.go and plain_gen.go from the installed Go's slices
generate:
	go generate ./...

# fail if the generated files are out of date
check-generated: generate
	git diff --exit-code

pre-pr: lint test check-generated

test:
	go test -count=1 ./...

# the float64 and int64 benchmarks, all variants
bench count="6":
	go test -run '^$' -bench . -count {{count}} .

# benchmarks for benchstat on AC power, saved to results/bench-<host>.txt
bench-record count="10":
	#!/usr/bin/env bash
	set -euo pipefail
	if command -v pmset >/dev/null; then
		pmset -g batt | grep -q "'AC Power'" || { echo "on battery: plug in first" >&2; exit 1; }
	elif ls /sys/class/power_supply/*/type >/dev/null 2>&1; then
		grep -qx 1 $(grep -lx Mains /sys/class/power_supply/*/type | sed 's/type$/online/') 2>/dev/null \
			|| { echo "on battery: plug in first" >&2; exit 1; }
	fi
	awake=()
	command -v caffeinate >/dev/null && awake=(caffeinate -dims)
	mkdir -p results
	out=results/bench-$(hostname -s).txt
	echo "writing $out"
	${awake[@]+"${awake[@]}"} go test -run '^$' -bench . -count {{count}} -timeout 0 . > "$out" 2>&1

# sort-code bytes per variant
sizes:
	./sizes.sh
