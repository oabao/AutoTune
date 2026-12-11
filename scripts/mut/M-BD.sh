#!/usr/bin/env bash
# 预期红身份 TestAdmitCandidateTable/contract_hash_mismatch
# 冻结契约只查 Version，移除同一条件里的 Hash 比较。
set -euo pipefail
[[ $# == 1 && $1 == /* && -f $1/.git ]] || { echo "usage: M-BD.sh <absolute-linked-worktree>" >&2; exit 2; }
exec python3 - "$1/internal/adapter/evolution.go" <<'PY'
import sys
from pathlib import Path

path = Path(sys.argv[1])
source = path.read_bytes()
anchor = b' || req.Contract.Hash != ContractHash(req.Contract.Body) {\n'
replacement = b' {\n'
count = source.count(anchor)
if count != 1:
    sys.exit(f"MUT_ANCHOR_COUNT M-BD={count}")
path.write_bytes(source.replace(anchor, replacement, 1))
print("MUT_APPLIED M-BD")
PY
