variable "name" {
  type        = string
  description = "Tenant namespace name."
}

variable "cpu_limit" {
  type        = string
  description = "Namespace ResourceQuota limits.cpu."
}

variable "memory_limit" {
  type        = string
  description = "Namespace ResourceQuota limits.memory."
}

variable "pod_limit" {
  type        = number
  description = "Namespace ResourceQuota maximum pod count."
}

variable "replicas" {
  type        = number
  description = "Deployment replica count for the tenant workload."
}

variable "app_image" {
  type        = string
  description = "Pinned container image for the tenant workload."
}
