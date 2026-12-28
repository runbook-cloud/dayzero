# Design Drill: Safe Configuration and Feature-Flag Delivery

## Prompt

You are a senior platform engineer at Ledger.

Product and platform teams across Ledger use dynamic configuration and feature flags to control checkout flows, payment-gateway routing, fraud-model thresholds, rate limits, and progressive feature launches across `phoenix-*` services and mobile/web clients.

Today, configuration changes go out as unvalidated JSON blobs edited directly in a shared database or Kubernetes ConfigMaps that require full pod restarts. Twice in the past six months, a single mistyped threshold or untested boolean flag propagated globally in two seconds and took down `phoenix-checkout` across all regions simultaneously.

Design Ledger's safe configuration and feature-flag delivery platform (integrating with `wren-rollout` and `phoenix-*` SDKs) so teams can ship config and flag changes rapidly with schema safety, progressive blast-radius control, fast kill-switches, and instant rollback.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=safe-config-feature-flags TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
