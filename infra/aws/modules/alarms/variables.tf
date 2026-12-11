variable "name" {
  description = "Topic name prefix."
  type        = string
}

variable "kms_key_arn" {
  description = "KMS key of the SNS topic; its key policy must allow cloudwatch.amazonaws.com (kms-keys service_principals)."
  type        = string
}

variable "email" {
  description = "Optional e-mail subscribed to the topic (the subscription must be confirmed by hand). Telegram is wired through Alertmanager, not here."
  type        = string
  default     = null
}

variable "alarms" {
  description = "CloudWatch alarms keyed by name."
  type = map(object({
    namespace           = string
    metric_name         = string
    dimensions          = map(string)
    threshold           = number
    comparison_operator = optional(string, "GreaterThanThreshold")
    statistic           = optional(string, "Average")
    period              = optional(number, 300)
    evaluation_periods  = optional(number, 3)
  }))
  default  = {}
  nullable = false
}
