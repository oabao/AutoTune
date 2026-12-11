#!/usr/bin/env bash
# scripts/mut/M-G.sh —— 变异 M-G：返回内部切片（不拷贝）
# 依据：docs/governance/p2-design.md §7.3 M-G
# 用法：bash scripts/mut/M-G.sh <worktree-绝对路径>
set -euo pipefail
WT="${1:?usage: M-G.sh <worktree>}"
F="$WT/internal/controlplane/programs.go"
test -f "$F" || { echo "MUT_TARGET_MISSING $F"; exit 2; }
python3 - "$F" <<'PY'
import re, sys
path = sys.argv[1]
lines = open(path, encoding='utf-8').read().splitlines(keepends=True)

def find_one(needle):
    hits = [i for i, l in enumerate(lines) if needle in l]
    if len(hits) != 1:
        sys.exit('MUT_ANCHOR_COUNT M-G=%d（必须恰好 1 个锚点）' % len(hits))
    return hits[0]

def block_range(start):
    depth = 0
    seen = False
    for j in range(start, len(lines)):
        depth += lines[j].count('{') - lines[j].count('}')
        if '{' in lines[j]:
            seen = True
        if seen and depth == 0:
            return start, j
    sys.exit('MUT_BLOCK_UNTERMINATED M-G')

start = find_one('func (r *Registry) GetEvolutionContract(')
s, e = block_range(start)
cands = [i for i in range(s, e + 1) if 'adapter.CloneEvolutionContract(r.programs[i].Evolution)' in lines[i]]
if len(cands) != 1:
    sys.exit('MUT_TARGET_COUNT M-G=%d' % len(cands))
lines[cands[0]] = lines[cands[0]].replace(
    'adapter.CloneEvolutionContract(r.programs[i].Evolution)',
    'r.programs[i].Evolution', 1)
open(path, 'w', encoding='utf-8').write(''.join(lines))
print('MUT_APPLIED M-G')
PY
