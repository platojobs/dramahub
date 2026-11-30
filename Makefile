APP_NAME := dramahub
BIN_DIR := bin
GO ?= go

.PHONY: run build test vet lint fmt tidy clean docker-build migrate compose-up compose-down

run:
	$(GO) run ./cmd/server

build:
	mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="-s -w" -o $(BIN_DIR)/$(APP_NAME) ./cmd/server

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

lint: vet
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "golangci-lint 未安装，已执行 go vet"; \
	fi

fmt:
	gofmt -w .

tidy:
	$(GO) mod tidy

clean:
	rm -rf $(BIN_DIR) coverage.out

docker-build:
	docker build -t $(APP_NAME):latest .

migrate:
	$(GO) run ./cmd/migrate

compose-up:
	docker compose up -d

compose-down:
	docker compose down
