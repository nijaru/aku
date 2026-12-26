.PHONY: fmt-tools fmt fmt-check fmt-files hooks test build check

fmt:
	@files="$$(git ls-files -z '*.go' | tr '\0' ' ')"; \
	if [ -z "$$files" ]; then \
		echo "no tracked Go files to format"; \
	else \
		$(MAKE) fmt-files FILES="$$files"; \
	fi

fmt-tools:
	go install golang.org/x/tools/cmd/goimports@v0.54.0
	go install github.com/segmentio/golines@v0.13.0
	go install mvdan.cc/gofumpt@v0.12.0

fmt-files:
	@if [ -z "$(FILES)" ]; then \
		echo "set FILES to one or more Go files"; \
		exit 1; \
	fi
	goimports -w $(FILES)
	golines --base-formatter gofumpt -w $(FILES)

fmt-check:
	@files="$$(git ls-files '*.go')"; \
	if [ -z "$$files" ]; then \
		echo "no tracked Go files to check"; \
	else \
		imports="$(goimports -l $files)" || exit 1; \
		lines="$(golines --base-formatter gofumpt --list-files $files)" || exit 1; \
		needs="$(printf '%s\n' "$imports" "$lines" | sort -u)"; \
		if [ -n "$$needs" ]; then \
			echo "formatting drift detected:"; \
			printf '%s\n' "$$needs"; \
			exit 1; \
		fi; \
	fi

hooks:
	@git config core.hooksPath .githooks
	@echo "configured git hooksPath to .githooks"

test:
	go test ./...

build:
	go build ./...

check: fmt-check test build
