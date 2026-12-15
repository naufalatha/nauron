.PHONY: check tidy vuln release

# every tracked module in the repo: core (.) and the adapters
MODULES := $(shell git ls-files -- go.mod '*/go.mod' | xargs -n1 dirname | sort)

check:
	@for m in $(MODULES); do \
		echo "== $$m"; \
		(cd $$m && test -z "$$(gofmt -l . | tee /dev/stderr)" && go vet ./... && go test -race ./...) || exit 1; \
	done

tidy:
	@for m in $(MODULES); do (cd $$m && go mod tidy) || exit 1; done

# known vulnerabilities in the code paths each module actually calls (deps and the Go toolchain)
vuln:
	@for m in $(MODULES); do \
		echo "== $$m"; \
		(cd $$m && go run golang.org/x/vuln/cmd/govulncheck@latest ./...) || exit 1; \
	done

# make release V=v0.7.0: bump adapters to core V and check; prints the git commands to run
release:
	@scripts/release.sh $(V)
