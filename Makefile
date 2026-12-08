TEST_DB ?= postgres://nitka:nitka@localhost:5433/nitka_test

.PHONY: ui build test db

ui:
	cd ui && npm ci && npm run build

build: ui
	go build -o bin/nitka ./cmd/nitka

db:
	docker compose -f compose.dev.yaml up -d

test:
	NITKA_TEST_DATABASE_URL=$(TEST_DB) go test ./...
	cd ui && npm run check
