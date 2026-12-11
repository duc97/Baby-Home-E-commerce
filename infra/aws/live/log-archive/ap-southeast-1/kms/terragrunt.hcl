include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../../modules//kms-keys"
}

inputs = {
  keys = {
    logs = {
      description        = "CloudTrail and VPC Flow Logs delivered to the log-archive bucket"
      service_principals = ["cloudtrail.amazonaws.com", "delivery.logs.amazonaws.com", "config.amazonaws.com"]
    }
  }
}
