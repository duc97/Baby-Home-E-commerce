locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//alarms"
}

dependency "kms" {
  config_path = "../kms"
  mock_outputs = {
    key_arns = { for k in ["eks", "ebs", "rds", "backup", "vault", "ecr", "alarms"] : k => "arn:aws:kms:ap-southeast-1:000000000000:key/mrk-mock" }
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

dependency "rds" {
  config_path = "../rds"
  mock_outputs = {
    instance_arn        = "arn:aws:rds:ap-southeast-1:000000000000:db:mock"
    instance_identifier = "mock"
    endpoint            = "mock.rds.amazonaws.com:5432"
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

inputs = {
  name        = "nhabe-${local.env.env}"
  kms_key_arn = dependency.kms.outputs.key_arns["alarms"]
  alarms = {
    rds-cpu-surplus-credits = {
      namespace           = "AWS/RDS"
      metric_name         = "CPUSurplusCreditsCharged"
      dimensions          = { DBInstanceIdentifier = dependency.rds.outputs.instance_identifier }
      threshold           = 0
      evaluation_periods  = 1
      period              = 3600
      comparison_operator = "GreaterThanThreshold"
    }
    rds-cpu = {
      namespace   = "AWS/RDS"
      metric_name = "CPUUtilization"
      dimensions  = { DBInstanceIdentifier = dependency.rds.outputs.instance_identifier }
      threshold   = 80
    }
    rds-free-storage = {
      namespace           = "AWS/RDS"
      metric_name         = "FreeStorageSpace"
      dimensions          = { DBInstanceIdentifier = dependency.rds.outputs.instance_identifier }
      threshold           = 5000000000
      comparison_operator = "LessThanThreshold"
    }
  }
}
