.PHONY: test vet build build-shield clean test-shield check

test:
	go test ./...

test-shield:
	node --test extension/tests/*.test.mjs

vet:
	go vet ./...

check: test vet test-shield
	go test -race ./...
	node --check web/app.js

build:
	mkdir -p bin
	go build -o bin/nexus .

build-shield:
	mkdir -p bin
	go build -o bin/nexus-shield ./cmd/nexus-shield

clean:
	rm -rf bin
