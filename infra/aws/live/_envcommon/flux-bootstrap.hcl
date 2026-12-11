locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//flux-bootstrap"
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

dependency "s3_backups" {
  config_path = "../s3-backups"
  mock_outputs = {
    bucket_id  = "mock-bucket"
    bucket_arn = "arn:aws:s3:::mock-bucket"
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

dependency "pod_identities" {
  config_path = "../pod-identities"
  mock_outputs = {
    role_arns = { vault = "arn:aws:iam::000000000000:role/workload/mock-vault" }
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

dependency "ecr" {
  config_path = "../ecr"
  mock_outputs = {
    repository_urls = { "nhabe/gateway" = "000000000000.dkr.ecr.ap-southeast-1.amazonaws.com/nhabe/gateway" }
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

generate "kubernetes_provider" {
  path      = "kubernetes_provider.tf"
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

provider "kubernetes" {
  host                   = "${dependency.eks.outputs.cluster_endpoint}"
  cluster_ca_certificate = base64decode("${dependency.eks.outputs.cluster_certificate_authority_data}")
  exec {
    api_version = "client.authentication.k8s.io/v1beta1"
    command     = "aws"
    args        = ["eks", "get-token", "--cluster-name", "${dependency.eks.outputs.cluster_name}", "--region", "ap-southeast-1"]
  }
}
EOF
}

inputs = {
  git_url                 = local.env.git_url
  flux_chart_version      = local.env.flux_chart_version
  flux_sync_chart_version = local.env.flux_sync_chart_version
  # The only writer of the aws-outputs ConfigMap: Flux substitutes these into manifests (postBuild.substituteFrom).
  aws_outputs = {
    AWS_REGION        = "ap-southeast-1"
    CLUSTER_NAME      = dependency.eks.outputs.cluster_name
    ECR_REGISTRY      = split("/", values(dependency.ecr.outputs.repository_urls)[0])[0]
    KMS_VAULT_KEY_ARN = dependency.kms.outputs.key_arns["vault"]
    BACKUP_BUCKET     = dependency.s3_backups.outputs.bucket_id
    VAULT_ROLE_ARN    = dependency.pod_identities.outputs.role_arns["vault"]
    RDS_ENDPOINT      = dependency.rds.outputs.endpoint
  }
}
