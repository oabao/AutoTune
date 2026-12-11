#!/usr/bin/env bash
# 预期红身份 TestAdmitCandidateTable/facts_incomplete_writes
# 删除 Writes 的空集合检查，非空 Writes 仍逐项校验。
set -euo pipefail
[[ $# == 1 && $1 == /* && -f $1/.git ]] || { echo "usage: M-BI.sh <absolute-linked-worktree>" >&2; exit 2; }
exec python3 - "$1/internal/adapter/evolution.go" <<'PY'
import sys
from pathlib import Path

path = Path(sys.argv[1])
source = path.read_bytes()
anchor = '\tif len(req.Binding.Writes) == 0 {\n\t\treturn fmt.Errorf("PayloadBinding.Writes 为空")\n\t}\n'.encode()
replacement = b''
count = source.count(anchor)
if count != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-BI={count}")
path.write_bytes(source.replace(anchor, replacement, 1))
print("MUT_APPLIED M-BI")
PY
