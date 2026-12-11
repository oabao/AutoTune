#!/usr/bin/env bash
set -euo pipefail
[[ $# == 1 && $1 == /* && -f $1/.git ]] || { echo "usage: M-AI.sh <absolute-linked-worktree>" >&2; exit 2; }

python3 - "$1/internal/worker/worker.go" <<'PY'
import sys
from pathlib import Path

path = Path(sys.argv[1])
source = path.read_text(encoding="utf-8")
count = source.count("min_worker_version=")
if count != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-AI min_worker_version={count}")
gate = "\tif err := w.CheckClaimProtocol(); err != nil {\n\t\treturn nil, err\n\t}\n"
# Bind the deletion to Assign's capability loop, leaving the loop itself intact.
anchor = gate + "\tfor _, cap := range req.Capabilities {\n"
count = source.count(anchor)
if count != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-AI={count}")
start = source.index(anchor)
path.write_text(source[:start] + source[start + len(gate):], encoding="utf-8")
print("MUT_APPLIED M-AI")
PY
