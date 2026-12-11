# Everything that differs between environments lives here; the units themselves are identical.
locals {
  env          = "staging"
  cluster_name = "nhabe-staging"

  # Network
  vpc_cidr        = "10.41.0.0/16"
  azs             = ["ap-southeast-1a", "ap-southeast-1b", "ap-southeast-1c"]
  private_subnets = ["10.41.0.0/19", "10.41.32.0/19", "10.41.64.0/19"]
  data_subnets    = ["10.41.224.0/24", "10.41.225.0/24", "10.41.226.0/24"]
  public_subnets  = ["10.41.240.0/24", "10.41.241.0/24", "10.41.242.0/24"]
  nat_per_az      = false
  # S3 bucket ARN in log-archive for VPC Flow Logs; null until the log-archive buckets exist.
  flow_log_bucket_arn = null

  # EKS (verify the version is still in standard support before the first apply)
  kubernetes_version   = "1.34"
  upgrade_support_type = "STANDARD"
  node_instance_types  = ["m7i.xlarge"]
  node_desired         = 1
  node_min             = 1
  node_max             = 2
  cilium_version       = "1.18.0"
  # Add-on versions: take them from `aws eks describe-addon-versions`, then pin here.
  addon_versions = {}
  # Flux chart versions: pin after reading the fluxcd-community chart index.
  flux_chart_version      = "2.16.0"
  flux_sync_chart_version = "1.12.0"
  git_url                 = "https://github.com/REPLACE_ORG/REPLACE_REPO.git"
  # People who can use kubectl. The tf-apply role is added automatically (the Helm and Flux units need it).
  eks_admin_access_entries = {
    infra-admin = {
      principal_arn = "arn:aws:iam::444444444444:role/AWSReservedSSO_InfraAdmin_REPLACE" # the role without the aws-reserved path
    }
  }

  # Data
  rds_instance_class  = "db.t4g.medium"
  rds_multi_az        = false
  deletion_protection = false

  # Disaster recovery Region for replicas; null in an environment without DR.
  dr_region = null

  # One repository per service image.
  ecr_repositories = [
    "nhabe/gateway", "nhabe/catalog", "nhabe/user", "nhabe/cart", "nhabe/order",
    "nhabe/payment", "nhabe/content", "nhabe/notification", "nhabe/tracking",
  ]

  tailscale_auth_key_parameter = "/nhabe/staging/tailscale-auth-key" # SecureString created by the operator, never by IaC
}
