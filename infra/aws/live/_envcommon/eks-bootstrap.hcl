locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//eks-bootstrap"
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

# Cilium is installed before any node exists, with the cluster's private endpoint (reached through Tailscale in CI).
generate "helm_provider" {
  path      = "helm_provider.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<EOF
provider "helm" {
  kubernetes = {
    host                   = "${dependency.eks.outputs.cluster_endpoint}"
    cluster_ca_certificate = base64decode("${dependency.eks.outputs.cluster_certificate_authority_data}")
    exec = {
      api_version = "client.authentication.k8s.io/v1beta1"
      command     = "aws"
      args        = ["eks", "get-token", "--cluster-name", "${dependency.eks.outputs.cluster_name}", "--region", "ap-southeast-1"]
    }
  }
}
EOF
}

inputs = {
  cluster_name             = dependency.eks.outputs.cluster_name
  cluster_endpoint         = dependency.eks.outputs.cluster_endpoint
  cilium_version           = local.env.cilium_version
  permissions_boundary_arn = local.boundary_arn
}
