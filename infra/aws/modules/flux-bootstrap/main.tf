resource "helm_release" "flux" {
  name             = "flux2"
  namespace        = "flux-system"
  create_namespace = true
  repository       = "https://fluxcd-community.github.io/helm-charts"
  chart            = "flux2"
  version          = var.flux_chart_version
  wait             = true
  timeout          = 600
}

resource "helm_release" "sync" {
  name       = "flux2-sync"
  namespace  = "flux-system"
  repository = "https://fluxcd-community.github.io/helm-charts"
  chart      = "flux2-sync"
  version    = var.flux_sync_chart_version

  values = [yamlencode({
    gitRepository = {
      spec = {
        url       = var.git_url
        ref       = { branch = var.git_branch }
        interval  = "1m"
        secretRef = { name = var.git_credentials_secret_name }
      }
    }
    kustomization = {
      spec = {
        path     = var.git_path
        prune    = true
        interval = "10m"
      }
    }
  })]

  depends_on = [helm_release.flux]
}

resource "kubernetes_config_map_v1" "aws_outputs" {
  metadata {
    name      = "aws-outputs"
    namespace = "flux-system"
  }

  data = var.aws_outputs

  depends_on = [helm_release.flux]
}
