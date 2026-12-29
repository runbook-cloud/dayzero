# Lab 28: Portal for Developers - Explanations

## 1. Backstage client-server architecture and layered app-config

Backstage separates the frontend UI shell (rendered at `/`) from backend plugin HTTP APIs
(`/api/catalog/*`, `/api/wren-readiness/*`) served from a unified Node.js/TypeScript
process on port `7007`. Configuration is layered: `app-config.yaml` provides base
defaults and `catalog.locations`, while `app-config.production.yaml` overrides
environment-specific settings (`app.title: Ledger Developer Portal`).

## 2. Software Catalog entity model, annotations, and relations

Backstage models organizational and software ownership as YAML entities under
`backstage.io/v1alpha1` (`Group`, `User`, `Domain`, `System`, `Component`, `API`,
`Resource`) and `scaffolder.backstage.io/v1beta3` (`Template`). During ingestion, the
catalog validates required schema fields (`apiVersion`, `kind`, `metadata.name`,
`spec.owner`, `spec.type`, `spec.lifecycle`) and computes normalized entity references and
relations (`ownedBy`, `partOf`, `providesApi`, `dependsOn`). Standard annotations
(`backstage.io/kubernetes-id`, `backstage.io/techdocs-ref`) bind entities to runtime
clusters and TechDocs.

## 3. Custom backend plugin and container deployment

The `wren-readiness` backend plugin (`src/plugin.ts`) exposes `/api/wren-readiness/summary`
to audit whether every `Component` carries required ownership and observability
annotations. The multi-stage `Dockerfile` executes the TypeScript test suite in the `test`
stage before producing a lean production image loaded into `kind` and served via
Kubernetes `Deployment` + `Service`.
