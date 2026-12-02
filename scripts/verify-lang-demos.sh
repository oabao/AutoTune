#!/usr/bin/env bash
#
# verify-lang-demos.sh —— 验证 4 个新增语言适配器（C# / JS / Rust / PHP）的 demo 程序
# 真的能跑通，并且输出符合 Adapter 解析协议的结构化 JSON。
#
# 为什么需要这个脚本：
#   语言适配器只交付代码是不够的——「新程序接入真的能跑通」必须由真实运行来证明。
#   本脚本对每个 demo 做三件事：
#     1. 真实执行一次负载，抓取 stdout 的 JSON 并断言必需字段齐全、status=ok、correctness=true；
#     2. 独立复算解析解（size*(size-1)/2）并比对 checksum，证明 correctness 校验不是空转；
#     3. 执行 --version，证明 Adapter 的版本识别链路可用。
#
# 工具链缺失时的行为：明确 SKIP 并打印缺失原因与安装提示，
#   绝不以「静默通过」掩盖「没验证」。任一 demo 真的失败则以非零码退出。
#
# 用法：
#   scripts/verify-lang-demos.sh                # 全部验证
#   scripts/verify-lang-demos.sh js csharp      # 只验证指定 demo（js|csharp|rust|php）
#   DEMO_SIZE=1000000 scripts/verify-lang-demos.sh
#
# 环境变量：
#   DEMO_SIZE     工作负载规模（默认 100000）
#   DEMO_ROUNDS   轮数/迭代数（默认 3）
#   DOTNET_IMAGE  C# 验证镜像（默认 mcr.microsoft.com/dotnet/sdk:8.0）
#   RUST_IMAGE    Rust 验证镜像（默认 rust:1-slim）
#   PHP_IMAGE     PHP 验证镜像（默认 php:8.3-cli）

set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"

DEMO_SIZE="${DEMO_SIZE:-100000}"
DEMO_ROUNDS="${DEMO_ROUNDS:-3}"
DOTNET_IMAGE="${DOTNET_IMAGE:-mcr.microsoft.com/dotnet/sdk:8.0}"
RUST_IMAGE="${RUST_IMAGE:-rust:1-slim}"
PHP_IMAGE="${PHP_IMAGE:-php:8.3-cli}"

# 协议必需字段（与 examples/go-demo 的 stdout JSON 完全一致）。
REQUIRED_FIELDS='["status","throughput","latency_ms","cpu_seconds","memory_bytes","checksum","correctness","workers","size"]'

PASS_COUNT=0
FAIL_COUNT=0
SKIP_COUNT=0
FAILED_DETAILS=()

# 颜色：非 TTY 时自动降级为空串（避免日志里出现转义序列）。
if [ -t 1 ]; then
  C_GREEN=$'\033[32m'; C_RED=$'\033[31m'; C_YELLOW=$'\033[33m'; C_BOLD=$'\033[1m'; C_RESET=$'\033[0m'
else
  C_GREEN=''; C_RED=''; C_YELLOW=''; C_BOLD=''; C_RESET=''
fi

log() { printf '%s\n' "$*"; }
pass() { printf '  %sPASS%s %s\n' "${C_GREEN}" "${C_RESET}" "$*"; PASS_COUNT=$((PASS_COUNT + 1)); }
fail() {
  printf '  %sFAIL%s %s\n' "${C_RED}" "${C_RESET}" "$*"
  FAIL_COUNT=$((FAIL_COUNT + 1))
  FAILED_DETAILS+=("$*")
}
skip() { printf '  %sSKIP%s %s\n' "${C_YELLOW}" "${C_RESET}" "$*"; SKIP_COUNT=$((SKIP_COUNT + 1)); }

# ---------------------------------------------------------------------------
# 工具探测
# ---------------------------------------------------------------------------

# has_cmd 判断命令是否存在。
has_cmd() { command -v "$1" >/dev/null 2>&1; }

# has_image 判断本地是否已有 docker 镜像（未拉取时不联网，避免验证脚本耗时不可控）。
has_image() { docker image inspect "$1" >/dev/null 2>&1; }

