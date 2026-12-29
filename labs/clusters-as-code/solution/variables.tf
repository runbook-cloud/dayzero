variable "kubeconfig_path" {
  type        = string
  description = "Path to the isolated lab kubeconfig (must never point to the user default kubeconfig)."

  validation {
    condition     = length(trimspace(var.kubeconfig_path)) > 0 && !endswith(var.kubeconfig_path, "/.kube/config")
    error_message = "kubeconfig_path must be non-empty and must not point to the user default kubeconfig."
  }
}

variable "app_image" {
  type        = string
  description = "Pinned multi-arch container image for tenant workloads."
  default     = "docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"
}

variable "tenants" {
  type = map(object({
    cpu_limit    = string
    memory_limit = string
    pod_limit    = number
    replicas     = number
  }))
  description = "Map of Ledger tenant configurations."
  default = {
    "team-payments" = {
      cpu_limit    = "2"
      memory_limit = "1Gi"
      pod_limit    = 10
      replicas     = 1
    }
    "team-risk" = {
      cpu_limit    = "2"
      memory_limit = "1Gi"
      pod_limit    = 10
      replicas     = 1
    }
  }

  validation {
    condition     = alltrue([for t in values(var.tenants) : t.replicas >= 1 && t.pod_limit >= t.replicas])
    error_message = "Every tenant must have replicas >= 1 and pod_limit >= replicas."
  }
}
