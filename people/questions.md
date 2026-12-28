# Behavioural and Leadership Question Bank

40 senior SRE and platform engineering behavioural prompts across 8 categories.

Run a timed 3-minute drill from the repository root:

```sh
make people
make people CATEGORY=incident-command
make people ID=Q01
make people CATEGORY=technical-leadership MINUTES=4
```

Prepare 8 to 10 real stories from your own career using `people/story-template.md`. If you have not yet experienced a specific scenario, rehearse with a concrete failure or rollout from your completed Ledger (`phoenix-*` / `wren-*`) labs and state clearly that it is a lab walkthrough.

## Category: Incident Command

### Q01: Leading an outage with incomplete information
Tell me about a time you led a high-severity production incident when the root cause was unclear and telemetry was incomplete. How did you structure the response, assign roles, and decide on your first mitigation step?

### Q02: Postmortem follow-through that prevented a repeat outage
Describe a postmortem where you owned the follow-up actions. What systemic fix did you ship, how did you make sure it did not slip into the backlog, and how did you verify that the failure mode could not recur?

### Q03: Mitigating customer impact before finding root cause
Tell me about an incident where you chose a fast mitigation (such as a rollback, traffic shift, or feature disable) before understanding the exact bug. What trade-offs did you weigh, and how did you preserve enough evidence to diagnose the root cause afterward?

### Q04: Managing stakeholder communication under pressure
Describe a major outage where executives, support teams, or customers were asking for answers faster than engineering had them. What did you communicate, what did you hold back, and how did you keep responders protected from distractions?

### Q05: Calling an escalation or rollback against resistance
Tell me about a time during an incident or release when you pushed to roll back or escalate while others wanted to push forward and fix live. How did you make your case with data, and what was the outcome?

## Category: Technical Leadership

### Q06: Disagree and commit on an architecture decision
Describe a technical decision where you strongly disagreed with the chosen direction, lost the argument, and had to help deliver it anyway. How did you voice your concerns, document the risks, and support the team afterward?

### Q07: Convincing a skeptical team to adopt a platform change
Tell me about a time you drove adoption of a new tool, migration, or workflow across teams that did not initially want the extra work. What objections did you hear, and how did you earn buy-in without relying on a top-down mandate?

### Q08: Pushing back on an unsafe deadline or release
Describe a time you pushed back on a launch date or scope requirement because the operational risk was too high. What concrete evidence and options did you bring to leadership, and how was the disagreement resolved?

### Q09: Simplifying an over-engineered design
Tell me about a system or proposal that was more complex than the problem required. How did you identify what to cut, persuade the authors, and verify that the simpler design still met reliability and scale needs?

### Q10: Driving a cross-team technical standard without formal authority
Describe an engineering standard (such as observability, deployment safety, or security baselines) that you established across multiple teams without managing those teams. How did you make the right path the easiest path?

## Category: Ownership and Accountability

### Q11: Owning a production mistake you caused
Tell me about a production outage, data issue, or bad rollout that you personally caused. How did you detect it, communicate your mistake to the team and stakeholders, and change the system so the same human error could not happen again?

### Q12: Stepping in to fix an unowned problem
Describe a recurring reliability or operational problem that fell between team boundaries and nobody wanted to own. Why did you step in, how did you scope the fix, and how did you establish clear long-term ownership afterward?

### Q13: Missing a commitment and recovering trust
Tell me about a time you missed an important technical milestone or delivery date. When did you realize it was slipping, how did you communicate the miss, and what did you change in your planning or execution afterward?

### Q14: Carrying an unpopular reliability decision
Describe a decision you made to protect system stability (such as freezing releases, enforcing quotas, or deprecating a legacy path) that frustrated partner teams. How did you explain the rationale and handle the pushback?

### Q15: Raising the bar on operational readiness before launch
Tell me about a service or platform launch where you identified critical gaps in runbooks, failure testing, or observability shortly before release. What did you personally build or require before signing off?

## Category: Ambiguity and Trade-Offs

### Q16: Making a high-stakes call with incomplete data
Describe a time you had to make a consequential infrastructure or architecture decision before all the benchmarks or requirements were known. Which assumptions did you treat as reversible versus irreversible, and how did it turn out?

### Q17: Balancing feature velocity against reliability debt
Tell me about a period when product delivery pressure competed directly with paying down operational debt. How did you quantify the reliability risk, negotiate a split of engineering time, and measure whether the balance worked?

### Q18: Cutting scope to hit a hard constraint
Describe a project with a fixed deadline, budget, or capacity limit where you could not build everything requested. How did you decide what to cut, what did you keep non-negotiable, and how did stakeholders react?

### Q19: Reversing a technical decision when new facts emerged
Tell me about a design or tool choice you championed that turned out to be wrong once it hit real traffic or scale. What signals convinced you to change course, and how did you manage the cost of reversing it?

