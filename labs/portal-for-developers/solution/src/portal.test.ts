import assert from "node:assert/strict";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { loadAppConfig, loadCatalog, validateEntity } from "./catalog.ts";
import { buildReadinessSummary } from "./plugin.ts";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const baseDir = path.resolve(__dirname, "..");

test("loads layered app-config and all Ledger catalog entities with relations", () => {
  const cfg = loadAppConfig(baseDir);
  assert.equal(cfg.app.title, "Ledger Developer Portal");
  assert.equal(cfg.organization.name, "Ledger");

  const entities = loadCatalog(baseDir, cfg);
  const kinds = new Set(entities.map((e) => e.kind));
  for (const required of ["Domain", "System", "Component", "API", "Resource", "Group", "User", "Template"]) {
    assert.ok(kinds.has(required), `missing kind ${required}`);
  }

  const checkout = entities.find((e) => e.kind === "Component" && e.metadata.name === "phoenix-checkout");
  assert.ok(checkout, "phoenix-checkout component missing");
  assert.ok(
    checkout.relations?.some((r) => r.type === "providesApi" && r.targetRef === "api:default/phoenix-checkout-api"),
    "missing providesApi relation",
  );
  assert.ok(
    checkout.relations?.some((r) => r.type === "dependsOn" && r.targetRef === "resource:default/phoenix-ledger-db"),
    "missing dependsOn relation",
  );
});

test("wren-readiness plugin marks phoenix-checkout ready", () => {
  const cfg = loadAppConfig(baseDir);
  const entities = loadCatalog(baseDir, cfg);
  const summary = buildReadinessSummary(entities);
  assert.equal(summary.plugin, "wren-readiness");
  assert.equal(summary.totalComponents, 1);
  assert.equal(summary.readyCount, 1);
});

test("validateEntity rejects malformed Component without owner", () => {
  const res = validateEntity({
    apiVersion: "backstage.io/v1alpha1",
    kind: "Component",
    metadata: { name: "broken-svc" },
    spec: { type: "service", lifecycle: "production" },
  });
  assert.equal(res.valid, false);
  assert.ok(res.errors.some((e) => e.includes("spec.owner")));
});
