#!/usr/bin/env bash
# 预期红身份 TestAdmitCandidateTable/stage_missing
# AdmitCandidate 跳过 stage 校验，空 stage 将走到 PASS。
set -euo pipefail
[[ $# == 1 && $1 == /* && -f $1/.git ]] || { echo "usage: M-BC.sh <absolute-linked-worktree>" >&2; exit 2; }
exec python3 - "$1/internal/adapter/evolution.go" <<'PY'
import sys
from pathlib import Path

path = Path(sys.argv[1])
source = path.read_bytes()
anchor = b'\tif !validStage(req.Stage) {\n'
replacement = b'\tif false {\n'
count = source.count(anchor)
if count != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-BC={count}")
path.write_bytes(source.replace(anchor, replacement, 1))
print("MUT_APPLIED M-BC")
PY
