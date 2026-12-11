#!/usr/bin/env bash
# 预期红身份 TestSourcePatchRejectedBeforeWrite/coding_agent
# CheckCodingAgentSourceAdmission 直接进入 RunSourceOptimization，只让 coding-agent 分支忽略 G3 拒绝并进入 Build。
set -euo pipefail
[[ $# == 1 && $1 == /* && -f $1/.git ]] || { echo "usage: M-BJ.sh <absolute-linked-worktree>" >&2; exit 2; }
exec python3 - "$1/internal/agent/agent.go" <<'PY'
import sys
from pathlib import Path

path = Path(sys.argv[1])
source = path.read_bytes()
anchor = b'\tif denied := r.admit("G3-source-final", req); denied != nil {\n'
replacement = anchor.replace(b'denied != nil {', b'denied != nil && r.codingAgent == nil {')
count = source.count(anchor)
if count != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-BJ={count}")
path.write_bytes(source.replace(anchor, replacement, 1))
print("MUT_APPLIED M-BJ")
PY
