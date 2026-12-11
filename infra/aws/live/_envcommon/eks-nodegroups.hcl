locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//eks-nodegroup"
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

# Nodes can only join after Cilium is installed (order only, no outputs read).
dependencies {
  paths = ["../eks-bootstrap"]
}

inputs = {
  cluster_name = dependency.eks.outputs.cluster_name
  groups = {
    for az, subnet_id in dependency.network.outputs.private_subnet_ids : az => {
      subnet_id      = subnet_id
      instance_types = local.env.node_instance_types
      desired_size   = local.env.node_desired
      min_size       = local.env.node_min
      max_size       = local.env.node_max
    }
  }
  security_group_ids       = [dependency.eks.outputs.node_security_group_id, dependency.eks.outputs.cluster_primary_security_group_id]
  permissions_boundary_arn = local.boundary_arn
}
