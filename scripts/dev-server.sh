#!/usr/bin/env bash
#
# dev-server.sh —— 启停本地开发服务（rsi-web）
#
# 为什么需要这个脚本：每次手动拼环境变量容易漏（尤其 RSI_CORE_HYGIENE_ROOT），
# 漏了不会报错，只会让 Core 卫生面板扫描到错的根、显示一个看起来正常但没意义的结论。
# 把「启动 = 事实」固化下来，避免每次凭记忆重拼。
#
# 用法：
#   scripts/dev-server.sh start     # 构建前端 + 构建二进制 + 启动（幂等：已在跑则先停）
#   scripts/dev-server.sh stop
#   scripts/dev-server.sh restart
#   scripts/dev-server.sh status
#   scripts/dev-server.sh logs      # 跟踪日志
#
# 环境变量（都可不设，用默认值）：
#   RSI_WEB_ADDR        监听地址，默认 :8088
#   RSI_DB_DSN          数据库，默认指向本机 docker rsi-postgres
#   RSI_CORE_HYGIENE_ROOT  Core 卫生扫描根，默认仓库根
#   RSI_SKIP_FE_BUILD=1 跳过前端构建（只改了 Go 时用）
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

GO="${GO:-/Users/zmb/rsi-toolchain/go/bin/go}"
ADDR="${RSI_WEB_ADDR:-:8088}"
PORT="${ADDR##*:}"
BIN="$ROOT/bin/rsi-web"
PIDFILE="$ROOT/bin/rsi-web.pid"
LOG="${RSI_WEB_LOG:-/tmp/rsi-web.log}"

export RSI_DB_DSN="${RSI_DB_DSN:-host=127.0.0.1 port=5432 user=rsi password=rsi_dev dbname=rsi sslmode=disable TimeZone=Asia/Shanghai}"
export RSI_CORE_HYGIENE_ROOT="${RSI_CORE_HYGIENE_ROOT:-$ROOT}"
export RSI_WEB_ADDR="$ADDR"

alive() {
  [ -f "$PIDFILE" ] && kill -0 "$(cat "$PIDFILE")" 2>/dev/null
}

do_stop() {
  if alive; then
    local pid; pid="$(cat "$PIDFILE")"
    echo "停止 rsi-web (pid=$pid)…"
    kill "$pid" 2>/dev/null || true
    for _ in $(seq 1 20); do alive || break; sleep 0.25; done
    alive && kill -9 "$pid" 2>/dev/null || true
  fi
  rm -f "$PIDFILE"
  # 兜底：端口仍被占用时报告，不盲目 kill 别人的进程
  if lsof -nP -iTCP:"$PORT" -sTCP:LISTEN >/dev/null 2>&1; then
    echo "⚠️  端口 $PORT 仍被占用，可能不是本脚本启动的进程：" >&2
    lsof -nP -iTCP:"$PORT" -sTCP:LISTEN | tail -n +2 >&2
  fi
}

do_start() {
  if alive; then
    echo "已在运行 (pid=$(cat "$PIDFILE"))，先停止…"
    do_stop
  fi

  if [ "${RSI_SKIP_FE_BUILD:-0}" != "1" ]; then
    echo "构建前端…"
    ( cd web && npm run build >/tmp/rsi-web-fe-build.log 2>&1 ) || {
      echo "前端构建失败，详见 /tmp/rsi-web-fe-build.log" >&2; tail -20 /tmp/rsi-web-fe-build.log >&2; exit 1; }
  fi

  echo "构建后端…"
  CGO_ENABLED=0 "$GO" build -o "$BIN" ./cmd/rsi-web

  echo "启动 rsi-web addr=$ADDR hygiene-root=$RSI_CORE_HYGIENE_ROOT ..."
  # ⚠️ 必须开独立会话（setsid 等价：fork + setsid + 再 fork）。
  # 踩过的坑：直接 `nohup ... &` 起的进程会在**调用者退出时被清理** ——
  # 表现在日志里有成功的 200 响应，但脚本一结束端口就空了，status 报「未运行」。
  # 用户要求「后台默认不要停，每次开发都要点进去看」，所以必须脱离会话。
  RSI_WEB_LOG="$LOG" python3 - "$BIN" "$ROOT" "$ADDR" <<'PY'
import os, sys, subprocess

bin_path, root, addr = sys.argv[1], sys.argv[2], sys.argv[3]
if os.fork() > 0:
    sys.exit(0)          # 父进程立即返回，不阻塞脚本
os.setsid()              # 脱离控制终端与会话
if os.fork() > 0:
    os._exit(0)          # 二次 fork，确保不再是会话首进程（不会被 SIGHUP 波及）

env = os.environ.copy()
log = open(os.environ.get("RSI_WEB_LOG", "/tmp/rsi-web.log"), "ab", buffering=0)
p = subprocess.Popen(
    [bin_path], cwd=root, env=env,
    stdout=log, stderr=log, stdin=subprocess.DEVNULL,
    start_new_session=True,
)
pidfile = os.path.join(root, "bin", "rsi-web.pid")
with open(pidfile, "w") as f:
    f.write(str(p.pid))
os._exit(0)
PY

  # 就绪探测：首页 200 才算起来，不靠 sleep 猜
  for _ in $(seq 1 60); do
    if curl -s -o /dev/null --max-time 2 "http://127.0.0.1:$PORT/"; then
      echo "✅ 已就绪：http://127.0.0.1:$PORT   (日志 $LOG)"
      echo "   演示账号：admin / admin123"
      return 0
    fi
    alive || { echo "进程已退出，日志：" >&2; tail -30 "$LOG" >&2; return 1; }
    sleep 0.5
  done
  echo "启动超时，日志：" >&2; tail -30 "$LOG" >&2; return 1
}

case "${1:-start}" in
  start)   do_start ;;
  stop)    do_stop; echo "已停止" ;;
  restart) do_stop; do_start ;;
  status)
    if alive; then echo "运行中 pid=$(cat "$PIDFILE")  http://127.0.0.1:$PORT"
    else echo "未运行"; exit 1; fi ;;
  logs)    tail -f "$LOG" ;;
  *) echo "用法: $0 {start|stop|restart|status|logs}" >&2; exit 2 ;;
esac
