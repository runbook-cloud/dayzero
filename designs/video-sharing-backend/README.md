# Design Drill: A Video-Sharing Backend

## Prompt

You are a senior platform engineer at Ledger.

Ledger is launching an internal and partner-facing video platform (`phoenix-media`) for merchant onboarding walkthroughs, financial product demos, engineering talks, and compliance training videos.

Today, teams upload raw `.mp4` files directly into a single object-storage bucket and serve them through an uncached origin proxy. Large uploads time out on slow networks, viewers on mobile connections stall waiting for 4K files to buffer, and a single viral company-wide or partner announcement saturates origin egress.

Design Ledger's video upload, transcoding, storage, and playback backend (`phoenix-media`, supported by `wren-proxy` and `wren-jobs`) so creators can upload large videos reliably and viewers worldwide get smooth adaptive playback.

## How This Drill Works

- You have **45 minutes** in total. A requirement change arrives at **minute 20**.
- Important numbers, constraints, and policies are missing from this brief on purpose. Treat the drill like a real interview and ask clarifying questions before locking in your design.
- In a second terminal, ask the interviewer about any topic with:

```sh
make design-ask NAME=video-sharing-backend TOPIC="<topic>"
```

- If the interviewer notes have no specific fact for a topic you ask about, state a reasonable assumption out loud and keep moving.
- Talk through your requirements, back-of-the-envelope numbers, architecture, failure modes, and trade-offs as you go.
