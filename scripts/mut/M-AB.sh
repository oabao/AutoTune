#!/usr/bin/env bash
# scripts/mut/M-AB.sh —— 变异 M-AB：从 bootstrap.Programs() 汇总中删掉 starrocks
# 依据：docs/governance/p2-design.md §7.3 M-AB
# 用法：bash scripts/mut/M-AB.sh <worktree-绝对路径>
set -euo pipefail
WT="${1:?usage: M-AB.sh <worktree>}"
F="$WT/internal/adapter/bootstrap/programs.go"
test -f "$F" || { echo "MUT_TARGET_MISSING $F"; exit 2; }
python3 - "$F" <<'PY'
import sys
path = sys.argv[1]
lines = open(path, encoding='utf-8').read().splitlines(keepends=True)
hits = [i for i, l in enumerate(lines) if 'starrocks.DefaultProgram(),' in l]
if len(hits) != 1:
    sys.exit('MUT_ANCHOR_COUNT M-AB=%d（必须恰好 1 个锚点）' % len(hits))
import_hits = [i for i, l in enumerate(lines) if '"rsi-platform/internal/adapter/starrocks"' in l]
if len(import_hits) != 1:
    sys.exit('MUT_IMPORT_COUNT M-AB=%d（删除调用后 import 会变未使用，必须同时删掉）' % len(import_hits))
drop = {hits[0], import_hits[0]}
lines = [l for i, l in enumerate(lines) if i not in drop]
open(path, 'w', encoding='utf-8').write(''.join(lines))
print('MUT_APPLIED M-AB')
PY
