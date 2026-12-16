.PHONY: up down logs reset

ENV_FILE := .env

$(ENV_FILE):
	cp .env.example $(ENV_FILE)

up: $(ENV_FILE)
	docker compose up -d --build

down:
	docker compose down

logs:
	docker compose logs -f

reset: $(ENV_FILE)
	docker compose down -v && docker compose up -d --build
