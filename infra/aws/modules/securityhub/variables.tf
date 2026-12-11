variable "standards" {
  description = "Standards to subscribe to, by the path after standards/ in their ARN."
  type        = set(string)
  default     = ["aws-foundational-security-best-practices/v/1.0.0"]
  nullable    = false
}
