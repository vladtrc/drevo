.DEFAULT_GOAL := help

BIN := bin/drevo

.PHONY: help build-web build-bin build serve check build-site build-public init stats zip hooks test

help:
	@echo 'drevo — локальный генеалогический архив (Go + SolidJS)'
	@echo ''
	@echo 'Сборка и запуск:'
	@echo '  make build        — собрать SolidJS (web/) и Go-бинарь (bin/drevo) + оффлайн site/index.html'
	@echo '  make serve        — запустить локальный сервер http://127.0.0.1:8080'
	@echo '  make build-site   — пересобрать оффлайн site/index.html и family.ged'
	@echo '  make build-public — собрать публичную версию (маскировка живых и защищённых сканов)'
	@echo ''
	@echo 'Работа с данными:'
	@echo '  make check        — проверить схему, связи, SHA-256 и хронологию'
	@echo '  make init         — очистить демо и настроить архив под свою семью'
	@echo '  make stats        — статистика по карточкам'
	@echo '  make zip          — переносимый ZIP-бэкап (< 50 МБ) из Git HEAD'
	@echo '  make test         — запустить Go-тесты и проверку типов SolidJS'
	@echo '  make hooks        — включить pre-commit проверку'

build-web:
	cd web && npm run typecheck && npm run build

build-bin:
	CGO_ENABLED=0 go build -ldflags="-s -w" -o $(BIN) ./cmd/drevo

build: build-web build-bin
	./$(BIN) build

serve: build-bin
	./$(BIN) serve

check:
	go run ./cmd/drevo check

build-site: build-bin
	./$(BIN) build

build-public: build-bin
	./$(BIN) build --public

init: build-bin
	./$(BIN) init

stats:
	go run ./cmd/drevo stats

zip: build-bin
	./$(BIN) zip

hooks:
	@git config --local core.hooksPath .githooks
	@chmod +x .githooks/pre-commit

test:
	cd web && npm run typecheck
	go test ./...
