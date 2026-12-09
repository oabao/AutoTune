#!/usr/bin/env bash
# scripts/mut/M-AD.sh —— 变异 M-AD：把 go-demo 的 Scopes 字面量置空
# 依据：docs/governance/p2-design.md §7.3 M-AD
# 用法：bash scripts/mut/M-AD.sh <worktree-绝对路径>
set -euo pipefail
WT="${1:?usage: M-AD.sh <worktree>}"
F="$WT/internal/controlplane/programs.go"
test -f "$F" || { echo "MUT_TARGET_MISSING $F"; exit 2; }
python3 - "$F" <<'PY'
import re, sys
path = sys.argv[1]
lines = open(path, encoding='utf-8').read().splitlines(keepends=True)
hits = [i for i, l in enumerate(lines) if 'ID: "go-demo", Name:' in l]
if len(hits) != 1:
    sys.exit('MUT_ANCHOR_COUNT M-AD=%d（必须恰好 1 个锚点）' % len(hits))
i = hits[0]
new, n = re.subn(r'Scopes:\s*\[\]string\{[^}]*\}', 'Scopes: []string{}', lines[i], count=1)
if n != 1:
    sys.exit('MUT_PATTERN_MISSING M-AD n=%d' % n)
lines[i] = new
open(path, 'w', encoding='utf-8').write(''.join(lines))
print('MUT_APPLIED M-AD')
PY
