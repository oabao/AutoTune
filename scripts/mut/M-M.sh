#!/usr/bin/env bash
# Apply M-M from §7.3 to the supplied worktree.
set -euo pipefail
[[ $# == 1 && $1 == /* ]] || { echo "usage: M-M.sh <absolute-worktree>" >&2; exit 2; }
target="$1/internal/controlplane/program_handler.go"
[[ -f "$target" ]] || { echo "MUT_TARGET_MISSING $target" >&2; exit 2; }

python3 - "$target" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
source = path.read_text(encoding="utf-8")
anchor = "func SyncPrograms(reg *Registry, repo *store.Repository) error {"
before = "\t\t\t\tif row.EvolutionContract == nil {\n"
after = "\t\t\t\tif true {\n"
if source.count(anchor) != 1 or source.count(before) != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-M: anchor={source.count(anchor)} edit={source.count(before)}")
path.write_text(source.replace(before, after, 1), encoding="utf-8")
print("MUT_APPLIED M-M")
PY
