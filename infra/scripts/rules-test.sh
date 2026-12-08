#!/usr/bin/env bash
# Unit-tests observability/rules.yml (SLO recording and burn-rate rules) offline with vmalert-tool; no stack needed.
set -euo pipefail
cd "$(dirname "$0")/../observability"
docker run --rm -v "$PWD:/t:ro" -w /t victoriametrics/vmalert-tool:v1.102.1 unittest --files=rules_test.yml
