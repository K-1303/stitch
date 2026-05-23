.PHONY: build

BIN_DIR := sdk/python/stitch/_bin

build:
	mkdir -p $(BIN_DIR)
	GOOS=linux  GOARCH=amd64 go build -o $(BIN_DIR)/stitch-linux-amd64  ./cmd/stitch
	GOOS=linux  GOARCH=arm64 go build -o $(BIN_DIR)/stitch-linux-arm64  ./cmd/stitch
	GOOS=darwin GOARCH=amd64 go build -o $(BIN_DIR)/stitch-darwin-amd64 ./cmd/stitch
	GOOS=darwin GOARCH=arm64 go build -o $(BIN_DIR)/stitch-darwin-arm64 ./cmd/stitch
