.PHONY: all build run test test-raw check-proxies i18n i18n-check docker-build docker-run clean help

all: build test

help:
	@echo "Available make targets:"
	@echo "  build         Compile the yups binary"
	@echo "  run           Run yups locally using go run"
	@echo "  test          Run tests with formatted, readable output"
	@echo "  test-raw      Run standard go test -v ./..."
	@echo "  check-proxies Verify proxy availability and update proxies.csv"
	@echo "  i18n          Regenerate the .pot and sync .po catalogs"
	@echo "  i18n-check    Verify the .pot is up to date (for CI)"
	@echo "  docker-build  Build the Docker container image"
	@echo "  docker-run    Run the Docker container on port 8080"
	@echo "  clean         Remove compiled binaries"

build:
	go build -trimpath -ldflags="-s -w" -o yups ./cmd/yups

run:
	go run ./cmd/yups

test:
	./scripts/test-runner.sh

test-raw:
	go test -v ./...

check-proxies:
	go run ./cmd/yups -check -update-csv

i18n:
	go tool gobabel extract -c Translators: -o internal/i18n/locales/messages.pot .
	go tool gobabel update -i internal/i18n/locales/messages.pot -d internal/i18n/locales

i18n-check:
	@go tool gobabel extract -c Translators: -o /tmp/messages.pot .
	@diff -I '^"POT-Creation-Date' -u internal/i18n/locales/messages.pot /tmp/messages.pot \
		&& echo "messages.pot is up to date" \
		|| { echo "messages.pot is out of date: run 'make i18n'"; exit 1; }

docker-build:
	docker build -t yups:latest .

docker-run:
	docker run --rm -it -p 8080:8080 -e YUPS_ACCESS_LOG=true yups:latest

clean:
	rm -f yups
