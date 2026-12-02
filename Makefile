# RSI 平台构建脚本
# 使用：make build / make test / make vet

GOCMD := $(HOME)/rsi-toolchain/go/bin/go
CGO := CGO_ENABLED=0

.PHONY: build test vet fmt run-server verify-demos build-loadgen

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

# ─────────────────────────────────────────────────────────────────────────────
# 内置压测器 rsi-loadgen（serve 评测用，见 docs/design/serve-eval-design.md T04 / F-补5）
#
# 为什么必须交叉编译：平台宿主是 darwin/arm64，而压测客户端跑在 linux 容器里
# （design 文档 B2 / C10-5）。把宿主二进制挂进容器只会得到 `exec format error`。
#
# 为什么必须带这三个参数（可复现构建的前提，缺一条 sha256 就不稳定）：
#   -trimpath          去掉构建机的绝对路径（否则每个人编出来的二进制里都带着自己的 $HOME）
#   -buildvcs=false    不把 git 提交/工作区状态写进二进制（否则同一份代码在不同 commit 下 hash 不同）
#   -ldflags="-s -w -buildid="
#                      去符号表(-s) + 去调试信息(-w) + 清空 buildid（buildid 默认随机）
#
# 注意：Go 版本仍是 hash 的输入 —— 换 toolchain 会得到不同的 sha256。
# 因此 bin/rsi-loadgen.sha256 与产物**同时同地**生成（本目标一次跑完），不入库：
# 详见 bin/.gitignore。
#
# 刻意不用 '@' 隐藏命令：可复现构建的前提是「任何人都能一眼看到到底跑了什么」。
LOADGEN_PKG := ./cmd/rsi-loadgen
LOADGEN_LDFLAGS := -s -w -buildid=
LOADGEN_BINS := bin/rsi-loadgen-linux_amd64 bin/rsi-loadgen-linux_arm64 bin/rsi-loadgen-darwin_arm64
LOADGEN_MANIFEST := bin/rsi-loadgen.sha256

build-loadgen:
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux  GOARCH=amd64 $(GOCMD) build -trimpath -buildvcs=false -ldflags="$(LOADGEN_LDFLAGS)" -o bin/rsi-loadgen-linux_amd64  $(LOADGEN_PKG)
	CGO_ENABLED=0 GOOS=linux  GOARCH=arm64 $(GOCMD) build -trimpath -buildvcs=false -ldflags="$(LOADGEN_LDFLAGS)" -o bin/rsi-loadgen-linux_arm64  $(LOADGEN_PKG)
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GOCMD) build -trimpath -buildvcs=false -ldflags="$(LOADGEN_LDFLAGS)" -o bin/rsi-loadgen-darwin_arm64 $(LOADGEN_PKG)
	# 显式列文件而不是用 bin/rsi-loadgen-* 通配：
	# 通配会把上一轮生成的 bin/rsi-loadgen.sha256 也吸进去（重定向先创建文件，再展开通配），
	# 于是清单里出现「清单自己的 hash」，下一次校验必然失败。
	shasum -a 256 $(LOADGEN_BINS) > $(LOADGEN_MANIFEST)
	@# 自校验：证明清单与产物真的对得上，而不是只生成了一个文件
	shasum -a 256 -c $(LOADGEN_MANIFEST)
	ls -la $(LOADGEN_BINS) $(LOADGEN_MANIFEST)
