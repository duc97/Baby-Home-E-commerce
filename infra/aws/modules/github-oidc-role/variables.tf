variable "github_repo" {
  description = "GitHub repository allowed to assume the roles, as <org>/<repo>."
  type        = string

  validation {
    condition     = can(regex("^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$", var.github_repo))
    error_message = "github_repo must look like org/repo."
  }
}

variable "create_oidc_provider" {
  description = "Create the GitHub OIDC provider (only one per account; set false if it already exists)."
  type        = bool
  default     = true
  nullable    = false
}

variable "apply_environment" {
  description = "GitHub Environment whose jobs may assume the apply role (its deployment branches are limited to main in GitHub settings)."
  type        = string
}

variable "apply_workflow_ref" {
  description = "job_workflow_ref pattern allowed to assume the apply role, for example <org>/<repo>/.github/workflows/iac-apply.yml@refs/heads/main."
  type        = string
}

variable "state_bucket_arn" {
  description = "ARN of this account's state bucket."
  type        = string
}

variable "state_kms_key_arn" {
  description = "ARN of the KMS key that encrypts state and plans."
  type        = string
}

variable "denied_read_bucket_arns" {
  description = "Buckets whose objects the read-only plan role must never read (backups, logs)."
  type        = list(string)
  default     = []
  nullable    = false
}
