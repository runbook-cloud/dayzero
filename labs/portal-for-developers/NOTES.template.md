# Lab 28: Portal for Developers - Notes

## Context

Describe why Ledger needs an Internal Developer Portal (IDP) with a Software Catalog,
Scaffolder templates, and a custom production-readiness plugin.

## Decision

Document the `app-config.yaml` layering, catalog entity model (`Domain`, `System`,
`Component`, `API`, `Resource`, `Group`, `User`, `Template`), and `wren-readiness`
backend plugin design.

## Options rejected

Compare Backstage's plugin-based client-server architecture vs static wikis or
spreadsheets, and automated Git entity discovery vs manual catalog registration.

## Failure modes

Record what happened during the Break It exercises (malformed entity ingestion error
on `/api/catalog/validate-entity`, missing required annotations in readiness checks).

## What I would change at 10x scale

Explain how you would back the Backstage catalog with PostgreSQL, configure GitHub/GitLab
entity provider auto-discovery, and enforce RBAC and SSO in production.
