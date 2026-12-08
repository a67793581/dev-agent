APP_NAME    := devagent
VERSION     := 0.2.0
GO          := go
BUILD_DIR   := bin
LDFLAGS     := -s -w -X 'main.version=$(VERSION)'
GOFLAGS     := -trimpath

.PHONY: all build clean test test-coverage lint vet race harness-check verify hooks-install run help

all: build

build:
	$(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BUILD_DIR)/$(APP_NAME) .

clean:
	rm -rf $(BUILD_DIR)

test:
	$(GO) test ./... -v

test-coverage:
	$(GO) test ./internal/... -coverprofile=coverage.out -covermode=atomic
	$(GO) tool cover -func=coverage.out

lint:
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "golangci-lint not installed; running go vet as fallback"; \
		$(GO) vet ./...; \
	fi

vet:
	$(GO) vet ./...

race:
	$(GO) test -race ./...

harness-check:
	@bash scripts/harness-check.sh

verify: vet test harness-check
	@echo ""
	@echo "✅ Harness verify passed (vet + tests + checks)"

hooks-install:
	@git config core.hooksPath .githooks
	@echo "Git hooks installed from .githooks/"

run: build
	$(BUILD_DIR)/$(APP_NAME) $(ARGS)

help:
	@echo "Usage:"
	@echo "  make build        Build the binary to $(BUILD_DIR)/$(APP_NAME)"
	@echo "  make clean        Remove build artifacts"
	@echo "  make test         Run all tests"
	@echo "  make test-coverage Run tests with coverage (internal packages only)"
	@echo "  make lint         Run golangci-lint (falls back to go vet)"
	@echo "  make vet          Run go vet"
	@echo "  make race         Run tests with the race detector"
	@echo "  make harness-check Run Harness self-check (info + constraints + automation layers)"
	@echo "  make verify       Full gate: vet + tests + harness-check (run before commit)"
	@echo "  make hooks-install Install git hooks from .githooks/"
	@echo "  make run          Build and run (pass flags via ARGS=...)"
	@echo "  make help         Show this help"
	@echo ""
	@echo "Examples:"
	@echo "  make run ARGS='-project ./myapp -task \"add tests\"'"
	@echo "  make build VERSION=1.0.0"
