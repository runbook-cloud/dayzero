# Design Drill: A Metrics Platform for Many Regions

## Prompt

You are a senior platform engineer at Ledger.

Ledger runs `phoenix-*` customer-facing services (`phoenix-api`, `phoenix-checkout`, `phoenix-payments`, `phoenix-ledger`, `phoenix-notify`) and `wren-*` platform tooling across hundreds of Kubernetes clusters in multiple geographic regions.

Today, each cluster runs an isolated Prometheus server with local disk retention. Engineers cannot run global PromQL queries across regions, burn-rate alerts fail silently when a cluster's local Prometheus crashes, and high-cardinality label explosions from a single product deployment regularly OOM-kill shared monitoring pods.

Design Ledger's multi-region metrics and alerting platform that ingests metrics from all clusters, supports fast global and regional PromQL queries, evaluates SLO burn-rate alerts reliably, and retains long-term historical data.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=multi-region-metrics TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
