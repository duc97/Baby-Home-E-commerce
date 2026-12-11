module "vpc" {
  source  = "terraform-aws-modules/vpc/aws"
  version = "~> 6.0" # pin exactly after the first `terragrunt init` (lock file) once the network is reachable

  name = var.name
  cidr = var.cidr
  azs  = var.azs

  private_subnets  = var.private_subnets
  database_subnets = var.data_subnets
  public_subnets   = var.public_subnets

  enable_nat_gateway     = true
  single_nat_gateway     = !var.nat_per_az
  one_nat_gateway_per_az = var.nat_per_az

  create_database_subnet_group           = false
  create_database_subnet_route_table     = true
  create_database_internet_gateway_route = false
  create_database_nat_gateway_route      = false

  enable_dns_hostnames = true
  enable_dns_support   = true

  # The default security group is emptied so nothing can use it by accident.
  manage_default_security_group  = true
  default_security_group_ingress = []
  default_security_group_egress  = []

  private_subnet_tags = {
    "kubernetes.io/role/internal-elb"           = "1"
    "kubernetes.io/cluster/${var.cluster_name}" = "shared"
    tier                                        = "private"
  }
  database_subnet_tags = { tier = "data" }
  public_subnet_tags   = { tier = "public" }
}

data "aws_region" "current" {}

resource "aws_vpc_endpoint" "s3" {
  vpc_id            = module.vpc.vpc_id
  service_name      = "com.amazonaws.${data.aws_region.current.region}.s3"
  vpc_endpoint_type = "Gateway"
  route_table_ids   = concat(module.vpc.private_route_table_ids, module.vpc.database_route_table_ids)

  tags = { Name = "${var.name}-s3" }
}

resource "aws_flow_log" "this" {
  count = var.flow_log_destination_arn == null ? 0 : 1

  vpc_id               = module.vpc.vpc_id
  traffic_type         = "ALL"
  log_destination_type = "s3"
  log_destination      = var.flow_log_destination_arn
}
