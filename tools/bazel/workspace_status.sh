#!/usr/bin/env bash
# Bazel workspace status (--config=release). STABLE_* keys invalidate stamped outputs when
# they change; used by x_defs to set logging's version to the 12-char commit.
set -euo pipefail

commit="$(git rev-parse --short=12 HEAD)"
if ! git diff --quiet HEAD -- 2>/dev/null; then
  commit+="-dirty"
fi
echo "STABLE_GIT_COMMIT ${commit}"