### Q20: Prioritising competing urgent requests
Describe a week or quarter where multiple teams brought urgent, conflicting platform requests at the same time. What framework did you use to rank them, what did you defer or decline, and how did you keep expectations clear?

## Category: Collaboration and Conflict

### Q21: Resolving a conflict between product and platform teams
Tell me about a sustained tension between product engineers and infrastructure or SRE engineers. What were the real incentives on both sides, what did you do personally to bridge the gap, and what changed in how the teams worked together?

### Q22: Giving direct, difficult feedback to a peer
Describe a time you had to give candid technical or behavioural feedback to a colleague whose work or habits were hurting the team. How did you prepare, what did you say, and how did the working relationship evolve afterward?

### Q23: Receiving critical feedback and changing course
Tell me about a piece of tough feedback you received from a manager, peer, or partner team that stung at first. What made you take it seriously, and what concrete behaviour did you change as a result?

### Q24: Unblocking a stalled cross-team dependency
Describe a project that was blocked on another team with different priorities. How did you diagnose why it was stuck, what did you offer or negotiate to unblock it, and how did you prevent a similar bottleneck later?

### Q25: Aligning stakeholders with conflicting goals
Tell me about a technical initiative where two or more leaders wanted mutually incompatible outcomes. How did you surface the hidden constraints, frame the trade-offs, and reach a decision everyone could execute?

## Category: Mentoring and Team Growth

### Q26: Growing a junior or mid-level engineer through a hard project
Describe a time you mentored an engineer through a challenging build, migration, or design review. Where did you step back so they could learn, where did you step in to protect production, and what was the outcome for their growth?

### Q27: Turning a recurring on-call pain point into team capability
Tell me about a noisy, stressful, or tribal-knowledge-heavy part of on-call that you systematically improved. How did you document, automate, or train the team so the whole rotation became safer and calmer?

### Q28: Coaching an engineer after a production incident
Describe a time a teammate felt shaken or defensive after causing or mishandling an incident. How did you support a blameless review while still holding a high engineering bar?

### Q29: Reviewing a design or code change with high leverage
Tell me about a design review or pull request where your feedback prevented a major scaling, security, or operational failure. How did you deliver the critique constructively without taking over the author's ownership?

### Q30: Onboarding a team onto a complex platform system
Describe how you helped a new teammate or an adopting product team become self-sufficient on a complex system (such as Kubernetes networking, observability, or CI/CD). What documentation, guardrails, or pairing worked best?

## Category: Reliability and Execution

### Q31: Eliminating a chronic source of toil or alert fatigue
Tell me about a manual operational task or noisy alert class that was burning team time every week. How did you measure the cost, design the automation or root-cause fix, and verify the reduction in toil?

### Q32: Executing a high-risk migration with zero or minimal downtime
Describe the riskiest live migration you have led (such as a database, cluster, control plane, or traffic-routing migration). How did you structure waves, validation gates, and rollback paths?

### Q33: Catching a silent failure mode before it hit production
Tell me about a subtle reliability, data-integrity, or security flaw that passed normal unit tests and monitoring, but you caught through load testing, chaos testing, or careful review. What prompted you to look there?

### Q34: Introducing SLOs or error budgets to a skeptical team
Describe a time you introduced SLIs, SLOs, or error-budget policies to a team that was used to raw CPU/memory alerts or ad-hoc release decisions. How did you pick meaningful user-facing indicators and make the budget actionable?

### Q35: Delivering a multi-quarter platform project in safe increments
Tell me about a large infrastructure project that could not be delivered in a single release. How did you break it into verifiable milestones so each increment delivered value and kept blast radius small?

## Category: Customer and Business Impact

### Q36: Translating an infrastructure investment into business risk
Describe a time you had to justify a non-obvious reliability, security, or scaling investment to non-technical or business stakeholders. How did you frame cost, risk, and customer impact in terms they cared about?

### Q37: Reducing cloud or compute spend without hurting reliability
Tell me about a significant infrastructure cost reduction you drove. How did you identify waste, prove that reliability and latency headroom remained safe, and prevent costs from creeping back up?

### Q38: Improving developer experience across multiple product teams
Describe a platform improvement you built that measurably sped up how product teams build, test, or ship code. How did you gather real developer pain points and measure adoption and time saved?

### Q39: Handling a customer-facing regression with honesty and speed
Tell me about a time a change you or your team shipped visibly degraded the experience for external or internal customers. How did you balance speed of recovery, transparent communication, and long-term prevention?

### Q40: Saying no to a feature request to protect platform stability
Describe a time you declined a high-visibility request from an internal customer because it would create unsustainable operational burden or weaken isolation. What alternative did you offer, and how did you preserve trust?
