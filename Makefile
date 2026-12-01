.PHONY: fmt vet test race cover build run cli clean

BIN := bin/mixserver

fmt:
	gofmt -w .

vet:
	go vet ./...

test:
	go test ./...

race:
	go test -race ./...

cover:
	go test -cover ./...

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o $(BIN) ./cmd/mixserver

run:
	go run ./cmd/mixserver -addr ":8080"

cli:
	go run ./cmd/mixcalc -grade C30 -slump 160 -size 31.5 -fce 48 -env IIa -fa 0.2

clean:
	rm -rf bin
