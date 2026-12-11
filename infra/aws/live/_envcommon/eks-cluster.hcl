locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//eks-cluster"
}

dependency "network" {
  config_path = "../network"
  mock_outputs = {
    vpc_id             = "vpc-mock"
    vpc_cidr           = "10.0.0.0/16"
    private_subnet_ids = { "ap-southeast-1a" = "subnet-mock-a", "ap-southeast-1b" = "subnet-mock-b", "ap-southeast-1c" = "subnet-mock-c" }
    data_subnet_ids    = ["subnet-mock-d1", "subnet-mock-d2", "subnet-mock-d3"]
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

dependency "kms" {
  config_path = "../kms"
  mock_outputs = {
    key_arns = { for k in ["eks", "ebs", "rds", "backup", "vault", "ecr", "alarms"] : k => "arn:aws:kms:ap-southeast-1:000000000000:key/mrk-mock" }
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

dependency "tailscale" {
  config_path = "../tailscale-router"
  mock_outputs = {
    security_group_id = "sg-mock-ts"
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

inputs = {
  name                 = local.env.cluster_name
  kubernetes_version   = local.env.kubernetes_version
  upgrade_support_type = local.env.upgrade_support_type
  vpc_id               = dependency.network.outputs.vpc_id
  subnet_ids           = values(dependency.network.outputs.private_subnet_ids)
  kms_key_arn          = dependency.kms.outputs.key_arns["eks"]
  admin_access_entries = merge(
    { tf-apply = { principal_arn = "arn:aws:iam::${local.account.account_id}:role/nhabe-tf-apply" } },
    local.env.eks_admin_access_entries,
  )
  api_access_security_group_ids = { tailscale = dependency.tailscale.outputs.security_group_id }
}
