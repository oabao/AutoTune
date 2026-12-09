#!/usr/bin/env bash
# Apply M-L from §7.3 to the supplied worktree.
set -euo pipefail
[[ $# == 1 && $1 == /* ]] || { echo "usage: M-L.sh <absolute-worktree>" >&2; exit 2; }
target="$1/internal/controlplane/program_handler.go"
[[ -f "$target" ]] || { echo "MUT_TARGET_MISSING $target" >&2; exit 2; }

python3 - "$target" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
source = path.read_text(encoding="utf-8")
anchor = "func (h *ProgramHandler) Update("
before = "\t\tdef.Evolution = current.Evolution\n"
after = "\t\tdef.Evolution = adapter.EvolutionContract{}\n"
if source.count(anchor) != 1 or source.count(before) != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-L: anchor={source.count(anchor)} edit={source.count(before)}")
path.write_text(source.replace(before, after, 1), encoding="utf-8")
print("MUT_APPLIED M-L")
PY
