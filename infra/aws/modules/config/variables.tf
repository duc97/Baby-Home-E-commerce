variable "delivery_bucket_name" {
  description = "Log-archive bucket that receives configuration snapshots (its policy must allow config.amazonaws.com)."
  type        = string
}

variable "include_global_resource_types" {
  description = "Record global resources (IAM). Do this in exactly one Region per account: the primary one."
  type        = bool
  default     = true
  nullable    = false
}

variable "create_service_linked_role" {
  description = "Create AWSServiceRoleForConfig. Set false if it already exists (Config was enabled before)."
  type        = bool
  default     = true
  nullable    = false
}
