#!/usr/bin/env bash
set -euo pipefail
[[ $# == 1 && $1 == /* ]] || { echo "usage: M-AN.sh <absolute-worktree>" >&2; exit 2; }
[[ -f "$1/.git" ]] || { echo "expected an absolute linked-worktree path" >&2; exit 2; }

exec python3 - "$1/internal/optimizer/engine.go" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
source = path.read_text(encoding="utf-8")
role = '"G2-engine-loop"'
before = f'e.admit({role}, req)'
after = 'e.admit("G1-engine-pregen", req)'
for anchor in (role, before, after):
    count = source.count(anchor)
    if count != 1:
        sys.exit(f"MUT_ANCHOR_COUNT M-AN: {anchor!r}={count}")
path.write_text(source.replace(before, after, 1), encoding="utf-8")
print("MUT_APPLIED M-AN")
PY
