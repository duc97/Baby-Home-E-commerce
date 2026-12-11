variable "source_db_instance_arn" {
  description = "ARN of the DB instance in the primary Region."
  type        = string
}

variable "kms_key_arn" {
  description = "KMS key in the DR Region that encrypts the replicated backups."
  type        = string
}

variable "retention_days" {
  description = "Retention of the replicated automated backups."
  type        = number
  default     = 14
  nullable    = false
}
