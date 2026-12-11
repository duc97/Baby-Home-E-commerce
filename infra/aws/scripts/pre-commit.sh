#!/usr/bin/env bash
# IaC part of .githooks/pre-commit: fails the commit on unformatted or unparsable Terraform/Terragrunt files.
# Checks only (no auto-fix): run `terraform fmt -recursive` / `terragrunt hcl fmt` in infra/aws to fix.
set -euo pipefail

ROOT="$(git rev-parse --show-toplevel)"

mapfile -t staged < <(git -C "$ROOT" diff --cached --name-only --diff-filter=ACMR -- 'infra/aws/*.tf' 'infra/aws/*.hcl' 'infra/aws/*.rego')
[[ ${#staged[@]} -gt 0 ]] || exit 0

echo "infra/aws: checking ${#staged[@]} staged file(s)"
cd "$ROOT/infra/aws"

# OpenTofu is the chosen runtime; plain Terraform formats HCL identically, so either is fine for fmt.
fmt=""
for t in tofu terraform; do
  if command -v "$t" >/dev/null 2>&1; then fmt="$t"; break; fi
done

if [[ -n "$fmt" ]]; then
  if ! "$fmt" fmt -check -recursive modules bootstrap >/dev/null; then
    echo "infra/aws: $fmt fmt found unformatted files — run: (cd infra/aws && $fmt fmt -recursive modules bootstrap)" >&2
    exit 1
  fi
else
  echo "infra/aws: neither tofu nor terraform on PATH, skipping fmt (install via 'mise install' in infra/aws)" >&2
fi

if command -v terragrunt >/dev/null 2>&1; then
  if ! terragrunt hcl fmt --check >/dev/null 2>&1; then
    echo "infra/aws: terragrunt hcl fmt found unformatted files — run: (cd infra/aws && terragrunt hcl fmt)" >&2
    exit 1
  fi
else
  echo "infra/aws: terragrunt not on PATH, skipping hcl fmt" >&2
fi

if command -v tflint >/dev/null 2>&1 && [[ -d .tflint.d || -f .tflint.hcl ]]; then
  # shortcut: lints the module tree only, units are thin wrappers; add live/ when it holds real resources.
  while IFS= read -r d; do
    (cd "$d" && tflint --config="$ROOT/infra/aws/.tflint.hcl") || { echo "infra/aws: tflint failed in $d" >&2; exit 1; }
  done < <(find modules -mindepth 1 -maxdepth 1 -type d)
fi
