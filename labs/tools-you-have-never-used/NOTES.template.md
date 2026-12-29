# Lab 30: Tools You Have Never Used - Notes

## Context

Summarize how you approached unfamiliar CNPE tools under timed conditions across
Round 1 (OPA Gatekeeper, standalone OPA Rego, Tekton Pipelines) and Round 2
(Flagger progressive delivery + MetricTemplate + Istio STRICT mTLS).

## Decision

Document the Gatekeeper `ConstraintTemplate`/`Constraint`, OPA Rego rules, Tekton
`Task`/`Pipeline`/`PipelineRun`, and Flagger `Canary`/`MetricTemplate` you authored.

## Options rejected

Compare OPA Gatekeeper vs Kyverno CEL for admission control, Tekton vs Argo Workflows
for Kubernetes-native CI, and Flagger vs Argo Rollouts for canary promotion.

## Failure modes

Record what happened during the Break It exercises (Gatekeeper admission denial,
OPA Rego test failure, Tekton step logs, Flagger canary promotion events).

## What I would change at 10x scale

Explain how you would standardize policy bundles across clusters, isolate Tekton
workspaces/credentials, and gate Flagger promotions on SLO burn-rate metrics.
