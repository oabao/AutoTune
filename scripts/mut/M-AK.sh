#!/usr/bin/env bash
# scripts/mut/M-AK.sh —— 变异 M-AK：删未声明跳过 ⑦/⑧ 的分支
# 依据：docs/governance/p2-design.md §7.3 M-AK
# 用法：bash scripts/mut/M-AK.sh <worktree-绝对路径>
# 契约：① 只改一处；② 保留函数签名；③ 锚点恰好出现一次，否则非零退出。
set -euo pipefail
WT="${1:?usage: M-AK.sh <worktree>}"
F="$WT/internal/adapter/evolution.go"
test -f "$F" || { echo "MUT_TARGET_MISSING $F"; exit 2; }
python3 - "$F" <<'PY'
import re, sys
path = sys.argv[1]
lines = open(path, encoding='utf-8').read().splitlines(keepends=True)

def find_one(needle):
    hits = [i for i, l in enumerate(lines) if needle in l]
    if len(hits) != 1:
        sys.exit('MUT_ANCHOR_COUNT M-AK=%d（必须恰好 1 个锚点）' % len(hits))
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
    sys.exit('MUT_BLOCK_UNTERMINATED M-AK')

def if_start(i):
    start = i
    while start > 0 and not re.match(r'\s*if\b', lines[start]):
        start -= 1
    if not re.match(r'\s*if\b', lines[start]):
        sys.exit('MUT_ANCHOR_UNSUPPORTED M-AK')
    return start

find_one('req.Contract.Declared')
cands = [i for i, l in enumerate(lines) if 'if !req.Contract.Declared() {' in l]
if len(cands) != 1:
    sys.exit('MUT_TARGET_COUNT M-AK=%d' % len(cands))
s, e = block_range(cands[0])
del lines[s:e + 1]
open(path, 'w', encoding='utf-8').write(''.join(lines))
print('MUT_APPLIED M-AK')
PY
