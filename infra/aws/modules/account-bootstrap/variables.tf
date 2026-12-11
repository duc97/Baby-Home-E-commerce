variable "account_name" {
  description = "Short account name used in resource names (management, log-archive, prod, nonprod)."
  type        = string
}

variable "primary_region" {
  description = "Region of the state bucket and keys."
  type        = string
  default     = "ap-southeast-1"
  nullable    = false
}

variable "dr_region" {
  description = "Region that receives the replicated state bucket and the replica key."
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

variable "break_glass_principal_patterns" {
  description = "ARN patterns of people allowed to reach the state bucket besides the CI roles (Identity Center permission set role)."
  type        = list(string)
  default     = ["arn:aws:iam::*:role/aws-reserved/sso.amazonaws.com/*/AWSReservedSSO_InfraAdmin_*"]
  nullable    = false
}

variable "denied_read_bucket_arns" {
  description = "Buckets the plan role must not read objects from."
  type        = list(string)
  default     = []
  nullable    = false
}
