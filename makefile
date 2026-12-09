# Development convenience targets. Deployment uses scripts/manage-stack.sh, the Compose
# project, or the native templates in docs/service/; see docs/setup.md.
SHELL := /bin/sh

.PHONY: all build build-backend build-frontend dev run-backend run-frontend test test-backend test-frontend lint clean help

all: build

help:
	@echo "Targets:"
	@echo "  build           Build backend/nodeherder and frontend/dist"
	@echo "  build-backend   Build the Go backend binary"
	@echo "  build-frontend  npm ci and build the SPA"
	@echo "  dev             Run backend and Vite together (scripts/dev.mjs)"
	@echo "  run-backend     Build then run the backend from backend/"
	@echo "  run-frontend    Serve the built SPA through frontend/npm start"
	@echo "  test            Run backend and frontend unit tests"
	@echo "  test-backend    Run Go tests"
	@echo "  test-frontend   Run Jest"
	@echo "  lint            go vet and frontend eslint"
	@echo "  clean           Remove backend/nodeherder and frontend/dist"

build: build-backend build-frontend

build-backend:
	cd backend && CGO_ENABLED=0 go build -o nodeherder .

build-frontend:
	cd frontend && npm ci && npm run build

dev:
	node scripts/dev.mjs

run-backend: build-backend
	cd backend && ./nodeherder

run-frontend: build-frontend
	cd frontend && npm start

test: test-backend test-frontend

test-backend:
	cd backend && go test ./...

test-frontend:
	cd frontend && npm test -- --runInBand

lint:
	cd backend && go vet ./...
	cd frontend && npm run lint

clean:
	rm -f backend/nodeherder
	rm -rf frontend/dist
