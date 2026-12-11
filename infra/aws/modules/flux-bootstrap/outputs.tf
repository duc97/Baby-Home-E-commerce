output "configmap_name" {
  description = "Name of the ConfigMap Flux reads with postBuild.substituteFrom."
  value       = kubernetes_config_map_v1.aws_outputs.metadata[0].name
}
