# ARVE Leadgen
.PHONY: build backend frontend test run fmt

build: backend frontend

backend:
	cd backend && go build -mod=vendor -trimpath -ldflags="-s -w" -o bin/leadgen ./cmd/server

frontend:
	cd frontend && npm ci && npm run build

test:
	cd backend && go vet -mod=vendor ./... && go test -mod=vendor -p 1 ./...

run:
	cd backend && go run -mod=vendor ./cmd/server

fmt:
	cd backend && gofmt -w ./cmd ./internal
