.PHONY: check tidy release

# every module in the repo: core (.) and the adapters
MODULES := $(shell find . -name go.mod -not -path './.git/*' -exec dirname {} \; | sort)

check:
	@for m in $(MODULES); do \
		echo "== $$m"; \
		(cd $$m && test -z "$$(gofmt -l . | tee /dev/stderr)" && go vet ./... && go test -race ./...) || exit 1; \
	done

tidy:
	@for m in $(MODULES); do (cd $$m && go mod tidy) || exit 1; done

# make release V=v0.7.0: bump adapters to core V and check; prints the git commands to run
release:
	@scripts/release.sh $(V)
