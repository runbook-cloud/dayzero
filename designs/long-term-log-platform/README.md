# Design Drill: A Log Platform with Cheap Long-Term Storage

## Prompt

You are a senior platform engineer at Ledger.

Every `phoenix-*` microservice (`phoenix-api`, `phoenix-checkout`, `phoenix-payments`, `phoenix-ledger`, `phoenix-worker`, `phoenix-notify`), Kubernetes node, ingress proxy, and `wren-*` platform tool emits structured JSON logs.

Today, Ledger runs a large full-text Elasticsearch cluster that indexes every field of every log line. Storage and JVM heap costs have tripled over the past year, ingestion regularly backs up during traffic spikes, and compliance requires retaining financial audit logs for years while engineers mostly search the last few hours during incidents.

Design Ledger's log aggregation, search, and long-term archival platform that keeps incident search fast, enforces tenant and compliance rules, and cuts long-term storage cost dramatically.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=long-term-log-platform TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
