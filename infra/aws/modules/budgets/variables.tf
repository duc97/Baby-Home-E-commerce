variable "monthly_limit_usd" {
  description = "Monthly cost budget for the whole organization."
  type        = number
}

variable "emails" {
  description = "Addresses that receive budget and anomaly alerts."
  type        = list(string)
}
