GO ?= go

.PHONY: all build test vet race clean

all: build test vet

build:
	$(GO) build ./...

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

race:
	$(GO) test -race ./...

clean:
	$(GO) clean ./...