# cleanup_build_artifacts 删除 demo 目录下的构建产物（bin/obj/target/Cargo.lock）。
#
# 为什么必须清：docker 里构建出的产物是 **Linux** 可执行文件，留在仓库里会让
# 宿主机（如 macOS）后续运行时报 `exec format error` —— 一个极难定位的假故障
# （我在真机任务验证时就踩到了）。容器构建产生的文件属主是 root，宿主机 rm 删不掉，
# 因此再借一个一次性容器删。
cleanup_build_artifacts() {
  local dir="$1"
  [ -d "${dir}" ] || return 0
  rm -rf "${dir}/bin" "${dir}/obj" "${dir}/target" "${dir}/Cargo.lock" 2>/dev/null || true
  if [ -e "${dir}/bin" ] || [ -e "${dir}/obj" ] || [ -e "${dir}/target" ] || [ -e "${dir}/Cargo.lock" ]; then
    if has_cmd docker && has_image alpine:latest; then
      docker run --rm -v "${dir}:/app" alpine:latest \
        sh -c "rm -rf /app/bin /app/obj /app/target /app/Cargo.lock" >/dev/null 2>&1 || true
    fi
  fi
}

# first_available_image 返回候选列表中第一个「本地已有」的镜像名（都没有则输出空串）。
first_available_image() {
  local candidate
  for candidate in "$@"; do
    if has_image "${candidate}"; then
      printf '%s' "${candidate}"
      return 0
    fi
  done
  return 1
}

# ---------------------------------------------------------------------------
# 结果校验
# ---------------------------------------------------------------------------

# extract_json 从混合输出中取出最后一行 JSON 对象（dotnet/cargo 会先打印构建日志）。
extract_json() {
  printf '%s\n' "$1" | grep -E '^\{.*\}$' | tail -n 1
}

# expected_checksum 独立复算解析解并计算与 demo 完全一致的 checksum（sha256 前 8 字节）。
# 参数：$1=size
expected_checksum() {
  local size="$1"
  node -e '
    const crypto = require("crypto");
    const size = Number(process.argv[1]);
    const sum = (size * (size - 1)) / 2;
    process.stdout.write(crypto.createHash("sha256").update(String(sum), "utf8").digest("hex").slice(0, 16));
  ' "$size"
}

# validate_payload 校验 stdout payload 是否符合协议，并做独立正确性交叉验证。
# 参数：$1=label（demo 名，用于日志）；$2=原始 stdout；$3=期望的 size
validate_payload() {
  local label="$1" raw="$2" size="$3"
  local json
  json="$(extract_json "$raw")"
  if [ -z "$json" ]; then
    fail "${label}: 未在 stdout 找到 JSON 结果行（原始输出：$(printf '%s' "$raw" | tail -n 3 | tr '\n' ' ')）"
    return 1
  fi

  if ! has_cmd jq; then
    fail "${label}: 缺少 jq，无法校验 JSON（请先安装 jq）"
    return 1
  fi
  if ! printf '%s' "$json" | jq -e . >/dev/null 2>&1; then
    fail "${label}: 输出不是合法 JSON：${json}"
    return 1
  fi

  local missing
  missing="$(printf '%s' "$json" | jq -r --argjson need "${REQUIRED_FIELDS}" \
    '$need - keys | join(",")')"
  if [ -n "${missing}" ]; then
    fail "${label}: JSON 缺少必需字段：${missing}（实际输出：${json}）"
    return 1
  fi

  local status correctness
  status="$(printf '%s' "$json" | jq -r '.status | ascii_downcase')"
  correctness="$(printf '%s' "$json" | jq -r '.correctness')"
  if [ "${status}" != "ok" ]; then
    fail "${label}: status 期望 ok，实际 ${status}（输出：${json}）"
    return 1
  fi
  if [ "${correctness}" != "true" ]; then
    fail "${label}: correctness 期望 true，实际 ${correctness}（输出：${json}）"
    return 1
  fi

  # 数值型字段必须是 JSON number（字符串会让 Adapter 的 float64 解析失败）。
  local bad_types
  bad_types="$(printf '%s' "$json" | jq -r \
    '[to_entries[] | select(.key as $k | ["throughput","latency_ms","cpu_seconds","memory_bytes"] | index($k)) | select(.value | type != "number") | .key] | join(",")')"
  if [ -n "${bad_types}" ]; then
    fail "${label}: 以下字段不是 JSON number：${bad_types}"
    return 1
  fi

  local got_size
  got_size="$(printf '%s' "$json" | jq -r '.size')"
  if [ "${got_size}" != "${size}" ]; then
    fail "${label}: size 回显期望 ${size}，实际 ${got_size}"
    return 1
  fi

  # 独立交叉验证：用另一份实现（node）复算 sha256(sum)，与 demo 输出的 checksum 比对。
  # 这一步证明「correctness=true」不是写死的常量，而是真的算对了和。
  local want got
  want="$(expected_checksum "${size}")"
  got="$(printf '%s' "$json" | jq -r '.checksum')"
  if [ "${got}" != "${want}" ]; then
    fail "${label}: checksum 与独立复算不一致（期望 ${want}，实际 ${got}；size=${size}）"
    return 1
  fi

  pass "${label}: 协议字段齐全 / status=ok / correctness=true / checksum 与独立复算一致"
  printf '         %s\n' "${json}"
  return 0
}

