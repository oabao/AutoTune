#!/usr/bin/env bash
# 预期红身份 TestAdmitCandidateTable/facts_incomplete_scopes
# 删除 TouchedScopes 的空集合检查，非空 scope 仍逐项校验。
set -euo pipefail
[[ $# == 1 && $1 == /* && -f $1/.git ]] || { echo "usage: M-BG.sh <absolute-linked-worktree>" >&2; exit 2; }
exec python3 - "$1/internal/adapter/evolution.go" <<'PY'
import sys
from pathlib import Path

path = Path(sys.argv[1])
source = path.read_bytes()
anchor = '\tif len(req.Facts.TouchedScopes) == 0 {\n\t\treturn fmt.Errorf("TouchedScopes 为空")\n\t}\n'.encode()
replacement = b''
count = source.count(anchor)
if count != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-BG={count}")
path.write_bytes(source.replace(anchor, replacement, 1))
print("MUT_APPLIED M-BG")
PY
