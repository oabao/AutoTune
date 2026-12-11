"""Apply one PR5 wire-evidence mutation inside a linked worktree."""
import re
import sys
from pathlib import Path


mutation, worktree = sys.argv[1:]
root = Path(worktree)
if not root.is_absolute() or not (root / ".git").is_file():
    sys.exit("expected an absolute linked-worktree path")

targets = {
    "AH": ("internal/controlplane/runner.go", "func remoteJobSpec(", "PayloadBinding: candidate.Request.Binding,"),
    "AY": ("internal/agent/agent.go", "func (r *Runner) candidateJobSpec(", "PayloadBinding: candidate.Request.Binding,"),
    "AZ": ("internal/worker/adapter_identity.go", "func NewJobSpecWithAdapter(", "AdmissionFacts: candidate.Request.Facts,"),
    "BA": ("internal/controlplane/job_spec_source.go", "func (s *RegistryJobSpecSource) BuildJobSpecForRun(", "FrozenContract: candidate.Request.Contract,"),
    "BB": ("internal/worker/job.go", "type JobSpec struct {", None),
}
filename, host, assignment = targets[mutation]
path = root / filename
source = path.read_text(encoding="utf-8")


def unique(pattern, text):
    matches = list(re.finditer(pattern, text, re.MULTILINE))
    if len(matches) != 1:
        sys.exit(f"MUT_ANCHOR_COUNT M-{mutation}: {pattern!r}={len(matches)}")
    return matches[0]


start = unique("^" + re.escape(host), source).start()
end = source.index("\n}", start)
region = source[start:end]
if mutation == "BB":
    # Match the three adjacent new fields as one block, leaving every other tag alone.
    fields = (("FrozenContract", "frozen_contract"), ("AdmissionFacts", "admission_facts"),
              ("PayloadBinding", "payload_binding"))
    pattern = "\n".join(
        rf'^[ \t]+{field}[ \t]+adapter\.{field}[ \t]+`json:"{key}"`$' for field, key in fields
    )
    match = unique(pattern, region)
    replacement = re.sub(r'json:"[^"]+"', 'json:"-"', match.group())
else:
    match = unique(r"^[ \t]+" + re.escape(assignment) + r"\n", region)
    replacement = ""

before, after = start + match.start(), start + match.end()
path.write_text(source[:before] + replacement + source[after:], encoding="utf-8")
print(f"MUT_APPLIED M-{mutation}")
