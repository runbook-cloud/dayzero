# Behavioural Story Preparation Template

Prepare 8 to 10 concrete stories from your own career before running timed `make people` drills. Store your personal story bank under `private/stories.md` (git-ignored) so personal or employer details never enter version control.

A strong story can cover 2 to 3 categories depending on which part you emphasize. Aim for coverage across all 8 categories in `people/questions.md`:

- `incident-command`
- `technical-leadership`
- `ownership-and-accountability`
- `ambiguity-and-trade-offs`
- `collaboration-and-conflict`
- `mentoring-and-team-growth`
- `reliability-and-execution`
- `customer-and-business-impact`

## Story Matrix

Map each story to the categories it can answer so you never freeze when a prompt comes up:

| Story ID | Short Title | Categories Covered | Headline Metric |
|---|---|---|---|
| S01 | | | |
| S02 | | | |
| S03 | | | |
| S04 | | | |
| S05 | | | |
| S06 | | | |
| S07 | | | |
| S08 | | | |

## Story Template (CARL / STAR)

Copy this block for each story in `private/stories.md`. Keep each story short enough to speak cleanly in 3 minutes (roughly 350 to 450 words).

```markdown
## S01: <Short Title>

- **Categories:** <2-3 category slugs>
- **Role and scope:** <your title, team size, system scale>
- **30-second summary:** <one-sentence problem, action, and measurable result>

### Context (30 seconds)
- What system or project was involved, and what was at stake?
- What constraint made this hard (deadline, scale, missing data, team tension)?

### Action (90 to 100 seconds)
- What did **I** specifically decide, build, or negotiate? (Write in first person.)
- What options did I reject, and why?
- What pushback or risk did I handle along the way?

### Result (30 seconds)
- What changed in measurable terms (MTTR, p99 latency, error rate, cost, adoption, toil hours)?
- What guardrail, automation, or habit stayed in place after I moved on?

### Learning (20 seconds)
- What would I do differently next time?
- What follow-up question am I most likely to get on this story?
```

## Worked Example (Fictional Ledger Scenario)

This example uses Ledger's fictional `phoenix-payments` service and `wren-rollout` tool to show target length and specificity. Replace it with your own real career stories in `private/stories.md`.

### S00: Halting an unsafe fleet rollout during a payment spike

- **Categories:** `incident-command`, `ownership-and-accountability`, `reliability-and-execution`
- **Role and scope:** Senior SRE on Ledger's platform team; 120 production clusters running `phoenix-payments`.
- **30-second summary:** I halted a global `phoenix-payments` config rollout after canary error budgets burned 4x faster than expected, prevented a multi-region outage, and added automated burn-rate halt gates to `wren-rollout`.

**Context:** During a quarterly settlement window, a config change to `phoenix-payments` was scheduled to roll across all 120 clusters in three waves. Wave 1 (5 percent of clusters) passed readiness probes, but p99 checkout latency climbed from 180 ms to 920 ms and 5xx errors rose from 0.02 percent to 0.4 percent. The release owner wanted to push Wave 2 and tune timeouts live to meet a partner deadline.

**Action:**
1. I pulled the wave error-budget burn rate and showed in the incident channel that Wave 1 would exhaust the monthly SLO in under two hours if expanded.
2. I called a halt on Wave 2, rolled Wave 1 back through `wren-rollout`, and verified p99 latency returned to 190 ms within 4 minutes before starting root-cause analysis.
3. I worked with the payments engineer to trace the regression to a connection-pool limit interaction under settlement burst traffic, then wrote a postmortem action item and PR adding mandatory 5-minute error-budget gate checks between waves in `wren-rollout`.

**Result:** Customer impact stayed confined to 5 percent of clusters for 11 minutes with zero lost payments. Over the next two quarters, the automated wave gate caught two more regressions in Wave 1 before they reached the main fleet.

**Learning:** Readiness probes alone do not prove a rollout is safe under real traffic. Next time I would also require a synthetic burst test in `ledger-staging` before any settlement-window change.
