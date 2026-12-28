# Design Drill: Disaster Recovery for a Regulated Payment System

## Prompt

You are a senior platform engineer at Ledger.

Ledger's core payment processing and double-entry accounting stack (`phoenix-checkout`, `phoenix-payments`, and `phoenix-ledger`) settles billions of dollars per month under strict financial regulations.

Today, the payment stack runs in a single primary cloud region (`us-east`) with nightly database snapshots copied to a secondary region (`us-west`) and a 40-page manual runbook that has never been executed end-to-end. A recent regulatory audit flagged that Ledger cannot prove its Recovery Point Objective (RPO), Recovery Time Objective (RTO), or split-brain protection in a real regional disaster.

Design Ledger's disaster recovery architecture, failover and failback procedures, data replication strategy, and continuous game-day verification program for this regulated payment system.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=regulated-payment-dr TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
