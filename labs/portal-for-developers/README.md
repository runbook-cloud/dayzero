# Lab 28: Portal for Developers

## Situation

Ledger's engineering teams currently track service ownership, APIs, databases, and golden-path
templates across scattered wiki pages. Platform engineering has decided to build a
Backstage-compatible Internal Developer Portal (`wren-portal`) in TypeScript with layered
configuration, a validated Software Catalog, a Scaffolder template, and a custom
`wren-readiness` backend plugin, packaged in a multi-stage container image and deployed to
Kubernetes.

## Build

Start the lab environment and copy the starter workspace:

```bash
make up LAB=portal-for-developers
```

Provisioning creates a single-node `kind` cluster with namespace `wren-portal` and a
dynamically allocated loopback port mapped to NodePort `30707` (recorded in
`.state/portal-for-developers/ports.env` as `PORTAL_URL`).

Complete the portal in `work/portal-for-developers/`:
1. **Layered config:** Configure `app-config.yaml` (base settings + `catalog.locations`
   for `org.yaml`, `entities.yaml`, and `template.yaml`) and `app-config.production.yaml`
   (overriding `app.title: Ledger Developer Portal`).
2. **Software Catalog entities (`catalog/`):**
   - `org.yaml`: `Group/platform-eng` and `User/alex-rivera`.
   - `entities.yaml`: `Domain/payments`, `System/phoenix`, `Component/phoenix-checkout`
     (with `backstage.io/kubernetes-id`, `backstage.io/techdocs-ref`, `providesApis`, and
     `dependsOn`), `API/phoenix-checkout-api`, and `Resource/phoenix-ledger-db`.
   - `template.yaml`: Scaffolder `Template/phoenix-service-template` (`scaffolder.backstage.io/v1beta3`).
3. **TypeScript backend, plugin, and tests (`src/`):**
   - `src/catalog.ts`: config layering, multi-doc YAML catalog ingestion, entity schema
     validation, and relation computation (`ownedBy`, `partOf`, `providesApi`, `dependsOn`).
   - `src/plugin.ts`: custom `wren-readiness` backend plugin auditing component annotations.
   - `src/server.ts`: serves `/` (HTML frontend shell), `/healthcheck`,
     `/api/catalog/entities`, `/api/catalog/entities/by-name/:kind/:ns/:name`,
     `POST /api/catalog/validate-entity`, and `/api/wren-readiness/summary`.
   - `src/portal.test.ts`: TypeScript unit tests run during `docker build`.
4. **Multi-stage `Dockerfile`:** Runs `node --test src/portal.test.ts` in the `test` stage
   and produces a lean `runtime` image using pinned `node:24-trixie-slim`.

Build, deploy, and run the acceptance suite:

```bash
make check LAB=portal-for-developers
```

Resource footprint: measured peak `~613 MiB` container memory on the single-node `kind`
cluster running the deployed `wren-portal` Node 24 TypeScript container (`docker stats
--no-stream` on Apple Silicon macOS with Colima).

## Acceptance Criteria

`make check LAB=portal-for-developers` passes when:
1. The portal deploys cleanly to `kind`, `/healthcheck` returns `200` with
   `Ledger Developer Portal`, and `/` renders the frontend HTML shell with the
   `Wren Readiness Plugin` section.
2. `/api/catalog/entities` serves all 8 required Backstage entity kinds (`Domain`,
   `System`, `Component`, `API`, `Resource`, `Group`, `User`, `Template`) with
   `phoenix-checkout`'s annotations and `providesApi`/`dependsOn` relations.
3. `/api/wren-readiness/summary` reports `wren-readiness` with all components ready.
4. `POST /api/catalog/validate-entity` rejects malformed entities (e.g. missing
   `spec.owner`) with HTTP `400` and a clear error message.

## Milestones

1. **Inspect deployed portal pod and health endpoint:**
   ```bash
   KUBECONFIG=.state/portal-for-developers/kubeconfig \
     kubectl -n wren-portal get pods,svc
   PORTAL_URL="$(grep '^PORTAL_URL=' .state/portal-for-developers/ports.env | cut -d= -f2)"
   curl -fsS "${PORTAL_URL}/healthcheck"
   ```
2. **Query the Software Catalog and custom plugin APIs:**
   ```bash
   PORTAL_URL="$(grep '^PORTAL_URL=' .state/portal-for-developers/ports.env | cut -d= -f2)"
   curl -fsS "${PORTAL_URL}/api/wren-readiness/summary"
   ```
3. **Run the acceptance suite:** `make check LAB=portal-for-developers`.

## Break It

### 1. Send a malformed catalog entity to troubleshoot ingestion validation

```bash
PORTAL_URL="$(grep '^PORTAL_URL=' .state/portal-for-developers/ports.env | cut -d= -f2)"
curl -i -s -X POST -H "Content-Type: text/yaml" \
  --data-binary $'apiVersion: backstage.io/v1alpha1\nkind: Component\nmetadata:\n  name: broken-svc\nspec:\n  type: service\n  lifecycle: production\n' \
  "${PORTAL_URL}/api/catalog/validate-entity"
```

Observe the HTTP `400` response naming the missing `spec.owner` field.

### 2. Inspect a single entity's computed relations by entity reference

```bash
PORTAL_URL="$(grep '^PORTAL_URL=' .state/portal-for-developers/ports.env | cut -d= -f2)"
curl -fsS "${PORTAL_URL}/api/catalog/entities/by-name/Component/default/phoenix-checkout"
```

## Explain It

Answer these in `work/portal-for-developers/NOTES.md` before finishing:

1. **Predict-Try-Explain (Layered app-config):** How does Backstage merge
   `app-config.yaml` and `app-config.production.yaml`, and why are secrets injected via
   environment variables rather than committed into `app-config.production.yaml`?
2. **Predict-Try-Explain (Frontend vs backend plugins):** Why does Backstage split plugins
   into frontend packages (React/Material-UI views) and backend packages (HTTP routers,
   catalog processors, auth), and how do they communicate?
3. **Predict-Try-Explain (Manual vs automated catalog ingestion):** What breaks first when
   teams register `catalog-info.yaml` files manually vs using an automated Git entity
   provider?
4. **Predict-Try-Explain (Annotations and relations):** How do annotations like
   `backstage.io/kubernetes-id` and `backstage.io/techdocs-ref` decouple the core
   Software Catalog schema from plugin-specific integrations?

When done, tear down the environment:

```bash
make down LAB=portal-for-developers
```
