# Root config included by every unit. Terragrunt generates the backend, the AWS provider and (OpenTofu only) state encryption.
# Pins live in ../.mise.toml. Account IDs and the state key ARN come from the nearest account.hcl.
locals {
  account = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  region  = read_terragrunt_config(find_in_parent_folders("region.hcl", "missing.hcl"), { locals = { aws_region = "ap-southeast-1" } }).locals
  env     = read_terragrunt_config(find_in_parent_folders("env.hcl", "missing.hcl"), { locals = { env = "global" } }).locals

  # tf-plan on pull requests, tf-apply on approved runs on main (set by the workflow).
  role     = get_env("NHABE_TF_ROLE", "tf-plan")
  role_arn = "arn:aws:iam::${local.account.account_id}:role/nhabe-${local.role}"

  # Where state lives: the primary Region, or the DR replica during a Region outage (runbook in docs/k8s-aws-iac-plan.html).
  state_region = get_env("NHABE_STATE_REGION", "ap-southeast-1")
  state_bucket = "nhabe-tfstate-${local.account.account_name}-${local.state_region}"
  # The key ARN, never an alias: an alias resolves in the account of the caller's credentials.
  state_key = local.account.state_key_arn
}

remote_state {
  backend = "s3"
  generate = {
    path      = "backend.tf"
    if_exists = "overwrite_terragrunt"
  }
  # The bucket belongs to bootstrap/: Terragrunt must never create or change it.
  disable_init = true
  config = {
    bucket       = local.state_bucket
    key          = "${path_relative_to_include()}/tofu.tfstate"
    region       = local.state_region
    encrypt      = true
    kms_key_id   = local.state_key
    use_lockfile = true
    assume_role = {
      role_arn = local.role_arn
    }
  }
}

generate "provider" {
  path      = "provider.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<EOF
provider "aws" {
  region              = "${local.region.aws_region}"
  allowed_account_ids = ["${local.account.account_id}"]
  assume_role {
    role_arn = "${local.role_arn}"
  }
  default_tags {
    tags = {
      project    = "nhabe"
      env        = "${local.env.env}"
      component  = "${basename(get_terragrunt_dir())}"
      managed-by = "opentofu"
      iac-path   = "${path_relative_to_include()}"
    }
  }
}
EOF
}

# Client-side state and plan encryption is an OpenTofu feature; Terraform rejects this block.
# The key provider needs its own assume_role: it does not reuse the backend's or the provider's.
generate "encryption" {
  path      = "encryption.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<EOF
terraform {
  encryption {
    key_provider "aws_kms" "state" {
      kms_key_id = "${local.state_key}"
      region     = "${local.state_region}"
      key_spec   = "AES_256"
      assume_role = {
        role_arn = "${local.role_arn}"
      }
    }
    method "aes_gcm" "state" {
      keys = key_provider.aws_kms.state
    }
    state {
      method   = method.aes_gcm.state
      enforced = true
    }
    plan {
      method   = method.aes_gcm.state
      enforced = true
    }
  }
}
EOF
}
