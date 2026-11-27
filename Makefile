.PHONY: run build test test-race cover cover-html vet fmt tidy check clean

BIN := bin/order-service

run:
	go run ./cmd/api

build:
	go build -o $(BIN) ./cmd/api

test:
	go test ./...

test-race:
	go test -race ./...

cover:
	go test ./internal/service/... -cover

cover-html:
	go test ./internal/service/... -coverprofile=coverage.out
	go tool cover -html=coverage.out

vet:
	go vet ./...

fmt:
	gofmt -w .

tidy:
	go mod tidy

# Все команды проверки из задания.
check:
	go test ./...
	go test ./internal/service/... -cover
	go vet ./...
	go build ./...

clean:
	rm -rf bin coverage.out
