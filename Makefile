# RSI 平台构建脚本
# 使用：make build / make test / make vet

GOCMD := $(HOME)/rsi-toolchain/go/bin/go
CGO := CGO_ENABLED=0

.PHONY: build test vet fmt run-server

build:
	$(CGO) $(GOCMD) build ./...

test:
	$(CGO) $(GOCMD) test ./...

vet:
	$(CGO) $(GOCMD) vet ./...

fmt:
	$(GOCMD) fmt ./...

run-server:
	$(CGO) $(GOCMD) run ./cmd/rsi-server
