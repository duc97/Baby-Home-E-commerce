locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//rds-postgres"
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

dependency "eks" {
  config_path = "../eks-cluster"
  mock_outputs = {
    cluster_name                       = "mock"
    cluster_endpoint                   = "https://mock.eks.amazonaws.com"
    cluster_certificate_authority_data = "bW9jaw=="
    node_security_group_id             = "sg-mock-node"
    cluster_primary_security_group_id  = "sg-mock-primary"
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
  identifier                 = "nhabe-${local.env.env}"
  vpc_id                     = dependency.network.outputs.vpc_id
  subnet_ids                 = dependency.network.outputs.data_subnet_ids
  allowed_security_group_ids = { eks-nodes = dependency.eks.outputs.node_security_group_id }
  kms_key_arn                = dependency.kms.outputs.key_arns["rds"]
  instance_class             = local.env.rds_instance_class
  multi_az                   = local.env.rds_multi_az
  deletion_protection        = local.env.deletion_protection
}
