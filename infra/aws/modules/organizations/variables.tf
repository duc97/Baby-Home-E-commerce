variable "service_access_principals" {
  description = "AWS services allowed to work across the organization. Must list every principal already enabled (aws organizations list-aws-service-access-for-organization) or the import plan switches the missing ones off."
  type        = set(string)
  default = [
    "access-analyzer.amazonaws.com",
    "cloudtrail.amazonaws.com",
    "config.amazonaws.com",
    "guardduty.amazonaws.com",
    "securityhub.amazonaws.com",
    "sso.amazonaws.com",
  ]
  nullable = false
}

variable "ous" {
  description = "Organizational units directly under the root."
  type        = set(string)
  default     = ["security", "workloads"]
  nullable    = false
}

variable "accounts" {
  description = "Member accounts keyed by short name (the management account is not listed). The key is also the account name used elsewhere (log-archive, prod, nonprod)."
  type = map(object({
    email = string
    ou    = string
  }))

  validation {
    condition     = alltrue([for a in var.accounts : can(regex("^[^@ ]+@[^@ ]+$", a.email))])
    error_message = "Every account needs a valid e-mail address."
  }
}
