# TODO (Round 1): Write OPA Rego package ledger.deploy denying images without
# @sha256: digest and containers running as root, plus policy_test.rego.
package ledger.deploy

deny contains msg if {
  false
  msg := "TODO"
}
