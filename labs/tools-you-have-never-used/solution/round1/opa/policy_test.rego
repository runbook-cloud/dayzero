package ledger.deploy

test_compliant_pod_allowed if {
  count(deny) == 0 with input as {
    "spec": {
      "containers": [
        {
          "name": "app",
          "image": "docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e",
          "securityContext": {"runAsNonRoot": true},
        },
      ],
    },
  }
}

test_unpinned_image_denied if {
  count(deny) > 0 with input as {
    "spec": {
      "containers": [
        {
          "name": "app",
          "image": "python:3.13-alpine",
          "securityContext": {"runAsNonRoot": true},
        },
      ],
    },
  }
}

test_root_container_denied if {
  count(deny) > 0 with input as {
    "spec": {
      "containers": [
        {
          "name": "app",
          "image": "docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e",
          "securityContext": {"runAsNonRoot": false},
        },
      ],
    },
  }
}
