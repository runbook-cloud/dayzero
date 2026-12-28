# Design Drill: A Rate-Limiting Service

## Prompt

You are a senior platform engineer at Ledger.

Ledger exposes public and partner APIs (`phoenix-api`, `phoenix-checkout`, `phoenix-payments`) and internal service-to-service endpoints behind `wren-proxy`.

Today, rate limiting is scattered across ad-hoc in-memory counters inside individual services and static per-node proxy configs. When a partner retries aggressively across multiple pods, they bypass per-pod limits and saturate downstream databases; when a shared Redis rate-limit prototype went down last quarter, it blocked all legitimate checkout traffic.

Design Ledger's distributed rate-limiting service (integrated with `wren-proxy` and Envoy/mesh gateways) that enforces accurate per-tenant, per-API-key, and per-route limits at low latency across multiple regions without becoming a single point of failure.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=rate-limiting-service TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
