variable "name" {
  description = "Trail name."
  type        = string
  default     = "nhabe-org"
  nullable    = false
}

variable "bucket_name" {
  description = "Log-archive bucket that receives the logs (its policy must allow cloudtrail.amazonaws.com)."
  type        = string
}

variable "kms_key_arn" {
  description = "Key ARN in the log-archive account (its key policy must allow cloudtrail.amazonaws.com)."
  type        = string
}
