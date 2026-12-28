# Design Drill: Certificate and Secret Rotation Across a Fleet

## Prompt

You are a senior platform engineer at Ledger.

Ledger runs `phoenix-*` microservices, `wren-*` platform tools, databases, and edge proxies across hundreds of Kubernetes clusters and VMs in multiple regions.

Today, TLS certificates expire unexpectedly when manual renewal tickets slip, database passwords and partner API keys live in long-lived static Kubernetes Secrets that have not rotated in 18 months, and last year's emergency rotation after a leaked credential caused a 3-hour `phoenix-payments` outage because old credentials were revoked before all pods picked up the new ones.

Design Ledger's fleet-wide certificate and secret rotation platform (covering internal mTLS workload identity, external TLS certificates, database credentials, and third-party API secrets) so rotation is automatic, zero-downtime, and auditable.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=fleet-cert-secret-rotation TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