# validate_version 校验 `--version` 输出版本号。
# 参数：$1=label；$2=原始 stdout
validate_version() {
  local label="$1" raw="$2"
  if ! printf '%s' "$raw" | grep -Eq 'demo[[:space:]]+[0-9]+\.[0-9]+\.[0-9]+'; then
    fail "${label}: --version 未输出合法版本号（原始输出：$(printf '%s' "$raw" | tail -n 3 | tr '\n' ' ')）"
    return 1
  fi
  pass "${label}: --version 输出 $(printf '%s' "$raw" | grep -Eo 'demo[[:space:]]+[0-9]+\.[0-9]+\.[0-9]+' | tail -n 1)"
  return 0
}

# ---------------------------------------------------------------------------
# 各语言 demo 的验证流程
# ---------------------------------------------------------------------------

verify_js() {
  log "${C_BOLD}[js]${C_RESET} examples/js-demo（本机 node）"
  if ! has_cmd node; then
    skip "js: 本机缺少 node（安装 Node.js >= 14 后重试）"
    return 0
  fi
  local out
  out="$(node "${ROOT_DIR}/examples/js-demo/index.js" --size="${DEMO_SIZE}" --rounds="${DEMO_ROUNDS}" 2>&1)"
  validate_payload "js" "${out}" "${DEMO_SIZE}"
  out="$(node "${ROOT_DIR}/examples/js-demo/index.js" --version 2>&1)"
  validate_version "js" "${out}"
}

verify_csharp() {
  log "${C_BOLD}[csharp]${C_RESET} examples/csharp-demo（docker: ${DOTNET_IMAGE}）"
  if ! has_cmd docker; then
    skip "csharp: 本机缺少 docker（或安装 .NET SDK 8 后手工执行 dotnet run -- --size=${DEMO_SIZE}）"
    return 0
  fi
  if ! has_image "${DOTNET_IMAGE}"; then
    skip "csharp: 本地无镜像 ${DOTNET_IMAGE}（先执行 docker pull ${DOTNET_IMAGE}）"
    return 0
  fi
  local out
  out="$(docker run --rm \
    -e DOTNET_CLI_TELEMETRY_OPTOUT=1 -e DOTNET_NOLOGO=1 \
    -v "${ROOT_DIR}/examples/csharp-demo:/app" -w /app \
    "${DOTNET_IMAGE}" bash -c "dotnet run -c Release -- --size=${DEMO_SIZE} --iterations=${DEMO_ROUNDS}" 2>&1)"
  validate_payload "csharp" "${out}" "${DEMO_SIZE}"
  out="$(docker run --rm \
    -e DOTNET_CLI_TELEMETRY_OPTOUT=1 -e DOTNET_NOLOGO=1 \
    -v "${ROOT_DIR}/examples/csharp-demo:/app" -w /app \
    "${DOTNET_IMAGE}" bash -c "dotnet run -c Release -- --version" 2>&1)"
  validate_version "csharp" "${out}"
  cleanup_build_artifacts "${ROOT_DIR}/examples/csharp-demo"
}

