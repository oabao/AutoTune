#!/usr/bin/env bash
# 预期红身份 TestAdmitCandidateTable/facts_incomplete_targets
# bind 会把空 Targets 同步给 Writes。让空 Targets 直接返回成功，才能观测到此变异。
set -euo pipefail
[[ $# == 1 && $1 == /* && -f $1/.git ]] || { echo "usage: M-BH.sh <absolute-linked-worktree>" >&2; exit 2; }
exec python3 - "$1/internal/adapter/evolution.go" <<'PY'
import sys
from pathlib import Path

path = Path(sys.argv[1])
source = path.read_bytes()
anchor = '\tif len(req.Facts.Targets) == 0 {\n\t\treturn fmt.Errorf("Targets 为空")\n'.encode()
replacement = b'\tif len(req.Facts.Targets) == 0 {\n\t\treturn nil\n'
count = source.count(anchor)
if count != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-BH={count}")
path.write_bytes(source.replace(anchor, replacement, 1))
print("MUT_APPLIED M-BH")
PY
