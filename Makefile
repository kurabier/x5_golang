.PHONY: run build test test-race cover cover-html vet fmt tidy check clean test-integration lint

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

TEST_PKGS = $(shell go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./...)

cover-all:
	go test $(TEST_PKGS) -coverprofile=coverage.out
	go tool cover -func=coverage.out | tail -1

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

# Интеграционные и API-тесты на настоящей PostgreSQL: поднимает временную
# базу в Docker на порту 5433, прогоняет тесты и удаляет контейнер.
TEST_DB_CONTAINER := order-service-testdb
TEST_DB_URL       := postgres://orders:orders@localhost:5433/orders_test?sslmode=disable

test-integration:
	docker run -d --rm --name $(TEST_DB_CONTAINER) \
		-e POSTGRES_USER=orders -e POSTGRES_PASSWORD=orders -e POSTGRES_DB=orders_test \
		-p 5433:5432 postgres:16-alpine
	@until docker exec $(TEST_DB_CONTAINER) pg_isready -h 127.0.0.1 -U orders -d orders_test >/dev/null 2>&1; do sleep 1; done
	TEST_DATABASE_URL='$(TEST_DB_URL)' go test ./internal/repository/postgres/... -count=1 -v; \
		status=$$?; docker rm -f $(TEST_DB_CONTAINER) >/dev/null; exit $$status

lint:
	golangci-lint run ./...
