# Behavioural Scoring Guide

Use this rubric immediately after finishing your 3-minute answer. Rate yourself honestly from 1 to 5 and log any answer below 4 in `private/interviews/` (see `docs/after-an-interview.md`).

## Rating Scale

- **1 (Miss):** Did not answer the question, gave a generic hypothetical instead of a real story, or lost the thread.
- **2 (Weak):** Heavy on setup or team pronouns ("we"), vague on personal actions, no measurable outcome.
- **3 (Acceptable):** Clear story with a real result, but light on trade-offs, constraints, or what changed permanently.
- **4 (Strong):** Crisp pacing, clear personal ownership ("I"), explicit trade-offs, concrete numbers, and a durable lesson.
- **5 (Senior / Staff bar):** Held up under tough follow-ups, balanced technical and organizational constraints, quantified blast radius or business impact, and changed a system or team habit permanently.

## Five Evaluation Dimensions

### 1. Personal Ownership ("I" vs "We")
- **Weak:** Describes what the team decided and built without clarifying your specific role.
- **Acceptable:** States your role clearly when executing a plan someone else defined.
- **Senior:** Clearly separates your own decisions, code, designs, and influence from the team's work, including mistakes you owned directly.

### 2. Context and Constraints
- **Weak:** Spends over 90 seconds on background or omits why the problem mattered.
- **Acceptable:** Explains the system and problem in under 45 seconds.
- **Senior:** Frames scale, stakes, deadlines, and organizational constraints in 30 seconds so the interviewer immediately understands why the choice was hard.

### 3. Trade-Offs and Judgment
- **Weak:** Presents one obvious path with no alternatives considered.
- **Acceptable:** Mentions one alternative that was rejected.
- **Senior:** Explains two or more real options, why the chosen option fit the blast-radius and reversibility constraints, and what risk remained.

### 4. Measurable Impact
- **Weak:** Ends with "it worked well" or "everyone was happy."
- **Acceptable:** Gives a qualitative outcome and one rough metric.
- **Senior:** Cites concrete before-and-after numbers (latency, MTTR, alert volume, rollout time, cost, adoption) and distinguishes short-term relief from sustained results.

### 5. Reflection and Durability
- **Weak:** Treats the event as a one-off hero effort with no follow-through.
- **Acceptable:** Mentions a lesson learned or a follow-up ticket.
- **Senior:** Explains the guardrail, automation, process, or cultural change that outlived the incident, plus what you would do differently today.

## 3-Minute Pacing Check

- **0:00 - 0:30 (Context):** System, stakes, and the exact problem or tension.
- **0:30 - 2:10 (Actions):** 2 to 3 concrete actions you personally took, including the key trade-off or pushback you navigated.
- **2:10 - 3:00 (Result and Learning):** Hard numbers, systemic change that stuck, and one honest reflection.

## Red Flags to Eliminate

- Hiding behind "we" on key decisions or taking credit for a teammate's work.
- Blaming another team, manager, or product owner without examining your own part.
- Heroics without prevention (fixing an outage at 3 a.m. with no guardrail afterward).
- Burying the lede: taking two minutes of architecture backstory before stating the conflict or failure.
- Dodging mistakes: picking a disguised brag instead of a real failure when asked about a mistake.

## Self-Test Follow-Up Probes

After your 3-minute answer, check whether you can answer these in 30 seconds each:
1. What was the hardest alternative you rejected, and why?
2. Which part of that result would not have happened without you specifically?
3. What broke or almost broke while you were executing your plan?
4. If the same situation happened at 10x scale today, what would you do differently?
