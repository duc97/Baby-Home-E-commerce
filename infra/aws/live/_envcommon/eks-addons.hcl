locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//eks-addons"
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

# CoreDNS and the CSI driver need running nodes.
dependencies {
  paths = ["../eks-nodegroups"]
}

inputs = {
  cluster_name             = dependency.eks.outputs.cluster_name
  addon_versions           = local.env.addon_versions
  permissions_boundary_arn = local.boundary_arn
  ebs_kms_key_arn          = dependency.kms.outputs.key_arns["ebs"]
}
