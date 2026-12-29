mock_provider "kubernetes" {}

variables {
  kubeconfig_path = "/tmp/mock-kubeconfig"
}

run "valid_default_tenants" {
  command = plan

  assert {
    condition     = length(module.tenant) == 2
    error_message = "Expected two default tenants (team-payments and team-risk)."
  }

  assert {
    condition     = contains(keys(module.tenant), "team-payments") && contains(keys(module.tenant), "team-risk")
    error_message = "Expected team-payments and team-risk tenant modules."
  }
}

run "rejects_zero_replicas" {
  command = plan

  variables {
    tenants = {
      "team-broken" = {
        cpu_limit    = "1"
        memory_limit = "512Mi"
        pod_limit    = 4
        replicas     = 0
      }
    }
  }

  expect_failures = [
    var.tenants,
  ]
}

run "rejects_user_kubeconfig" {
  command = plan

  variables {
    kubeconfig_path = "/Users/example/.kube/config"
  }

  expect_failures = [
    var.kubeconfig_path,
  ]
}
