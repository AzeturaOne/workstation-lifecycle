SHELL := /bin/bash
COMPOSE_FILE := deploy/docker-compose.yml
TEST_COMPOSE_FILE := deploy/docker-compose.test.yml
TEST_API_URL := http://localhost:8081

.PHONY: up down logs test-up test-run test test-down

up:
	podman-compose -f $(COMPOSE_FILE) up --build -d

down:
	podman-compose -f $(COMPOSE_FILE) down

logs:
	podman-compose -f $(COMPOSE_FILE) logs -f

test-up:
	podman-compose -f $(TEST_COMPOSE_FILE) up --build -d
	@echo "Ожидание готовности тестового API на $(TEST_API_URL)..."
	@for i in $$(seq 1 30); do \
		if curl -sf $(TEST_API_URL)/swagger/index.html >/dev/null 2>&1; then \
			echo "Тестовый стенд готов: Frontend http://localhost:3001 | Swagger http://localhost:8081/swagger/index.html | Adminer http://localhost:8082"; \
			exit 0; \
		fi; \
		sleep 1; \
	done; \
	echo "Тестовый стенд не ответил вовремя. Логи backend-test:"; \
	podman logs workstation-lifecycle-backend-test || true; \
	exit 1

test-run:
	mkdir -p test-reports
	set -o pipefail; cd backend && TEST_API_URL=$(TEST_API_URL) INITIAL_ADMIN_USER=admin INITIAL_ADMIN_PASSWORD=admin go test -v ./... | tee ../test-reports/api_test.log

test: test-up test-run

test-down:
	podman-compose -f $(TEST_COMPOSE_FILE) down -v --remove-orphans
