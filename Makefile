# RSI 平台构建脚本
# 使用：make build / make test / make vet

GOCMD := $(HOME)/rsi-toolchain/go/bin/go
CGO := CGO_ENABLED=0

.PHONY: build test vet fmt run-server verify-demos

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

# 验证 4 个新语言适配器（C#/JS/Rust/PHP）的 demo 真实可运行且输出符合协议。
# 需要 node（js 直接跑）+ docker（C#/Rust/PHP 走容器）；缺工具链会明确 SKIP，不会静默通过。
verify-demos:
	./scripts/verify-lang-demos.sh
