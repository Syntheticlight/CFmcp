.PHONY: all build build-linux-amd64 build-linux-arm64 build-windows-amd64 build-darwin-arm64 build-darwin-amd64 build-android-arm64 test clean run

BINARY_NAME=CFmcp
BUILD_DIR=build
LDFLAGS=-ldflags="-s -w"

all: test build

build:
	@echo "Building local binary..."
	@mkdir -p $(BUILD_DIR)
	go build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/server

build-linux-amd64:
	@echo "Cross-compiling for Linux servers / VPS (amd64)..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-linux-amd64 ./cmd/server

build-linux-arm64:
	@echo "Cross-compiling for Linux / ARM servers (arm64)..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-linux-arm64 ./cmd/server

build-windows-amd64:
	@echo "Cross-compiling for Windows (amd64)..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-windows-amd64.exe ./cmd/server

build-darwin-arm64:
	@echo "Cross-compiling for macOS Apple Silicon (arm64)..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-darwin-arm64 ./cmd/server

build-darwin-amd64:
	@echo "Cross-compiling for macOS Intel (amd64)..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-darwin-amd64 ./cmd/server

build-android-arm64:
	@echo "Cross-compiling for Android Termux (arm64)..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-android-arm64 ./cmd/server

test:
	@echo "Running unit & security tests..."
	go test -v ./...

clean:
	@echo "Cleaning build artifacts..."
	rm -rf $(BUILD_DIR)

run: build
	AUTH_TOKEN=dev-token-12345 ./$(BUILD_DIR)/$(BINARY_NAME)
