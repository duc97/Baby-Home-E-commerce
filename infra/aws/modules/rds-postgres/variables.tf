variable "identifier" {
  description = "DB instance identifier. Changing it replaces the database: the conftest policy blocks such a plan."
  type        = string
}

variable "vpc_id" {
  description = "VPC ID."
  type        = string
}

variable "subnet_ids" {
  description = "Data subnet IDs (one per AZ)."
  type        = list(string)
}

variable "allowed_security_group_ids" {
  description = "Security groups allowed to reach the database on 5432, keyed by a short name (for example eks-nodes)."
  type        = map(string)
}

variable "kms_key_arn" {
  description = "KMS key for storage, Performance Insights and the managed master credential."
  type        = string
}

variable "instance_class" {
  description = "Instance class."
  type        = string
  default     = "db.t4g.medium"
  nullable    = false
}

variable "engine_version" {
  description = "PostgreSQL version (major only lets RDS pick the minor; minor upgrades are automatic)."
  type        = string
  default     = "17"
  nullable    = false
}

variable "allocated_storage_gb" {
  description = "Initial storage in GiB."
  type        = number
  default     = 50
  nullable    = false
}

variable "max_allocated_storage_gb" {
  description = "Storage autoscaling ceiling in GiB."
  type        = number
  default     = 200
  nullable    = false
}

variable "multi_az" {
  description = "Synchronous standby in another AZ."
  type        = bool
  default     = true
  nullable    = false
}

variable "backup_retention_days" {
  description = "Automated backup retention."
  type        = number
  default     = 14
  nullable    = false
}

variable "deletion_protection" {
  description = "Refuse deletion through the API. Keep true in prod."
  type        = bool
  default     = true
  nullable    = false
}
