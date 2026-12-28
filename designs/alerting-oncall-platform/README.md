# Design Drill: An Alerting and On-Call Platform

## Prompt

You are a senior platform engineer at Ledger.

Ledger's engineering teams operate hundreds of `phoenix-*` services and `wren-*` platform components with 24/7 on-call rotations across multiple timezones.

Today, alert routing depends on a fragile chain of standalone Alertmanager instances, static webhook scripts, and spreadsheets for on-call schedules. During a recent regional database outage, a single cascading failure generated 14,000 duplicate pages in 10 minutes, rate-limiting Ledger's SMS provider and burying the one critical `phoenix-payments` page until customers called support.

Design Ledger's alerting, deduplication, routing, and on-call paging platform so urgent pages reach the right engineer reliably in seconds while noisy alert storms are grouped, suppressed, and kept actionable.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=alerting-oncall-platform TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
