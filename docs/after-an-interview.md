# After an Interview

Use this three-step routine after every technical or leadership interview while the details are still fresh. Save your notes under `private/interviews/`, which is git-ignored so personal notes never enter version control.

## The Three Steps

1. **Write down every question within one hour.** List each question you were asked, note what you actually answered, and rate your answer from 1 to 5:
   - `1`: Could not answer or went down the wrong path.
   - `2`: Partial answer with major gaps or missed constraints.
   - `3`: Acceptable answer, but lacked senior depth, numbers, or trade-offs.
   - `4`: Solid, clear answer with concrete trade-offs and failure modes.
   - `5`: Crisp, well-paced answer that held up under follow-up pressure.

2. **Map every answer rated below 4 to a concrete practice item.** Pick the closest match across:
   - A `dayzero` lab (hands-on system build or platform workflow)
   - A `dayzero` system design round (`make design NAME=...`)
   - A `runbook-cloud/sevzero` scenario (timed debugging or incident triage)
   - A focused Go drill or `make people` behavioural round

3. **Add missing topics as general engineering items.** If none of the existing labs, design rounds, or scenarios cover a gap you found, open an issue or add a new item phrased as a general engineering topic. Never copy a company's exact interview question or proprietary scenario into a public repository.

## Template (`private/interviews/YYYY-MM-DD.md`)

Copy this template to `private/interviews/YYYY-MM-DD.md` and fill it in right after the session:

```markdown
# Interview Debrief: YYYY-MM-DD

- Round type: (systems coding | architecture design | debugging | platform | leadership)
- Duration: 45m / 60m
- Overall pacing notes:

## Questions and Ratings

| # | General Topic | What Was Asked (Short Summary) | Rating (1-5) | What Was Missing |
|---|---|---|---|---|
| 1 | | | | |
| 2 | | | | |
| 3 | | | | |

## Practice Plan (All Ratings Below 4)

| # | Gap | Target Practice (dayzero lab / design / sevzero / Go drill) | Scheduled Date | Done |
|---|---|---|---|---|
| 1 | | | | [ ] |
| 2 | | | | [ ] |

## New General Topics to Consider Adding

- (Write general engineering topics only; never copy a company's exact prompt into public docs.)
```
