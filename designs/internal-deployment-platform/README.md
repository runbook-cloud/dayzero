# Design Drill: An Internal Deployment Platform for Hundreds of Teams

## Prompt

You are a senior platform engineer at Ledger.

Ledger has grown to hundreds of product teams building and operating `phoenix-*` microservices across dozens of regional Kubernetes clusters.

Today, every team maintains its own copy-pasted CI scripts, Terraform modules, Helm charts, and cluster credentials. Onboarding a new service takes two weeks of tickets, insecure container images and misconfigured RBAC routinely slip into production, and teams frequently break each other's deployments or drift out of compliance with audit rules.

Design Ledger's internal deployment platform (combining `wren-portal`, golden-path templates, signed CI/CD pipelines, GitOps delivery, and policy guardrails) so hundreds of teams can create, deploy, and operate services safely on their own.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=internal-deployment-platform TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
