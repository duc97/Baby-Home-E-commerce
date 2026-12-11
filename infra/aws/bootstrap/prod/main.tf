# Run once per account by a person with admin rights (Identity Center), with local state.
# Afterwards move the state into the bucket it created: see backend.tf.example and README.md.
terraform {
  required_version = "~> 1.11.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

variable "account_id" {
  description = "12-digit ID of this account; the providers refuse any other."
  type        = string
}

variable "account_name" {
  description = "Short account name (management, log-archive, prod, nonprod)."
  type        = string
}

variable "dr_region" {
  description = "Region of the replicated state bucket."
  type        = string
}

variable "github_repo" {
  description = "GitHub repository (org/repo) trusted by the CI roles."
  type        = string
}

variable "apply_environment" {
  description = "GitHub Environment that may assume the apply role."
  type        = string
}

variable "apply_workflow_ref" {
  description = "job_workflow_ref allowed to assume the apply role."
  type        = string
}

provider "aws" {
  region              = "ap-southeast-1"
  allowed_account_ids = [var.account_id]

  default_tags {
    tags = { project = "nhabe", env = "global", component = "bootstrap", managed-by = "opentofu" }
  }
}

provider "aws" {
  alias               = "dr"
  region              = var.dr_region
  allowed_account_ids = [var.account_id]

  default_tags {
    tags = { project = "nhabe", env = "global", component = "bootstrap", managed-by = "opentofu" }
  }
}

module "bootstrap" {
  source    = "../../modules/account-bootstrap"
  providers = { aws = aws, aws.dr = aws.dr }

  account_name       = var.account_name
  dr_region          = var.dr_region
  github_repo        = var.github_repo
  apply_environment  = var.apply_environment
  apply_workflow_ref = var.apply_workflow_ref
}

output "state_bucket" {
  description = "State bucket name."
  value       = module.bootstrap.state_bucket
}

output "state_key_arn" {
  description = "Paste into live/<account>/account.hcl (state_key_arn)."
  value       = module.bootstrap.state_key_arn
}

output "plan_role_arn" {
  description = "Plan role ARN."
  value       = module.bootstrap.plan_role_arn
}

output "apply_role_arn" {
  description = "Apply role ARN."
  value       = module.bootstrap.apply_role_arn
}

output "boundary_policy_arn" {
  description = "Workload permissions boundary ARN."
  value       = module.bootstrap.boundary_policy_arn
}
