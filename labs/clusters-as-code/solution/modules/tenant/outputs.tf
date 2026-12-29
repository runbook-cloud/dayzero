output "namespace" {
  description = "Provisioned namespace name."
  value       = kubernetes_namespace_v1.tenant.metadata[0].name
}
