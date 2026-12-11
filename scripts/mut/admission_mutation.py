"""Apply one PR3 mutation to a detached worktree, validating every anchor first."""
import sys
from pathlib import Path


def unique(lines, text):
    matches = [i for i, line in enumerate(lines) if text in line]
    if len(matches) != 1:
        raise SystemExit(f"MUT_ANCHOR_COUNT {text}: {len(matches)}")
    return matches[0]


mutation, arg = sys.argv[1:]
root = Path(arg)
if not root.is_absolute() or not (root / ".git").is_file():
    raise SystemExit("expected an absolute linked-worktree path")

agent = "internal/agent/agent.go"
engine = "internal/optimizer/engine.go"
executor = "internal/worker/executor.go"
event = "internal/controlplane/admission_event.go"
gates = {
    "A": (agent, "G1-config-branch"),
    "B": (agent, "G2-candidate-loop"),
    "C1": (engine, "G1-engine-pregen"),
    "C2": (engine, "G2-engine-loop"),
    "D": (executor, "G3-worker-boundary"),
    # T16's terminal fixture already admits SOURCE at G1. Its forbidden
    # path exists only after generation. Keep that upstream control fixed.
    "E": (agent, "G3-source-final"),
}
edits = {}


def read(path):
    return (root / path).read_text().splitlines(keepends=True)


if mutation in gates:
    path, role = gates[mutation]
    lines = read(path)
    start = unique(lines, f'.admit("{role}", req)')
    indent = lines[start][:len(lines[start]) - len(lines[start].lstrip())]
    if not lines[start].lstrip().startswith("if denied :="):
        raise SystemExit("unexpected gate shape")
    end = next((i for i in range(start+1, len(lines)) if lines[i].rstrip() == indent+"}"), None)
    if end is None:
        raise SystemExit("unterminated admission gate")
    # Remove the gate's private request along with it. F5's terminal request
    # also identifies the subsequently registered source candidate.
    if mutation != "E":
        if not lines[start - 1].startswith(indent + "req := "):
            raise SystemExit("missing gate request")
        start -= 1
    edits[path] = lines[:start] + lines[end+1:]
elif mutation in ("W", "AE"):
    lines = read(event)
    del lines[unique(lines, "RoleID:" if mutation == "W" else "FormID:")]
    edits[event] = lines
elif mutation == "N":
    # Remove one item of wire evidence at declaration, producer and consumer.
    # Validate all three anchors before writing either file.
    path = "internal/worker/job.go"
    lines = read(path)
    drop = {
        unique(lines, 'json:"admission_facts"'),
        unique(lines, "spec.AdmissionFacts ="),
        unique(lines, "s.AdmissionFacts ="),
    }
    edits[path] = [line for i, line in enumerate(lines) if i not in drop]
    lines = read(executor)
    del lines[unique(lines, "spec.AdmissionFacts,")]
    edits[executor] = lines
else:
    raise SystemExit(f"unknown mutation: {mutation}")

for path, lines in edits.items():
    (root / path).write_text("".join(lines))
print(f"MUT_APPLIED M-{mutation}")
