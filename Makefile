.PHONY: build web test lint e2e

build: web
	CGO_ENABLED=0 go build -trimpath -o keeptrack ./cmd/keeptrack

web:
	cd frontend && npm ci --no-audit --no-fund && npm run build

# Set KEEPTRACK_TEST_DATABASE_URL to a throwaway database, or the database tests are skipped.
test:
	go test ./cmd/... ./internal/... ./extension/...

lint:
	go vet ./cmd/... ./internal/... ./extension/... ./e2e/...
	cd frontend && npm run lint

# Needs E2E_DATABASE_URL, which is emptied first.
e2e: build
	cd e2e && npm ci && npm test
