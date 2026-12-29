module "tenant" {
  source   = "./modules/tenant"
  for_each = var.tenants

  name         = each.key
  cpu_limit    = each.value.cpu_limit
  memory_limit = each.value.memory_limit
  pod_limit    = each.value.pod_limit
  replicas     = each.value.replicas
  app_image    = var.app_image
}