verify_rust() {
  log "${C_BOLD}[rust]${C_RESET} examples/rust-demo（docker: ${RUST_IMAGE}）"
  if ! has_cmd docker; then
    skip "rust: 本机缺少 docker（或安装 Rust 工具链后手工执行 cargo run --release -- --size=${DEMO_SIZE}）"
    return 0
  fi
  local image
  image="$(first_available_image "${RUST_IMAGE}" rust:1-slim rust:alpine rust:latest)"
  if [ -z "${image}" ]; then
    skip "rust: 本地无可用 Rust 镜像（候选：${RUST_IMAGE} / rust:alpine；先执行 docker pull ${RUST_IMAGE}）"
    return 0
  fi
  if [ "${image}" != "${RUST_IMAGE}" ]; then
    log "  注意：使用本地已有镜像 ${image}（非默认 ${RUST_IMAGE}）"
  fi
  local out
  out="$(docker run --rm -v "${ROOT_DIR}/examples/rust-demo:/app" -w /app \
    "${image}" sh -c "cargo run --release --quiet -- --size=${DEMO_SIZE} --iterations=${DEMO_ROUNDS}" 2>&1)"
  validate_payload "rust" "${out}" "${DEMO_SIZE}"
  out="$(docker run --rm -v "${ROOT_DIR}/examples/rust-demo:/app" -w /app \
    "${image}" sh -c "cargo run --release --quiet -- --version" 2>&1)"
  validate_version "rust" "${out}"
  cleanup_build_artifacts "${ROOT_DIR}/examples/rust-demo"
}

verify_php() {
  log "${C_BOLD}[php]${C_RESET} examples/php-demo"
  local out
  if has_cmd php; then
    out="$(php "${ROOT_DIR}/examples/php-demo/index.php" --size="${DEMO_SIZE}" --rounds="${DEMO_ROUNDS}" 2>&1)"
    validate_payload "php" "${out}" "${DEMO_SIZE}"
    out="$(php "${ROOT_DIR}/examples/php-demo/index.php" --version 2>&1)"
    validate_version "php" "${out}"
    return 0
  fi
  if ! has_cmd docker; then
    skip "php: 本机缺少 php 与 docker（安装 PHP >= 7.4 后重试）"
    return 0
  fi
  local image
  image="$(first_available_image php:8.3-cli php:8.2-cli php:8.1-cli php:7.4-cli php:7.0.0-apache)"
  if [ -z "${image}" ]; then
    skip "php: 本地无可用 php 镜像（候选：php:8.3-cli / php:7.0.0-apache；先执行 docker pull php:8.3-cli）"
    return 0
  fi
  if [ "${image}" != "php:8.3-cli" ]; then
    log "  注意：使用本地已有镜像 ${image}（非默认 php:8.3-cli）"
  fi
  out="$(docker run --rm -v "${ROOT_DIR}/examples/php-demo:/app" -w /app \
    "${image}" php index.php --size="${DEMO_SIZE}" --rounds="${DEMO_ROUNDS}" 2>&1)"
  validate_payload "php" "${out}" "${DEMO_SIZE}"
  out="$(docker run --rm -v "${ROOT_DIR}/examples/php-demo:/app" -w /app \
    "${image}" php index.php --version 2>&1)"
  validate_version "php" "${out}"
}

# ---------------------------------------------------------------------------
# 主流程
# ---------------------------------------------------------------------------

main() {
  local targets=("$@")
  if [ ${#targets[@]} -eq 0 ]; then
    targets=(js csharp rust php)
  fi

  log "验证语言适配器 demo（size=${DEMO_SIZE} rounds=${DEMO_ROUNDS}）"
  log "仓库根目录：${ROOT_DIR}"
  log ""

  for target in "${targets[@]}"; do
    case "${target}" in
      js) verify_js ;;
      csharp) verify_csharp ;;
      rust) verify_rust ;;
      php) verify_php ;;
      *)
        fail "未知 demo：${target}（可选：js | csharp | rust | php）"
        ;;
    esac
    log ""
  done

  log "结果：${C_GREEN}通过 ${PASS_COUNT}${C_RESET} / ${C_RED}失败 ${FAIL_COUNT}${C_RESET} / ${C_YELLOW}跳过 ${SKIP_COUNT}${C_RESET}"
  if [ "${FAIL_COUNT}" -gt 0 ]; then
    log "失败项："
    local detail
    for detail in "${FAILED_DETAILS[@]}"; do
      log "  - ${detail}"
    done
    exit 1
  fi
  if [ "${SKIP_COUNT}" -gt 0 ]; then
    log "注意：有 ${SKIP_COUNT} 项因工具链缺失被跳过，这些 demo 本次未得到验证。"
  fi
  log "提示：docker 构建产生的 bin/ obj/ target/ 已自动清理"
  log "      （跨平台的 Linux 产物留在仓库里会导致宿主机 exec format error）。"
  exit 0
}

main "$@"
