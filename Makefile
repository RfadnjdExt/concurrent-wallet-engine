.PHONY: env up down reset logs infra run build test test-race psql tidy fmt

env:
	@test -f .env || cp .env.example .env

up: env
	docker compose up -d --build

infra: env
	docker compose up -d postgres redis redpanda redpanda-init

down:
	docker compose down

reset:
	docker compose down -v

logs:
	docker compose logs -f app

run: env
	set -a; . ./.env; set +a; go run ./cmd/api

build:
	go build -o bin/api ./cmd/api

test:
	go test -race -count=1 ./...

test-race:
	@ls tests/*_test.go >/dev/null 2>&1 || { echo "Stress test belum dibuat (tahap berikutnya)"; exit 1; }
	go test -tags=integration -race -count=1 -v ./tests/...

psql:
	docker compose exec postgres sh -c 'psql -U $$POSTGRES_USER -d $$POSTGRES_DB'

tidy:
	go mod tidy

fmt:
	gofmt -w cmd internal
