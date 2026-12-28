# Design Drill: A Low-Latency Order System That Must Not Lose an Order

## Prompt

You are a senior platform engineer at Ledger.

Ledger is building a low-latency order and payment-execution engine (`phoenix-orders` backed by `phoenix-ledger`) that accepts financial orders from customers and institutional partners, validates balances and risk limits, commits orders durably, and routes executions downstream.

Today's prototype writes orders directly to a general-purpose multi-tenant SQL database with synchronous HTTP calls to three downstream services. Under market-open bursts, p99 latency spikes past 2 seconds due to lock contention, and a recent primary-node crash lost 14 seconds of acknowledged orders because replication was asynchronous.

Design Ledger's low-latency, zero-data-loss order system (`phoenix-orders`, with `wren-proxy` at the edge and crash-safe durable storage) that keeps tail latency low under heavy bursts while guaranteeing that no acknowledged order is ever lost or double-executed.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=low-latency-order-system TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
