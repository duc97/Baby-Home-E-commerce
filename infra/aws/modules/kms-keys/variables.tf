variable "keys" {
  description = "Customer managed keys to create, keyed by a stable short name (for example rds, ebs, vault, tfstate)."
  type = map(object({
    description  = string
    multi_region = optional(bool, true)
    # Service principals that may use the key (for example logs.amazonaws.com, backup.amazonaws.com).
    service_principals = optional(list(string), [])
  }))

  validation {
    condition     = alltrue([for k in keys(var.keys) : can(regex("^[a-z0-9-]+$", k))])
    error_message = "Key names must be lowercase letters, digits and dashes."
  }
}

variable "alias_prefix" {
  description = "Alias prefix; the alias of key K is alias/<prefix>-K."
  type        = string
  default     = "nhabe"
  nullable    = false
}

variable "deletion_window_in_days" {
  description = "Waiting period before a scheduled deletion takes effect (AWS maximum is 30)."
  type        = number
  default     = 30
  nullable    = false
}
