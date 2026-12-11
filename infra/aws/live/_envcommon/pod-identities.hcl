locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//pod-identity"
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

# The pod-identity agent add-on must exist before the associations are useful.
dependencies {
  paths = ["../eks-addons"]
}

inputs = {
  cluster_name             = dependency.eks.outputs.cluster_name
  permissions_boundary_arn = local.boundary_arn
  roles = {
    vault = {
      namespace       = "vault"
      service_account = "vault"
      policy_json = jsonencode({
        Version = "2012-10-17"
        Statement = [
          {
            Effect   = "Allow"
            Action   = ["kms:Encrypt", "kms:Decrypt", "kms:DescribeKey"]
            Resource = [dependency.kms.outputs.key_arns["vault"]]
          },
          {
            Effect   = "Allow"
            Action   = ["kms:GenerateDataKey", "kms:Decrypt"]
            Resource = [dependency.kms.outputs.key_arns["backup"]]
          },
          {
            Effect   = "Allow"
            Action   = ["s3:PutObject", "s3:GetObject"]
            Resource = ["${dependency.s3_backups.outputs.bucket_arn}/vault-snapshots/*"]
          },
          {
            Effect    = "Allow"
            Action    = ["s3:ListBucket"]
            Resource  = [dependency.s3_backups.outputs.bucket_arn]
            Condition = { StringLike = { "s3:prefix" = ["vault-snapshots/*"] } }
          },
        ]
      })
    }
  }
}
