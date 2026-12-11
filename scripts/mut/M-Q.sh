#!/usr/bin/env bash
set -euo pipefail
[[ $# == 1 && $1 == /* ]] || { echo "usage: M-Q.sh <absolute-worktree>" >&2; exit 2; }
exec python3 "$(dirname "$0")/candidate_mutation.py" Q "$1"
