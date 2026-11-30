APP_NAME := dramahub
BIN_DIR := bin
MEDIA_DIR ?= media
GO ?= go

.PHONY: run build test vet lint fmt tidy clean docker-build migrate compose-up compose-down media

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

media:
	@command -v ffmpeg >/dev/null 2>&1 || { echo "需要安装 ffmpeg 才能生成样例媒体"; exit 1; }
	mkdir -p $(MEDIA_DIR)/last-tide
	ffmpeg -y -loglevel error -f lavfi -i testsrc=size=640x360:rate=25:duration=10 \
		-f lavfi -i sine=frequency=440:duration=10 -c:v libx264 -pix_fmt yuv420p -c:a aac -shortest \
		$(MEDIA_DIR)/last-tide/1.mp4
	ffmpeg -y -loglevel error -f lavfi -i testsrc=size=640x360:rate=25:duration=10 \
		-f lavfi -i sine=frequency=660:duration=10 -c:v libx264 -pix_fmt yuv420p -c:a aac -shortest \
		$(MEDIA_DIR)/last-tide/2.mp4
	@echo "样例媒体已生成到 $(MEDIA_DIR)/（文件已被 .gitignore 忽略）"
