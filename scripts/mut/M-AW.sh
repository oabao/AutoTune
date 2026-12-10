#!/usr/bin/env bash
set -euo pipefail
[[ $# == 1 && $1 == /* ]] || { echo "usage: M-AW.sh <absolute-worktree>" >&2; exit 2; }
[[ -f "$1/.git" ]] || { echo "expected an absolute linked-worktree path" >&2; exit 2; }

exec python3 - "$1/internal/agent/agent.go" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
source = path.read_text(encoding="utf-8")
form = '"F4"'
before = (
    'req := adapter.BranchRequest(r.contract, adapter.ChangeSource, "F5", sourceID)\n'
    '\t\tif denied := r.admit("G1-source-branch", req); denied != nil {'
)
for anchor in (form, before):
    count = source.count(anchor)
    if count != 1:
        sys.exit(f"MUT_ANCHOR_COUNT M-AW: {anchor!r}={count}")
after = before.replace('"F5"', form, 1)
path.write_text(source.replace(before, after, 1), encoding="utf-8")
print("MUT_APPLIED M-AW")
PY
