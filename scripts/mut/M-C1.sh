#!/usr/bin/env bash
set -euo pipefail
[[ $# == 1 && $1 == /* ]] || { echo "usage: M-C1.sh <absolute-worktree>" >&2; exit 2; }
exec python3 "$(dirname "$0")/admission_mutation.py" C1 "$1"
