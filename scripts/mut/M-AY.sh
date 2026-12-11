#!/usr/bin/env bash
set -euo pipefail
[[ $# == 1 && $1 == /* ]] || { echo "usage: M-AY.sh <absolute-worktree>" >&2; exit 2; }
exec python3 "$(dirname "$0")/job_spec_mutation.py" AY "$1"
