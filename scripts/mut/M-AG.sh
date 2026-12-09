#!/usr/bin/env bash
# Apply M-AG from §7.3 to the supplied worktree.
set -euo pipefail
[[ $# == 1 && $1 == /* ]] || { echo "usage: M-AG.sh <absolute-worktree>" >&2; exit 2; }
target="$1/internal/store/repository.go"
[[ -f "$target" ]] || { echo "MUT_TARGET_MISSING $target" >&2; exit 2; }

python3 - "$target" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
source = path.read_text(encoding="utf-8")
anchor = "func (r *Repository) SaveRegistryProgram(row *model.ProgramRegistry) error {"
before = '''\tres := r.db.Model(&model.ProgramRegistry{}).Where("id = ?", row.ID).
\t\tWhere(clause.Eq{Column: model.ProgramRegistryVersionColumn, Value: row.EvolutionVersion}).
\t\tSelect(doUpdates).Updates(&next)
'''
after = '''\tres := r.db.Clauses(clause.OnConflict{
\t\tColumns: []clause.Column{{Name: "id"}},
\t\tDoUpdates: clause.AssignmentColumns(doUpdates),
\t}).Create(&next)
'''
if source.count(anchor) != 1 or source.count(before) != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-AG: anchor={source.count(anchor)} edit={source.count(before)}")
path.write_text(source.replace(before, after, 1), encoding="utf-8")
print("MUT_APPLIED M-AG")
PY
