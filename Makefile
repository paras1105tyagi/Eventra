-include .env
export

COMPOSE := docker compose -f infrastructure/docker-compose.yml --env-file .env
PROD := env -i PATH="$$PATH" HOME="$$HOME" docker compose -f infrastructure/docker-compose.prod.yml --env-file .env.prod
GOOSE := cd backend && go tool goose -dir migrations postgres "$(DATABASE_URL)"

.DEFAULT_GOAL := help

.PHONY: help env up down reset ps logs run-api run-worker seed test e2e load-test build check dev migrate-up migrate-down migrate-status migrate-create sqlc web prod-env prod-up prod-down prod-ps prod-logs prod-backup

help: ## List available commands
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

env: ## Create .env from .env.example if it does not exist
	@test -f .env && echo ".env already exists, leaving it untouched" || (cp .env.example .env && echo "created .env from .env.example")

up: env ## Start infrastructure and wait until every service is healthy
	$(COMPOSE) up -d --wait

down: ## Stop infrastructure (data volumes are kept)
	$(COMPOSE) down

reset: ## Stop infrastructure AND delete all local data volumes
	$(COMPOSE) down -v

ps: ## Show infrastructure container status
	$(COMPOSE) ps

logs: ## Follow infrastructure logs (make logs s=postgres for one service)
	$(COMPOSE) logs -f $(s)

run-api: ## Run the Go API server with settings from .env
	cd backend && go run ./cmd/api

run-worker: ## Run the worker (outbox publisher and event consumer) with settings from .env
	cd backend && go run ./cmd/worker

seed: ## Create demo data, then serve demo webhooks and live traffic (options: SEED_ARGS="-rate 30s")
	cd backend && go run ./cmd/seed $(SEED_ARGS)

test: ## Run Go tests with the race detector
	cd backend && go test -race ./...

e2e: ## Run the Playwright browser tests (needs make up, migrate-up, and the API and worker running)
	cd frontend && npx playwright install chromium && npm run e2e

load-test: ## Run the k6 ingest load test against the local API (options: K6_ARGS="-e RATE=200 -e DURATION=1m")
	docker run --rm --network host -v $(CURDIR)/loadtest:/scripts:ro grafana/k6:1.5.0 run -e API_URL=http://localhost:8080 $(K6_ARGS) /scripts/ingest.js

build: ## Compile the API and worker into backend/bin/ and the frontend into frontend/dist
	cd backend && go build -o bin/ ./cmd/...
	cd frontend && npm run build

check: ## Run format check, vet, tests and a compile check (creates no files)
	cd backend && test -z "$$(gofmt -l .)" || (echo "these files need gofmt:" && gofmt -l . && exit 1)
	cd backend && go vet ./...
	cd backend && go tool sqlc diff
	cd backend && go test -race ./...
	cd backend && go build ./cmd/...
	cd frontend && npm run lint
	cd frontend && npm run typecheck

dev: up run-api ## Start infrastructure, then run the API

migrate-up: ## Apply all pending database migrations
	@$(GOOSE) up

migrate-down: ## Roll back the most recent migration
	@$(GOOSE) down

migrate-status: ## Show which migrations have been applied
	@$(GOOSE) status

migrate-create: ## Create a new migration file (make migrate-create name=create_users)
	@cd backend && go tool goose -dir migrations -s create $(name) sql

sqlc: ## Generate Go code from SQL queries
	cd backend && go tool sqlc generate

web: ## Run the frontend dev server on http://localhost:5173
	cd frontend && npm run dev

prod-env: ## Create .env.prod with random passwords (make prod-env DOMAIN=your-name.duckdns.org)
	@test -n "$(DOMAIN)" || (echo "usage: make prod-env DOMAIN=your-name.duckdns.org" && exit 1)
	@test ! -e .env.prod || (echo ".env.prod already exists, leaving it untouched" && exit 1)
	@umask 077 && while IFS='=' read -r key value; do \
		case "$$key" in DOMAIN) value="$(DOMAIN)" ;; esac; \
		case "$$value" in GENERATE) value=$$(openssl rand -hex 24) || exit 1 ;; esac; \
		printf '%s=%s\n' "$$key" "$$value"; \
	done < .env.prod.example > .env.prod
	@echo "created .env.prod with random passwords"

prod-up: ## Build and start the whole production stack (server)
	$(PROD) up -d --build --wait --wait-timeout 300

prod-down: ## Stop the production stack (data volumes are kept)
	$(PROD) down

prod-ps: ## Show production container status
	$(PROD) ps -a

prod-logs: ## Follow production logs (make prod-logs s=api for one service)
	$(PROD) logs -f --tail 100 $(s)

prod-backup: ## Save a compressed database backup into backups/
	@mkdir -p backups && umask 077 && f=backups/eventra-$$(date +%Y%m%d-%H%M%S).dump && \
		$(PROD) exec -T postgres pg_dump -U eventra -Fc eventra > $$f && echo "saved $$f" || (rm -f $$f; exit 1)
