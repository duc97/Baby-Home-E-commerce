data "aws_region" "current" {}
data "aws_caller_identity" "current" {}

data "aws_ssm_parameter" "ami" {
  name = "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-arm64"
}

data "aws_iam_policy_document" "trust" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ec2.amazonaws.com"]
    }
  }
}

data "aws_iam_policy_document" "read_key" {
  statement {
    actions   = ["ssm:GetParameter"]
    resources = ["arn:aws:ssm:${data.aws_region.current.region}:${data.aws_caller_identity.current.account_id}:parameter${var.auth_key_parameter_name}"]
  }
  statement {
    actions   = ["kms:Decrypt"]
    resources = [var.kms_key_arn]
  }
}

resource "aws_iam_role" "this" {
  name                 = var.name
  path                 = "/workload/"
  assume_role_policy   = data.aws_iam_policy_document.trust.json
  permissions_boundary = var.permissions_boundary_arn
}

resource "aws_iam_role_policy_attachment" "ssm" {
  role       = aws_iam_role.this.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_role_policy" "read_key" {
  name   = "read-auth-key"
  role   = aws_iam_role.this.id
  policy = data.aws_iam_policy_document.read_key.json
}

resource "aws_iam_instance_profile" "this" {
  name = var.name
  path = "/workload/"
  role = aws_iam_role.this.name
}

# No inbound rules at all: the router dials out to Tailscale and AWS APIs only.
resource "aws_security_group" "this" {
  name_prefix = "${var.name}-"
  vpc_id      = var.vpc_id
  description = "Tailscale subnet router (outbound only)"

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_vpc_security_group_egress_rule" "all" {
  security_group_id = aws_security_group.this.id
  ip_protocol       = "-1"
  cidr_ipv4         = "0.0.0.0/0"
  description       = "Tailscale coordination, DERP, AWS APIs and the VPC"
}

resource "aws_instance" "this" {
  ami                    = data.aws_ssm_parameter.ami.value
  instance_type          = var.instance_type
  subnet_id              = var.subnet_id
  vpc_security_group_ids = [aws_security_group.this.id]
  iam_instance_profile   = aws_iam_instance_profile.this.name
  source_dest_check      = false # a subnet router forwards packets that are not addressed to it

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 1
  }

  root_block_device {
    volume_type = "gp3"
    volume_size = 8
    encrypted   = true
    kms_key_id  = var.kms_key_arn
  }

  user_data = join("\n", [
    "#!/bin/bash",
    "set -euo pipefail",
    "echo 'net.ipv4.ip_forward = 1' > /etc/sysctl.d/99-tailscale.conf",
    "sysctl -p /etc/sysctl.d/99-tailscale.conf",
    "dnf install -y dnf-plugins-core",
    "dnf config-manager --add-repo https://pkgs.tailscale.com/stable/amazon-linux/2023/tailscale.repo",
    "dnf install -y tailscale",
    "systemctl enable --now tailscaled",
    "KEY=$(aws ssm get-parameter --name ${var.auth_key_parameter_name} --with-decryption --query Parameter.Value --output text --region ${data.aws_region.current.region})",
    "tailscale up --authkey=\"$KEY\" --advertise-routes=${var.vpc_cidr} --hostname=${var.name} --advertise-tags=tag:aws-router",
    "",
  ])

  tags = { Name = var.name }

  lifecycle {
    ignore_changes = [ami, user_data] # a newer AMI must not replace the router by itself
  }
}
