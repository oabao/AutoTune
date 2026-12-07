#!/usr/bin/env bash
# 统计 Core 目录里的产品名违规（P7a 的测量工具，供 P1 清零过程中反复使用）。
#
# 口径与判定逻辑的权威实现在 internal/governance/corehygiene；本脚本只做分派。
# 两者共用同一份目录清单常量，避免「脚本说 58、门禁说 473」这种两套口径。
#
# 用法：
#   scripts/core-product-names.sh             # 汇总
#   scripts/core-product-names.sh --by-file   # 逐文件
#
# 退出码契约（与 CLI 一致，见 docs/governance/p7a-design.md §11.2）：
#   0  报告成功产出（PASS 或 FAIL 都算 —— P1 期间必然 FAIL，不能因此让脚本不可用）
#   1  无法判定（扫描出错）
#   2  用法错误
set -euo pipefail

GO="${GO:-/Users/zmb/rsi-toolchain/go/bin/go}"
cd "$(dirname "$0")/.."

if [ ! -x "$GO" ]; then
  echo "找不到 Go：$GO（用 GO=/path/to/go 指定）" >&2
  exit 1
fi

CLI_DIR="./internal/governance/corehygiene/cmd/corehygiene"

# 条件必须收窄到**可执行入口**是否存在，而不是包目录是否存在。
# 反例（本项目真实踩过）：包目录先建好、cmd 后写，此时 `-d 包目录` 已为真，
# 脚本切到 go run 立即报「目录不存在」—— 而旧版脚本仍以 0 退出，表现为
# 「--by-file 返回 0 个文件、通过」。测量工具自己假通过是最坏的一种。
if [ -d "$CLI_DIR" ]; then
  exec "$GO" run "$CLI_DIR" "$@"
fi

echo "[prototype mode] $CLI_DIR 尚不存在，使用内置扫描原型" >&2
exec "$GO" run ./scripts/prototype/corescan "$@"
