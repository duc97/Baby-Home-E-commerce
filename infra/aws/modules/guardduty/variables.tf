variable "features" {
  description = "GuardDuty protection plans to enable."
  type        = set(string)
  default     = ["EKS_AUDIT_LOGS", "S3_DATA_EVENTS", "RDS_LOGIN_EVENTS", "EBS_MALWARE_PROTECTION"]
  nullable    = false
}
