#!/usr/bin/env bash
set -euo pipefail
[[ $# == 1 && $1 == /* && -f $1/.git ]] || { echo "usage: M-AV.sh <absolute-linked-worktree>" >&2; exit 2; }

python3 - "$1/internal/worker/worker.go" <<'PY'
import sys
from pathlib import Path

path = Path(sys.argv[1])
source = path.read_text(encoding="utf-8")
anchor = (
    "\trequired := prerecheckCapability\n"
    "\tif !hasCapability(w.Capabilities, required) {\n"
    '\t\treturn fmt.Errorf("%w: worker_version=%d 声明了 %d 项能力，缺少 %s", errClaimProtocol, w.WorkerVersion, len(w.Capabilities), required)\n'
    "\t}\n"
)
count = source.count(anchor)
if count != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-AV={count}")
path.write_text(source.replace(anchor, "", 1), encoding="utf-8")
print("MUT_APPLIED M-AV")
PY
