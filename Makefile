# Casino test project — Docker workflow.
# Run `make` (or `make help`) to see everything you can do.
#
# The usual flow:
#   make up      # build images, start Postgres + backend + frontend, seed demo
#   make logs    # watch the logs
#   make down    # stop everything
#   make clean   # stop AND wipe the database

COMPOSE ?= docker compose

.DEFAULT_GOAL := help
.PHONY: help up down start stop restart build rebuild seed logs ps clean test urls

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
		| sort \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

up: ## Build, start the whole stack, and seed the demo account (the "just works" button)
	$(COMPOSE) up -d --build
	$(COMPOSE) run --rm seed
	@$(MAKE) --no-print-directory urls

down: ## Stop and remove the containers (keeps the database volume)
	$(COMPOSE) down

start: ## Start existing containers without rebuilding
	$(COMPOSE) start

stop: ## Stop containers without removing them
	$(COMPOSE) stop

restart: ## Restart the backend and frontend
	$(COMPOSE) restart backend frontend

build: ## Build (or rebuild) the images
	$(COMPOSE) build

rebuild: ## Build the images from scratch, ignoring the cache
	$(COMPOSE) build --no-cache

seed: ## (Re)create the demo account — demo@crown.test / demo12345
	$(COMPOSE) build backend
	$(COMPOSE) run --rm seed

logs: ## Follow logs from all services (Ctrl-C to stop)
	$(COMPOSE) logs -f

ps: ## Show the status of the containers
	$(COMPOSE) ps

clean: ## Stop everything and DELETE the database volume (fresh start)
	$(COMPOSE) down -v

test: ## Run the Go test suite (on the host)
	go test ./...

urls: ## Print where the app is running
	@echo ""
	@echo "  ✅  Stack is up:"
	@echo "      Frontend  →  http://localhost:3000"
	@echo "      Backend   →  http://localhost:8080  (health: /health)"
	@echo "      Postgres  →  localhost:5433  (db 'casino', user/pass postgres/postgres)"
	@echo "      Login     →  demo@crown.test / demo12345"
	@echo ""
