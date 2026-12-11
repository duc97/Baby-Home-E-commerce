locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//tailscale-router"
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

inputs = {
  name                     = "nhabe-${local.env.env}-tailscale"
  vpc_id                   = dependency.network.outputs.vpc_id
  vpc_cidr                 = dependency.network.outputs.vpc_cidr
  subnet_id                = values(dependency.network.outputs.private_subnet_ids)[0]
  auth_key_parameter_name  = local.env.tailscale_auth_key_parameter
  permissions_boundary_arn = local.boundary_arn
  kms_key_arn              = dependency.kms.outputs.key_arns["ebs"]
}
