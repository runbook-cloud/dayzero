# Design Drill: A Distributed Scheduler for Timed Jobs

## Prompt

You are a senior platform engineer at Ledger.

Product and platform teams across Ledger run thousands of recurring and one-off timed jobs: financial settlement reconciliation, invoice generation, fee sweeps, customer notifications (`phoenix-notify`), report exports, and `wren-*` operational maintenance tasks.

Today, these jobs are scattered across Linux `cron` daemons on VMs, isolated Kubernetes `CronJob` objects, and custom timer loops inside individual `phoenix-*` services. Teams regularly face silent missed runs when a host restarts, duplicate job executions during failovers, poor visibility into overdue jobs, and sudden traffic spikes at the top of every hour.

Design Ledger's central distributed job scheduler (`wren-jobs`) that accepts recurring cron schedules and one-off delayed jobs from internal teams and executes them reliably across a shared pool of workers.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=distributed-cron-scheduler TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
