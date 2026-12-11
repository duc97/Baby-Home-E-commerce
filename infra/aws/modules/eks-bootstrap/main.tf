# cilium-operator manages ENIs and IPs, so it needs its identity BEFORE the first node comes up.
data "aws_iam_policy_document" "trust" {
  statement {
    actions = ["sts:AssumeRole", "sts:TagSession"]
    principals {
      type        = "Service"
      identifiers = ["pods.eks.amazonaws.com"]
    }
  }
}

data "aws_iam_policy_document" "operator" {
  statement {
    actions = [
      "ec2:DescribeInstances", "ec2:DescribeInstanceTypes", "ec2:DescribeSubnets", "ec2:DescribeVpcs",
      "ec2:DescribeSecurityGroups", "ec2:DescribeNetworkInterfaces", "ec2:DescribeTags", "ec2:DescribeVpcPeeringConnections",
      "ec2:CreateNetworkInterface", "ec2:AttachNetworkInterface", "ec2:DeleteNetworkInterface",
      "ec2:ModifyNetworkInterfaceAttribute", "ec2:AssignPrivateIpAddresses", "ec2:UnassignPrivateIpAddresses",
      "ec2:CreateTags",
    ]
    resources = ["*"]
  }
}

resource "aws_iam_role" "operator" {
  name                 = "${var.cluster_name}-cilium-operator"
  path                 = "/workload/"
  assume_role_policy   = data.aws_iam_policy_document.trust.json
  permissions_boundary = var.permissions_boundary_arn
}

resource "aws_iam_role_policy" "operator" {
  name   = "eni"
  role   = aws_iam_role.operator.id
  policy = data.aws_iam_policy_document.operator.json
}

resource "aws_eks_pod_identity_association" "operator" {
  cluster_name    = var.cluster_name
  namespace       = "kube-system"
  service_account = "cilium-operator"
  role_arn        = aws_iam_role.operator.arn
}

resource "helm_release" "cilium" {
  name       = "cilium"
  namespace  = "kube-system"
  repository = "https://helm.cilium.io"
  chart      = "cilium"
  version    = var.cilium_version

  # Nodes do not exist yet, so the operator stays Pending: waiting would hang the apply.
  wait    = false
  atomic  = false
  timeout = 300

  values = [yamlencode({
    eni                        = { enabled = true }
    ipam                       = { mode = "eni" }
    routingMode                = "native"
    egressMasqueradeInterfaces = "ens+"
    kubeProxyReplacement       = true
    k8sServiceHost             = trimprefix(var.cluster_endpoint, "https://")
    k8sServicePort             = 443
    operator                   = { replicas = 2 }
  })]

  depends_on = [aws_eks_pod_identity_association.operator]
}
