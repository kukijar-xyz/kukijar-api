.PHONY: dev db generate build test migrate seed

include $(wildcard .env)
export

generate:
	go tool sqlc generate

migrate:
	go tool goose -dir migrations postgres "$(DATABASE_URL)" up

db:
	docker compose up -d db

dev: db generate
	go run ./cmd/web

build: generate
	CGO_ENABLED=0 go build -o bin/web ./cmd/web

test: generate db
	TEST_DATABASE_URL=postgres://kukilog:kukilog@localhost:5432/kukilog?sslmode=disable go test ./...

# Demo people, tracks and posts for local development (refuses non-local databases).
seed: db
	go run ./cmd/seed
