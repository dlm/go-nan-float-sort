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

# sort-code bytes per variant
sizes:
	./sizes.sh
