# Design Drill: Global Traffic Routing and an Edge Network

## Prompt

You are a senior platform engineer at Ledger.

Ledger serves global customers across North America, Europe, and Asia-Pacific through `phoenix-api`, `phoenix-checkout`, and `phoenix-payments`.

Today, all external traffic enters through a single cloud load balancer in `us-east` behind a static DNS record. European and Asian customers see high TLS handshake and API latency, volumetric DDoS floods have saturated the origin ingress twice in the past year, and failing over a regional outage requires manual DNS edits that take 20 to 40 minutes to propagate.

Design Ledger's global traffic routing and edge network (built around regional edge PoPs, `wren-proxy`, and multi-region origin pools) to terminate TLS close to users, defend against edge floods, and fail over unhealthy regions automatically.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=global-traffic-edge TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
