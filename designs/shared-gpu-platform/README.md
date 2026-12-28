# Design Drill: A Shared GPU Platform for Training and Serving Models

## Prompt

You are a senior platform engineer at Ledger.

Ledger's fraud detection, risk scoring, document extraction, and internal developer-assistant teams all need GPUs. Today, each team owns a separate static pool of GPU nodes: inference teams keep GPUs idle at 15% utilization overnight for peak headroom, while training teams wait days in manual Slack queues for multi-GPU runs and lose hours of progress whenever a GPU node hits an XID hardware error.

Design Ledger's shared Kubernetes-based GPU platform that runs both latency-sensitive model serving (`phoenix-*` ML services) and multi-node distributed training jobs on a shared fleet with fair quotas, preemption, and fast failure recovery.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=shared-gpu-platform TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
