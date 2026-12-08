#!/usr/bin/env bash
# 脚本级退出码契约测试（P7b fail 模式）：直接跑 scripts/core-product-names.sh 的四种码。
#
# 为什么要有这一层：Go 侧 check_test.go 只覆盖 Check() 的判定，但「脚本把 Check 的结论
# 原样透传成 0/3/1/2」以及「正式入口缺失时 fail closed、不回退原型」只有真跑脚本才能验证。
# 全部 fixture 造在 mktemp -d 里：不往仓库塞违规样本，也不依赖真实仓库内容。
#
# ★ 目录清单（11 项）必须与 internal/governance/corehygiene/naming.go 的
#   checkedPackages(10 项) + checkedFlatDirs(1 项) 同步 —— 改清单必须同步改本文件。
#   否则 clean fixture 会被判「Core 目录缺失 / 口径指纹不符」而误红。
#
# 退出码契约（见 docs/governance/p7b-design.md §4 Q4）：
#   0 PASS / 3 FAIL / 1 无法判定 / 2 用法错误
set -uo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SCRIPT="$REPO_ROOT/scripts/core-product-names.sh"
GO="${GO:-/Users/zmb/rsi-toolchain/go/bin/go}"
export GO
export CGO_ENABLED=0

# 与 naming.go 同步的登记目录清单：10 个递归包 + 1 个只扫顶层的目录。
CORE_DIRS=(
  internal/controlplane
  internal/optimizer
  internal/benchmark
  internal/model
  internal/agent
  internal/worker
  internal/knowledge
  internal/meta
  internal/global
  internal/codingagent
  internal/adapter
)

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT INT TERM

# make_root <root>：造一个「所有 11 个登记目录都至少有 1 个干净 .go」的 fixture 根。
make_root() {
  local root="$1" d
  for d in "${CORE_DIRS[@]}"; do
    mkdir -p "$root/$d"
    printf 'package probe\n\nfunc Probe() {}\n' > "$root/$d/probe.go"
  done
}

clean="$tmp/clean";   make_root "$clean"
fail="$tmp/fail";     make_root "$fail"
broken="$tmp/broken"; make_root "$broken"

# fail 根：internal/model 里加一条含产品名的 C1 标识符违规（pulsar）。
printf 'package model\n\nvar zzPulsar = 1\n' > "$fail/internal/model/bad.go"

# broken 根：删掉 internal/worker 整个目录 ⇒ ErrCoreDirMissing ⇒ ERROR。
rm -rf "$broken/internal/worker"

run=0; pass=0; failed=0
failures=()

# check <name> <want_code> <want_stdout|- > <want_stderr|- > <cmd...>
# 捕获 stdout / stderr 分开校验，失败时打印两侧原文并记入 failures。
check() {
  local name="$1" want_code="$2" want_out="$3" want_err="$4"; shift 4
  run=$((run + 1))
  printf '[RUN] %s\n' "$name"
  local so="$tmp/.so" se="$tmp/.se" code ok=1 detail=""
  "$@" >"$so" 2>"$se"; code=$?
  if [ "$code" -ne "$want_code" ]; then ok=0; detail="${detail}期望 exit=$want_code，实得 $code; "; fi
  if [ "$want_out" != "-" ] && ! grep -qF -- "$want_out" "$so"; then
    ok=0; detail="${detail}stdout 缺 \"$want_out\"; "
  fi
  if [ "$want_err" != "-" ] && ! grep -qF -- "$want_err" "$se"; then
    ok=0; detail="${detail}stderr 缺 \"$want_err\"; "
  fi
  if [ "$ok" -eq 1 ]; then
    pass=$((pass + 1)); printf '[PASS] %s\n' "$name"
  else
    failed=$((failed + 1)); failures+=("$name")
    printf '[FAIL] %s\n        %s\n' "$name" "$detail"
    printf '        --- stdout ---\n'; sed 's/^/        | /' "$so"
    printf '        --- stderr ---\n'; sed 's/^/        | /' "$se"
  fi
}

# 1) clean 根：所有登记目录干净 ⇒ PASS，exit 0。
check "clean 根 ⇒ PASS(0)" 0 "status=PASS" - \
  bash "$SCRIPT" --root "$clean"

# 2) fail 根：model 里一条 pulsar 违规 ⇒ FAIL，exit 3（判定完成、结论是不通过）。
check "fail 根 ⇒ FAIL(3)" 3 "status=FAIL" - \
  bash "$SCRIPT" --root "$fail"

# 3) broken 根：缺 internal/worker ⇒ ERROR（无法判定），exit 1。
check "broken 根（缺目录）⇒ ERROR(1)" 1 "status=ERROR" - \
  bash "$SCRIPT" --root "$broken"

# 4) --root 指向不存在的目录 ⇒ 用法错误 exit 2。
check "--root /nonexistent ⇒ 用法错误(2)" 2 - - \
  bash "$SCRIPT" --root /nonexistent

# 5) 未知参数 ⇒ 用法错误 exit 2。
check "未知参数 --nope ⇒ 用法错误(2)" 2 - - \
  bash "$SCRIPT" --nope

# 6) 正式入口缺失不得假绿：把脚本复制到同相对深度的临时 repo，CLI_DIR 指向确定不存在的路径。
#    复制到 $tmp/repo/scripts/，脚本内 `cd "$(dirname "$0")/.."` 会落到 $tmp/repo（存在），
#    CLI_DIR 被改成 ./.../cmd/__absent__（一定不存在）⇒ 必须 fail closed，exit 1 且 stderr 有拒绝文案。
absent_scripts="$tmp/repo/scripts"
mkdir -p "$absent_scripts"
sed 's#^CLI_DIR=.*#CLI_DIR="./internal/governance/corehygiene/cmd/__absent__"#' \
  "$SCRIPT" > "$absent_scripts/core-product-names.sh"
chmod +x "$absent_scripts/core-product-names.sh"
check "正式入口缺失 ⇒ fail closed(1) 且拒绝回退原型" 1 - "拒绝回退到原型" \
  bash "$absent_scripts/core-product-names.sh" --root "$clean"

printf '\n[SUMMARY] RUN=%d PASS=%d FAIL=%d\n' "$run" "$pass" "$failed"
if [ "$failed" -ne 0 ]; then
  printf '失败用例：\n'
  printf '  - %s\n' "${failures[@]}"
  exit 1
fi
exit 0
