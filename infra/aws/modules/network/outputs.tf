output "vpc_id" {
  description = "VPC ID."
  value       = module.vpc.vpc_id
}

output "vpc_cidr" {
  description = "VPC CIDR."
  value       = module.vpc.vpc_cidr_block
}

output "private_subnet_ids" {
  description = "Private subnet ID by AZ name."
  value       = zipmap(var.azs, module.vpc.private_subnets)
}

output "data_subnet_ids" {
  description = "Data subnet IDs in AZ order."
  value       = module.vpc.database_subnets
}

output "public_subnet_ids" {
  description = "Public subnet ID by AZ name."
  value       = zipmap(var.azs, module.vpc.public_subnets)
}
