#!/usr/bin/env bash
# 统计 Core 目录里的产品名违规（绝对零判定：违规 0 / 禁止依赖边 0 才 PASS）。
#
# 口径与判定逻辑的权威实现在 internal/governance/corehygiene；本脚本只做分派。
# 两者共用同一份目录清单常量，避免「脚本说 58、门禁说 473」这种两套口径。
#
# 用法：
#   scripts/core-product-names.sh             # 汇总
#   scripts/core-product-names.sh --by-file   # 逐文件
#
# 退出码契约（与 CLI 一致，见 docs/governance/p7b-design.md §4 Q4）：
#   0  PASS（违规 0 条且禁止依赖边 0 条）
#   3  FAIL（存在产品名违规或禁止依赖边 —— 判定完成了，结论是不通过）
#   1  无法判定（口径不符 / 0 文件 / 缺目录 / 目录空壳 / 解析失败 / 依赖图扫不动）
#   2  用法错误
#
# ★ 为什么不直接用 go 的 `run` 子命令跑入口：那会把子程序的任何非 0 退出码
# **塌陷成 1**（它把「程序失败」与「编译/启动失败」混进同一个码）。那样
# FAIL(3) 与「无法判定」(1) 在脚本层完全同形 ——「fail 模式」在这条路径上
# 就是假的：谁按老习惯看退出码，会把 FAIL 读成「环境坏了」。
# 编译一次再直接跑，退出码原样透传。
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
# 而入口还不存在；那种状态下**绝不能**回退到「内置扫描原型」—— 原型不查依赖边、
# 且只要统计成功就 exit 0，会表现为「--by-file 返回 0 个文件、通过」的假绿。
# 测量工具自己假通过是最坏的一种，所以入口缺失一律 fail closed（见下方 exit 1）。
if [ -d "$CLI_DIR" ]; then
  BIN_DIR="$(mktemp -d)"
  trap 'rm -rf "$BIN_DIR"' EXIT INT TERM
  if ! "$GO" build -o "$BIN_DIR/corehygiene" "$CLI_DIR"; then
    echo "corehygiene 构建失败" >&2
    exit 1
  fi
  # 不能 exec：需要保留 trap 收尾（清理临时目录）；退出码经 code 原样透传。
  set +e
  "$BIN_DIR/corehygiene" "$@"
  code=$?
  set -e
  exit "$code"
fi

# 正式入口缺失：拒绝回退到原型。
# 原型（scripts/prototype/corescan）不查依赖边、且只要统计成功就 exit 0 —— 一旦回退到它，
# 「FAIL 是否真的 FAIL」这条契约就被整体绕开：哪怕仓库里有违规也照样 0 退出，形成假绿。
# 入口不存在本身就是「无法判定」，必须 fail closed，而不是给一个看起来干净的 0。
echo "corehygiene 正式入口缺失：$CLI_DIR 不存在，拒绝回退到原型（原型不查依赖边且退出 0，会造成假绿）" >&2
exit 1
