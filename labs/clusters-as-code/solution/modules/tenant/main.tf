resource "kubernetes_namespace_v1" "tenant" {
  metadata {
    name = var.name
    labels = {
      "ledger.io/managed-by" = "opentofu"
      "ledger.io/tenant"     = var.name
    }
  }
}

resource "kubernetes_resource_quota_v1" "quota" {
  metadata {
    name      = "${var.name}-quota"
    namespace = kubernetes_namespace_v1.tenant.metadata[0].name
  }

  spec {
    hard = {
      "limits.cpu"    = var.cpu_limit
      "limits.memory" = var.memory_limit
      "pods"          = tostring(var.pod_limit)
    }
  }
}

resource "kubernetes_limit_range_v1" "limits" {
  metadata {
    name      = "${var.name}-limits"
    namespace = kubernetes_namespace_v1.tenant.metadata[0].name
  }

  spec {
    limit {
      type = "Container"
      default = {
        cpu    = "200m"
        memory = "128Mi"
      }
      default_request = {
        cpu    = "50m"
        memory = "64Mi"
      }
    }
  }
}

resource "kubernetes_network_policy_v1" "isolate" {
  metadata {
    name      = "${var.name}-default-deny-ingress"
    namespace = kubernetes_namespace_v1.tenant.metadata[0].name
  }

  spec {
    pod_selector {}
    policy_types = ["Ingress"]

    ingress {
      from {
        pod_selector {}
      }
    }
  }
}

resource "kubernetes_deployment_v1" "service" {
  metadata {
    name      = "phoenix-${var.name}"
    namespace = kubernetes_namespace_v1.tenant.metadata[0].name
    labels = {
      app                    = "phoenix-${var.name}"
      "ledger.io/managed-by" = "opentofu"
    }
  }

  spec {
    replicas = var.replicas

    selector {
      match_labels = {
        app = "phoenix-${var.name}"
      }
    }

    template {
      metadata {
        labels = {
          app = "phoenix-${var.name}"
        }
      }

      spec {
        container {
          name    = "api"
          image   = var.app_image
          command = ["python3", "-m", "http.server", "8080"]

          port {
            container_port = 8080
          }

          resources {
            requests = {
              cpu    = "50m"
              memory = "64Mi"
            }
            limits = {
              cpu    = "200m"
              memory = "128Mi"
            }
          }

          readiness_probe {
            http_get {
              path = "/"
              port = 8080
            }
            initial_delay_seconds = 2
            period_seconds        = 3
          }
        }
      }
    }
  }

  depends_on = [
    kubernetes_resource_quota_v1.quota,
    kubernetes_limit_range_v1.limits,
  ]
}
