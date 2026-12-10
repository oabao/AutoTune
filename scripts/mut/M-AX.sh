#!/usr/bin/env bash
set -euo pipefail
[[ $# == 1 && $1 == /* ]] || { echo "usage: M-AX.sh <absolute-worktree>" >&2; exit 2; }
[[ -f "$1/.git" ]] || { echo "expected an absolute linked-worktree path" >&2; exit 2; }

exec python3 - "$1/internal/controlplane/admission_event.go" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
source = path.read_text(encoding="utf-8")
before = '\t\tCounterValue: e.CounterValue,\n'
after = '\t\tCounterValue: 0,\n'
for anchor in ('counter_value', before):
    count = source.count(anchor)
    if count != 1:
        sys.exit(f"MUT_ANCHOR_COUNT M-AX: {anchor!r}={count}")
path.write_text(source.replace(before, after, 1), encoding="utf-8")
print("MUT_APPLIED M-AX")
PY
