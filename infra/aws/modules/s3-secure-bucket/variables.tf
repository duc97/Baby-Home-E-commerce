variable "bucket_name" {
  description = "Globally unique bucket name."
  type        = string
}

variable "kms_key_arn" {
  description = "KMS key used for default encryption (SSE-KMS)."
  type        = string
}

variable "protected" {
  description = "Tag the bucket protected=true (read by the conftest policy and by SCPs written against explicit ARNs)."
  type        = bool
  default     = true
  nullable    = false
}

variable "object_lock_mode" {
  description = "Object Lock default mode: GOVERNANCE, COMPLIANCE, or null for no Object Lock. COMPLIANCE cannot be shortened even by root; use GOVERNANCE while learning."
  type        = string
  default     = null

  validation {
    condition     = var.object_lock_mode == null || contains(["GOVERNANCE", "COMPLIANCE"], coalesce(var.object_lock_mode, "x"))
    error_message = "object_lock_mode must be GOVERNANCE, COMPLIANCE or null."
  }
}

variable "object_lock_days" {
  description = "Default retention in days when Object Lock is enabled."
  type        = number
  default     = 30
  nullable    = false
}

variable "noncurrent_expiration_days" {
  description = "Expire noncurrent object versions after this many days (null keeps them forever)."
  type        = number
  default     = 90
}

variable "restrict_to_principal_arns" {
  description = "When not empty, deny every principal whose ARN matches none of these patterns (StringLike). Include the break-glass role pattern or you lock yourself out."
  type        = list(string)
  default     = []
  nullable    = false
}

variable "extra_policy_json" {
  description = "Extra bucket policy documents merged into the bucket policy (for example CloudTrail or flow log delivery)."
  type        = list(string)
  default     = []
  nullable    = false
}

variable "replication" {
  description = "Replicate every object to a bucket in another Region (the destination must have versioning on)."
  type = object({
    destination_bucket_arn  = string
    destination_kms_key_arn = string
  })
  default = null
}
