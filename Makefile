# Eventra developer commands. Run `make help` to list them.

# Load .env (if present) and export its variables to every recipe.
-include .env
export

COMPOSE := docker compose -f infrastructure/docker-compose.yml --env-file .env

.DEFAULT_GOAL := help

.PHONY: help env up down reset ps logs

help: ## List available commands
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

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
