#!/usr/bin/env bash
# scripts/mut/M-AU.sh —— 变异 M-AU：FromMap 用 float64 回推整型
# 依据：docs/governance/p2-design.md §7.3 M-AU
# 用法：bash scripts/mut/M-AU.sh <worktree-绝对路径>
# 契约：① 只改一处；② 保留函数签名；③ 锚点恰好出现一次，否则非零退出。
set -euo pipefail
WT="${1:?usage: M-AU.sh <worktree>}"
F="$WT/internal/adapter/evolution.go"
test -f "$F" || { echo "MUT_TARGET_MISSING $F"; exit 2; }
python3 - "$F" <<'PY'
import re, sys
path = sys.argv[1]
lines = open(path, encoding='utf-8').read().splitlines(keepends=True)

def find_one(needle):
    hits = [i for i, l in enumerate(lines) if needle in l]
    if len(hits) != 1:
        sys.exit('MUT_ANCHOR_COUNT M-AU=%d（必须恰好 1 个锚点）' % len(hits))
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
    sys.exit('MUT_BLOCK_UNTERMINATED M-AU')

def if_start(i):
    start = i
    while start > 0 and not re.match(r'\s*if\b', lines[start]):
        start -= 1
    if not re.match(r'\s*if\b', lines[start]):
        sys.exit('MUT_ANCHOR_UNSUPPORTED M-AU')
    return start

find_one('func evolutionContractFromMap(')
start = find_one('func numberToInt(')
s, end = block_range(start)
case_line = None
for i in range(start, end + 1):
    if 'case json.Number:' in lines[i]:
        case_line = i
        break
if case_line is None:
    sys.exit('MUT_TARGET_COUNT M-AU=0')
hits = 0
for i in range(case_line, end + 1):
    if 'i, err := n.Int64()' in lines[i]:
        lines[i] = lines[i].replace('i, err := n.Int64()', 'f, err := n.Float64()', 1)
        hits += 1
    if 'return int(i), nil' in lines[i]:
        lines[i] = lines[i].replace('return int(i), nil', 'return int(f), nil', 1)
        hits += 1
if hits != 2:
    sys.exit('MUT_PATTERN_MISSING M-AU hits=%d' % hits)
open(path, 'w', encoding='utf-8').write(''.join(lines))
print('MUT_APPLIED M-AU')
PY
