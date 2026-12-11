"""Apply a single PR4 mutation to the production source in a linked worktree."""
import sys
from pathlib import Path


def unique(text):
    matches = [i for i, line in enumerate(lines) if line.rstrip("\n") == text]
    if len(matches) != 1:
        raise SystemExit(f"MUT_ANCHOR_COUNT M-{mutation}: {text!r}={len(matches)}")
    return matches[0]


def block_end(start):
    indent = lines[start][:len(lines[start]) - len(lines[start].lstrip())]
    if not lines[start].rstrip().endswith("{"):
        raise SystemExit(f"MUT_EXPECTED_BLOCK M-{mutation}")
    for i in range(start + 1, len(lines)):
        if lines[i].rstrip("\n") == indent + "}":
            return i + 1
    raise SystemExit(f"MUT_UNTERMINATED_BLOCK M-{mutation}")


mutation, worktree = sys.argv[1:]
root = Path(worktree)
if not root.is_absolute() or not (root / ".git").is_file():
    raise SystemExit("expected an absolute linked-worktree path")

path = root / {
    "T": "internal/optimizer/engine.go",
    "AJ": "internal/controlplane/admission_event.go",
}.get(mutation, "internal/agent/agent.go")
lines = path.read_text(encoding="utf-8").splitlines(keepends=True)

if mutation in {"R", "S"}:
    gate = unique('\t\t\tif denied := r.admit("G2-candidate-loop", req); denied != nil {')
    end = block_end(gate)
    if lines[end].strip() != "actx.Candidate = &payload":
        raise SystemExit("missing admitted payload assignment")
    end += 1
    after = unique("\t\t\tmemo.MarkTested(cfg)" if mutation == "R" else
                   "\t\t\tattemptID := gate.beginAttempt(key)") + 1
    if after <= end:
        raise SystemExit("unexpected G2 ordering")
    lines[gate:after] = lines[end:after] + lines[gate:end]
elif mutation == "U":
    start = unique("\tfloor := lim.CandidateFloor(n)")
    branch = unique("\tif len(cfgs) < floor {")
    end = block_end(branch)
    if branch != start + 1 or lines[end].strip() != "return cfgs":
        raise SystemExit("unexpected backfill branch")
    del lines[start:end]
elif mutation == "V":
    start = unique("\tif len(cfgs) > n {")
    end = block_end(start)
    if not start < unique("\t\tcfgs = cfgs[:n]") < end:
        raise SystemExit("missing truncation branch")
    del lines[start:end]
elif mutation == "AJ":
    host = unique("func emitAdmissionEvent(repo *store.Repository, e adapter.AdmissionRejection) (err error) {")
    start = unique("\terr = repo.DB().Create(&model.AdmissionEvent{")
    end = unique("\t}).Error") + 1
    if start != host + 1 or end <= start or lines[end].strip() != "return err":
        raise SystemExit("unexpected admission event writer")
    del lines[start:end]
else:
    single_lines = {
        "Q": "\t\t\t\tskips = append(skips, optimizer.AdmissionSkip(denied, cfg))",
        "T": "\t\tadapter.ResetConfiguration(actx, baselineConfig)",
        "Z": '\t\t\tout.batch.record("FILTERED", i+1)',
        "AA": "\t\tbatch.recordTruncated(n)",
    }
    del lines[unique(single_lines[mutation])]

path.write_text("".join(lines), encoding="utf-8")
print(f"MUT_APPLIED M-{mutation}")
