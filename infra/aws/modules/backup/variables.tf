variable "name" {
  description = "Vault name."
  type        = string
}

variable "kms_key_arn" {
  description = "KMS key of the vault."
  type        = string
}

variable "create_plan" {
  description = "Create the daily plan and its selection (primary Region). false makes a destination vault only (DR Region)."
  type        = bool
  default     = true
  nullable    = false
}

variable "destination_vault_arn" {
  description = "Vault that receives a copy of every recovery point (DR). null disables the copy."
  type        = string
  default     = null
}

variable "retention_days" {
  description = "Days a recovery point is kept."
  type        = number
  default     = 35
  nullable    = false
}

variable "lock_min_retention_days" {
  description = "Vault Lock minimum retention. Without changeable_for_days the lock is governance mode (removable with the right permission); switch to compliance in prod after the first drill."
  type        = number
  default     = 7
  nullable    = false
}

variable "permissions_boundary_arn" {
  description = "Permissions boundary of the backup role (only used when create_plan)."
  type        = string
  default     = null
}
