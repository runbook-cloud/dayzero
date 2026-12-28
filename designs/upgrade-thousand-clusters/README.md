# Design Drill: Upgrade 1,000 Kubernetes Clusters Safely

## Prompt

You are a senior platform engineer at Ledger.

Ledger runs roughly a thousand Kubernetes clusters supporting `phoenix-*` customer-facing services (such as `phoenix-api`, `phoenix-checkout`, `phoenix-payments`, and `phoenix-ledger`) alongside internal data and platform workloads.

Today, cluster upgrades depend on ad-hoc scripts and manual coordination across teams. The last Kubernetes minor version upgrade took months to finish, left clusters running several different versions at once, and caused two customer-facing incidents when core add-ons broke under load.

Design the fleet upgrade system (built around `wren-rollout` and supporting platform services) that lets Ledger upgrade Kubernetes versions, node operating systems, and core cluster add-ons across the entire fleet safely, repeatably, and on a regular schedule.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=upgrade-thousand-clusters TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
