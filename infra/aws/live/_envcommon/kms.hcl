locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//kms-keys"
}

inputs = {
  keys = {
    eks    = { description = "EKS API object envelope encryption" }
    ebs    = { description = "EBS volumes created through the CSI driver" }
    rds    = { description = "RDS storage, Performance Insights and the managed master credential" }
    backup = { description = "AWS Backup vault and the backups bucket", service_principals = ["backup.amazonaws.com"] }
    vault  = { description = "Vault auto-unseal" }
    ecr    = { description = "ECR image encryption" }
    alarms = { description = "SNS alarm topic", service_principals = ["cloudwatch.amazonaws.com"] }
  }
}
