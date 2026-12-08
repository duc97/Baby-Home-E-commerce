#!/usr/bin/env bash
# Go part of .githooks/pre-commit: fails the commit on lint or gofmt issues.
# Checks only — unlike the frontend it does not auto-fix and re-stage.
set -euo pipefail

ROOT="$(git rev-parse --show-toplevel)"

mapfile -t staged < <(git -C "$ROOT" diff --cached --name-only --diff-filter=ACMR -- 'backend/*.go')
[[ ${#staged[@]} -gt 0 ]] || exit 0

echo "backend: linting (${#staged[@]} staged .go file(s))"
if ! "${ROOT}/backend/scripts/lint.sh" run ./...; then
  echo "backend: lint failed — fix the issues above; formatting: backend/scripts/lint.sh fmt" >&2
  exit 1
fi
