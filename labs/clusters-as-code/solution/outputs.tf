output "tenant_namespaces" {
  description = "Provisioned tenant namespace names."
  value       = sort([for k, m in module.tenant : m.namespace])
}

output "quota_summary" {
  description = "Per-tenant ResourceQuota limits."
  value = {
    for k, m in module.tenant : k => {
      cpu    = var.tenants[k].cpu_limit
      memory = var.tenants[k].memory_limit
      pods   = var.tenants[k].pod_limit
    }
  }
}
