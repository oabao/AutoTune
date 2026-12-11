#!/usr/bin/env bash
# 预期红身份 TestAdmitCandidateTable/level_unknown
# 保留解析与 ok 的引用，仅禁用解析失败时的拒绝。
set -euo pipefail
[[ $# == 1 && $1 == /* && -f $1/.git ]] || { echo "usage: M-BF.sh <absolute-linked-worktree>" >&2; exit 2; }
exec python3 - "$1/internal/adapter/evolution.go" <<'PY'
import sys
from pathlib import Path

path = Path(sys.argv[1])
source = path.read_bytes()
anchor = b'parsed, ok := ParseEvolutionLevel(string(level))\n\t\tif !ok {\n'
replacement = anchor.replace(b'if !ok {', b'if !ok && false {')
count = source.count(anchor)
if count != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-BF={count}")
path.write_bytes(source.replace(anchor, replacement, 1))
print("MUT_APPLIED M-BF")
PY
