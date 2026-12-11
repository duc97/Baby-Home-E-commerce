locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//network"
}

inputs = {
  name                     = "nhabe-${local.env.env}"
  cluster_name             = local.env.cluster_name
  cidr                     = local.env.vpc_cidr
  azs                      = local.env.azs
  private_subnets          = local.env.private_subnets
  data_subnets             = local.env.data_subnets
  public_subnets           = local.env.public_subnets
  nat_per_az               = local.env.nat_per_az
  flow_log_destination_arn = local.env.flow_log_bucket_arn
}
