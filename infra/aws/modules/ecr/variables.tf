variable "repositories" {
  description = "ECR repository names, one per service image."
  type        = set(string)
}

variable "kms_key_arn" {
  description = "KMS key for image encryption."
  type        = string
}

variable "replicate_to_region" {
  description = "Region to replicate every repository to (disaster recovery). null disables replication."
  type        = string
  default     = null
}

variable "keep_last_images" {
  description = "Number of images kept per repository by the lifecycle policy."
  type        = number
  default     = 30
  nullable    = false
}
