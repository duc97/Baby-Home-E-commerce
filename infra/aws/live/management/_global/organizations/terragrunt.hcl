include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../../modules//organizations"
}

locals {
  log_archive = read_terragrunt_config("${get_terragrunt_dir()}/../../../log-archive/account.hcl").locals
  prod        = read_terragrunt_config("${get_terragrunt_dir()}/../../../prod/account.hcl").locals
  nonprod     = read_terragrunt_config("${get_terragrunt_dir()}/../../../nonprod/account.hcl").locals
  management  = read_terragrunt_config("${get_terragrunt_dir()}/../../account.hcl").locals
}

# Adopt what already exists. Replace the IDs, run `plan`, and the plan must show no create/destroy before the first apply.
generate "imports" {
  path      = "imports.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<EOF
import {
  to = aws_organizations_organization.this
  id = "o-REPLACE"
}

import {
  to = aws_organizations_organizational_unit.this["security"]
  id = "ou-REPLACE-security"
}

import {
  to = aws_organizations_organizational_unit.this["workloads"]
  id = "ou-REPLACE-workloads"
}

import {
  to = aws_organizations_account.this["log-archive"]
  id = "${local.log_archive.account_id}"
}

import {
  to = aws_organizations_account.this["prod"]
  id = "${local.prod.account_id}"
}

import {
  to = aws_organizations_account.this["nonprod"]
  id = "${local.nonprod.account_id}"
}
EOF
}

inputs = {
  accounts = {
    log-archive = { email = "aws-log-archive@REPLACE.example", ou = "security" }
    prod        = { email = "aws-prod@REPLACE.example", ou = "workloads" }
    nonprod     = { email = "aws-nonprod@REPLACE.example", ou = "workloads" }
  }
}
