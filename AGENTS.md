# AI Assistant Rules for dayzero

This file defines mandatory rules for AI coding assistants and automated agents working in this repository.

## Workspace and Runtime Isolation

1. Never write into `work/`. That directory belongs to the learner.
2. Never run `make up`, `make check`, or `make down` on a lab the learner is actively working on. Use `make verify LAB=<name>` instead, which runs in an isolated temporary directory with the `dayzero-verify-<name>` prefix.
3. Never read `private/`. That directory is git-ignored and holds personal study and interview notes.
4. Never read or write `~/.kube/config`. All cluster commands, scripts, and tests must use lab-scoped kubeconfig paths under `.state/<lab>/` or `DAYZERO_KUBECONFIG`.

## Spoiler Protection

5. Never show, quote, or summarise anything from `labs/*/solution/`, `designs/*/interviewer.md`, or `people/scoring.md` in chat, plans, walkthroughs, commit messages, pull request descriptions, or any other text outside those files. When verifying a lab, report only whether `make verify` passed.
6. In reviews of a lab, state what the lab asks, never how it is solved.
7. Never complete a stub in `starter/` or `work/` for the learner, even if a test fails. If the learner asks for help, give one hint at a time and wait for their next step.

## Originality and Exam Hygiene

8. Never search for, read, copy, or paraphrase real certification exam questions or exam dumps. Map certification objectives exclusively from the official public curriculum files in `https://github.com/cncf/curriculum`.
9. All lab scenarios, code, manifests, design briefs, and behavioural questions must be original work set in the fictional company Ledger (`phoenix-*` product services and `wren-*` platform tools).

## Style, Portability, and Repository Hygiene

10. Use plain, simple English with zero emoji anywhere in documentation, code comments, scripts, or commit messages.
11. Keep all public documentation focused on open-source engineering practice. Do not include personal notes, employer references, or external private repository links.
12. Do not add AI or tool attribution trailers to git commit messages.
13. Preserve cross-platform portability across `linux/amd64` and Apple Silicon macOS (`arm64` with Colima or Lima):
    - Keep `Makefile` compatible with GNU Make 3.81 (no `.ONESHELL`, no `!=`).
    - Keep host shell scripts compatible with Bash 3.2 (`set -euo pipefail`, `shellcheck -S style` clean, no `| grep -q`, no `mapfile`, no `declare -A`, no `${var,,}`).
    - Pin every container image to a verified multi-arch (`linux/amd64` + `linux/arm64`) manifest-list digest.
14. Never hand-edit `docs/certifications.md`. Update `docs/exams/*.yaml` or `labs/*/lab.yaml`, then run `make certs` and confirm `make certs-check` passes.
