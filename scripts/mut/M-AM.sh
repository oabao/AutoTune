#!/usr/bin/env bash
set -euo pipefail
[[ $# == 1 && $1 == /* ]] || { echo "usage: M-AM.sh <absolute-worktree>" >&2; exit 2; }
[[ -f "$1/.git" ]] || { echo "expected an absolute linked-worktree path" >&2; exit 2; }

exec python3 - "$1/internal/agent/agent.go" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
source = path.read_text(encoding="utf-8")
role = '"G1-source-branch"'
request = 'req := adapter.BranchRequest(r.contract, adapter.ChangeSource, "F5", sourceID)'
gate = f'if denied := r.admit({role}, req); denied != nil {{'
before = (
    f'\t\t{request}\n'
    f'\t\t{gate}\n'
    '\t\t\tskips = append(skips, optimizer.AdmissionSkip(denied, nil))\n'
    '\t\t\tsourceErr = denied\n'
    '\t\t}\n'
)
create = '\troot, cleanup, wtCtx, werr := r.CreateSourceWorktree(actx, parse.Data, file, baselineConfig)\n'
cleanup = '\tdefer cleanup()\n'
for anchor in (role, before, create, cleanup):
    count = source.count(anchor)
    if count != 1:
        sys.exit(f"MUT_ANCHOR_COUNT M-AM: {anchor!r}={count}")
if not source.index(before) < source.index(create) < source.index(cleanup):
    sys.exit("M-AM: unexpected source worktree creation order")

# Run supplies the branch ID. Direct callers of RunSourceOptimization did
# not pass through this gate. Use the callee's skip sink and error return.
after = (
    '\tif sourceID := r.sourceID; sourceID != "" {\n'
    f'\t\t{request}\n'
    f'\t\t{gate}\n'
    '\t\t\trecordSkip(optimizer.AdmissionSkip(denied, nil))\n'
    '\t\t\treturn denied\n'
    '\t\t}\n'
    '\t}\n'
)
source = source.replace(before, '', 1).replace(cleanup, cleanup + after, 1)
path.write_text(source, encoding="utf-8")
print("MUT_APPLIED M-AM")
PY
