SHELL := /bin/zsh
APP_NAME := Tawon
ENGINE_BIN := build/tawon-engine
CLI_BIN := build/tawon-cli
MCP_BIN := build/tawon-mcp
APP_BUNDLE := build/$(APP_NAME).app
SWIFT_BUILD_ENV := CLANG_MODULE_CACHE_PATH=/tmp/tawon-clang-cache TMPDIR=/tmp
SWIFT_FLAGS := --disable-sandbox --cache-path /tmp/tawon-spm-cache

.PHONY: all build-engine build-app bundle run test test-engine fmt clean

all: bundle

build-engine:
	@mkdir -p build
	cd engine && go build -ldflags="-s -w" -o ../$(ENGINE_BIN) ./cmd/tawon-engine
	cd engine && go build -ldflags="-s -w" -o ../$(CLI_BIN) ./cmd/tawon-cli
	cd engine && go build -ldflags="-s -w" -o ../$(MCP_BIN) ./cmd/tawon-mcp

build-app:
	cd app && $(SWIFT_BUILD_ENV) swift build $(SWIFT_FLAGS)

test-engine:
	cd engine && go test -race -count=1 ./...

test: test-engine build-app

bundle: build-engine build-app
	@rm -rf "$(APP_BUNDLE)"
	@mkdir -p "$(APP_BUNDLE)/Contents/MacOS" "$(APP_BUNDLE)/Contents/Resources"
	@cp app/Resources/Info.plist "$(APP_BUNDLE)/Contents/Info.plist"
	@BIN_DIR=$$(cd app && $(SWIFT_BUILD_ENV) swift build $(SWIFT_FLAGS) --show-bin-path | tail -n 1); \
		cp "$$BIN_DIR/TawonApp" "$(APP_BUNDLE)/Contents/MacOS/Tawon"
	@cp "$(ENGINE_BIN)" "$(APP_BUNDLE)/Contents/Resources/tawon-engine"
	@cp "$(CLI_BIN)" "$(APP_BUNDLE)/Contents/Resources/tawon-cli"
	@cp "$(MCP_BIN)" "$(APP_BUNDLE)/Contents/Resources/tawon-mcp"
	@chmod +x "$(APP_BUNDLE)/Contents/MacOS/Tawon" "$(APP_BUNDLE)/Contents/Resources/tawon-engine" "$(APP_BUNDLE)/Contents/Resources/tawon-cli" "$(APP_BUNDLE)/Contents/Resources/tawon-mcp"
	@echo "Bundled $(APP_BUNDLE)"

run: bundle
	open "$(APP_BUNDLE)"

fmt:
	cd engine && gofmt -s -w .

clean:
	rm -rf build app/.build
