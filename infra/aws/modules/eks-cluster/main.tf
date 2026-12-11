module "eks" {
  source  = "terraform-aws-modules/eks/aws"
  version = "~> 21.0" # pin exactly after the first `terragrunt init` (lock file) once the network is reachable

  name               = var.name
  kubernetes_version = var.kubernetes_version

  vpc_id                   = var.vpc_id
  subnet_ids               = var.subnet_ids
  control_plane_subnet_ids = var.subnet_ids

  endpoint_public_access  = false
  endpoint_private_access = true

  # Cilium replaces both vpc-cni and kube-proxy. This can only be set when the cluster is created.
  bootstrap_self_managed_addons = false

  upgrade_policy = {
    support_type = var.upgrade_support_type
  }

  authentication_mode                      = "API"
  enable_cluster_creator_admin_permissions = false
  access_entries = {
    for name, e in var.admin_access_entries : name => {
      principal_arn = e.principal_arn
      policy_associations = {
        admin = {
          policy_arn   = e.policy_arn
          access_scope = { type = "cluster" }
        }
      }
    }
  }

  create_kms_key = false
  encryption_config = {
    provider_key_arn = var.kms_key_arn
    resources        = ["secrets"]
  }

  enabled_log_types = ["api", "audit", "authenticator", "controllerManager", "scheduler"]

  # Add-ons that need pods live in the eks-addons unit, after the node groups exist.
  addons = {}

  # No node groups here: they are separate units (blast radius and AZ-by-AZ rollouts).
  create_node_security_group = true
}

resource "aws_vpc_security_group_ingress_rule" "api" {
  for_each = var.api_access_security_group_ids

  security_group_id            = module.eks.cluster_security_group_id
  referenced_security_group_id = each.value
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
  description                  = "Private API access from ${each.key}"
}
