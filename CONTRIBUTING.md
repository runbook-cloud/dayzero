# Contributing to dayzero

Thank you for your interest in contributing to `dayzero`. This guide explains the contribution workflow, content standards, and authoring contracts for labs and system design rounds.

## Core Standards

- **Original content only:** All prose, code, manifests, tests, and scenarios must be original work. Do not copy third-party tutorials, labs, or proprietary material.
- **No real exam content:** Never use, paraphrase, or search for real certification exam questions. Certification mappings must be derived solely from the official public curricula at `https://github.com/cncf/curriculum`.
- **No cloud accounts or paid services:** Every lab must run locally on a 16 GB RAM laptop with zero cloud accounts, zero paid APIs, and zero modifications to `~/.kube/config`.
- **Plain English, no emoji:** Write clear, direct engineering English. Do not use emoji anywhere in documentation, scripts, code comments, or commit messages.
- **Shared fictional universe:** Set scenarios inside the fictional company **Ledger**, using `phoenix-*` for product services and `wren-*` for platform tools and CLIs.
- **Apache-2.0 license:** All contributions are licensed under the Apache License, Version 2.0 (see `LICENSE`). Do not add per-file copyright banners to `.go` or `.sh` files.

## Pull Request Workflow and DCO Sign-Off

Outside contributors should submit changes through pull requests:

1. Fork `runbook-cloud/dayzero` and clone your fork.
2. Create a short-lived feature branch from `main` (for example, `git checkout -b lab-write-a-controller`).
3. Keep commits small and single-purpose. Sign off every commit with the Developer Certificate of Origin (DCO) using `git commit -s`, which adds:
   ```text
   Signed-off-by: Your Name <you@example.com>
   ```
   By signing off, you certify that you have the right to submit the contribution under the project license. Do not add AI attribution trailers to commit messages.
4. Run all local checks before opening your pull request:
   ```sh
   make lint
   make test-tools
   make certs-check
   make verify LAB=<lab-name>
   ```
5. Open a pull request against `main` using the pull request template.

## Lab Authoring Contract

Each ready lab lives under `labs/<name>/` (lowercase kebab-case) and must include the following files:

```text
labs/<name>/
|-- README.md          # Six-section learner brief (zero spoilers)
|-- lab.yaml           # Machine-readable metadata and CNCF exam tags
|-- NOTES.template.md  # Learner design note template (five required headings)
|-- env/               # Optional local infra hooks (up.sh, down.sh, optional reset.sh)
|-- starter/           # Copied to work/<name>/ by make start
|-- acceptance/        # Black-box Go test suite (always has acceptance/go.mod)
`-- solution/          # Reference implementation (SPOILER)
```

### 1. `README.md` (Six Required Sections)

Every ready lab brief must use these exact six sections in order, with zero spoilers:

1. **Situation:** Operational context at Ledger (`phoenix-*` / `wren-*`), an honest disclosure of any simulated or approximated components (for example virtual clusters, fake KWOK nodes, or local mock services), and the **measured peak memory** observed during verification.
2. **Build:** Requirements stated purely as observable behaviour (inputs, outputs, CLI flags, HTTP/API contracts, exit codes, and invariants). Never prescribe internal code structure or hint at the solution.
3. **Acceptance criteria:** Numbered list mapped 1-to-1 to named `Test*` functions in `labs/<name>/acceptance/`.
4. **Milestones:** 3 to 5 incremental milestones sized at 60-90 minutes each so a learner can pause between sessions.
5. **Break it:** 2 concrete failure scenarios the learner injects and verifies against their running build.
6. **Explain it:** 5 senior-level oral or written questions (plus 2 Go-specific questions on every Go coding lab). Any lab that carries `exams` tags in `lab.yaml` must also include a **Predict, try, explain** subsection anchored to live cluster or tool behaviour; reference explanations and official documentation links belong only inside `labs/<name>/solution/`.

### 2. `lab.yaml`

Populate all schema fields accurately (`name`, `number`, `title`, `track`, `level`, `hours`, `status`, `language`, `needs`, `test_timeout`, `verify_clean_reprovision`, `ci`, `exams`). If you add or update `exams` tags, run `make certs` and commit the updated `docs/certifications.md`.

### 3. `NOTES.template.md`

Every ready lab's `NOTES.template.md` must include these five headings:

- `## Context`
- `## Decision`
- `## Options rejected`
- `## Failure modes`
- `## What I would change at 10x scale`

### 4. `starter/`, `acceptance/`, and `solution/`

- **Isolated Go modules:** There is no repository-root `go.mod`. Every lab has `acceptance/go.mod`. Go coding labs have standalone `starter/go.mod` and `solution/go.mod` using `module dayzero.local/<name>`. `starter/` must never reference `solution/` or leak solution-only dependencies.
- **Black-box grading:** `acceptance/` tests only observable behaviour against `DAYZERO_WORK_DIR` and `DAYZERO_KUBECONFIG`. Tests must fail immediately if `DAYZERO_KUBECONFIG` is empty (when a cluster is required) or points inside `$HOME/.kube`.
- **Clean verification:** `make verify LAB=<name>` must pass end-to-end:
  - `starter/` compiles cleanly (for Go labs) and **fails** `acceptance/`.
  - `solution/` **passes** `acceptance/` (running `solution/apply.sh` first for infrastructure or platform labs).
  - Teardown leaves zero `kind` clusters, zero Lima VMs, zero `dev.dayzero.managed=true` Docker containers, and `~/.kube/config` untouched.
- **Portability:** Support both `linux/amd64` and Apple Silicon macOS (`arm64` via Colima or Lima). Pin container images to verified multi-arch manifest-list digests in `docs/versions.md`. Keep shell scripts Bash 3.2 compatible, `shellcheck -S style` clean, and free of `| grep -q` pipelines (checked by `make pipes`).

## System Design Authoring Contract

Each system design round lives under `designs/<name>/`:

- `README.md`: Short, realistic opening brief set at Ledger with missing constraints left open on purpose so the candidate asks clarifying questions via `make design-ask`. Must contain **zero** `<!-- dayzero:... -->` markers and zero hints.
- `interviewer.md`: Spoiler file containing exactly three paired HTML comment sections:
  - `<!-- dayzero:facts -->` ... `<!-- /dayzero:facts -->` (8-12 facts, each starting with `### topic: <slug> | aliases: <comma-separated keywords>`)
  - `<!-- dayzero:change -->` ... `<!-- /dayzero:change -->` (one concrete 20-minute requirement change)
  - `<!-- dayzero:scoring -->` ... `<!-- /dayzero:scoring -->` (five scoring areas, senior vs acceptable signals, five hard follow-ups including change control, blast radius, and rollback, and a Prove It link to matching `dayzero` labs)

Verify every design round with `make design NAME=<name>` and `make design-ask NAME=<name> TOPIC="<keyword>"`.

## Review Rules and Spoiler Hygiene

- Reviewers and automated agents must describe **what a lab or design asks**, never how it is solved.
- Never quote, summarise, or paste excerpts from `labs/*/solution/`, `designs/*/interviewer.md`, or `people/scoring.md` in PR comments, issue discussions, or commit messages.
- Verify that no files under `work/`, `.state/`, or `private/` are tracked by git.
- Do not add tools outside `docs/versions.md` without opening an issue or proposal explaining why existing approved tools cannot cover the requirement.
