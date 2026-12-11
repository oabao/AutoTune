#!/usr/bin/env bash
# 预期红身份 TestAdmitCandidateTable/kind_unknown
# 跳过 Kind 词表校验，未知类型随后触发 KIND_NOT_ALLOWED。
set -euo pipefail
[[ $# == 1 && $1 == /* && -f $1/.git ]] || { echo "usage: M-BE.sh <absolute-linked-worktree>" >&2; exit 2; }
exec python3 - "$1/internal/adapter/evolution.go" <<'PY'
import sys
from pathlib import Path

path = Path(sys.argv[1])
source = path.read_bytes()
anchor = b'\tif !req.Facts.Kind.Valid() {\n'
replacement = b'\tif false {\n'
count = source.count(anchor)
if count != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-BE={count}")
path.write_bytes(source.replace(anchor, replacement, 1))
print("MUT_APPLIED M-BE")
PY
