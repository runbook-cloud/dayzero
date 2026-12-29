package ledger.deploy

deny contains msg if {
  some c in input.spec.containers
  not contains(c.image, "@sha256:")
  msg := sprintf("container %q image %q must be pinned by sha256 digest", [c.name, c.image])
}

deny contains msg if {
  some c in input.spec.containers
  not c.securityContext.runAsNonRoot
  msg := sprintf("container %q must set securityContext.runAsNonRoot=true", [c.name])
}
