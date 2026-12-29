import type { CatalogEntity } from "./catalog.ts";

export interface ComponentReadiness {
  name: string;
  owner: string;
  kubernetesId: string;
  techdocsRef: string;
  ready: boolean;
  missing: string[];
}

export interface ReadinessSummary {
  plugin: string;
  totalComponents: number;
  readyCount: number;
  components: ComponentReadiness[];
}

// Custom Backstage-style backend plugin: evaluates production readiness across
// all ingested Component entities using standard Backstage annotations and relations.
export function buildReadinessSummary(entities: CatalogEntity[]): ReadinessSummary {
  const components: ComponentReadiness[] = [];
  for (const e of entities) {
    if (e.kind !== "Component") continue;
    const annotations = e.metadata.annotations || {};
    const k8sId = annotations["backstage.io/kubernetes-id"] || "";
    const techdocs = annotations["backstage.io/techdocs-ref"] || "";
    const owner = typeof e.spec.owner === "string" ? e.spec.owner : "";
    const missing: string[] = [];
    if (!k8sId) missing.push("backstage.io/kubernetes-id");
    if (!techdocs) missing.push("backstage.io/techdocs-ref");
    if (!owner) missing.push("spec.owner");
    components.push({
      name: e.metadata.name,
      owner,
      kubernetesId: k8sId,
      techdocsRef: techdocs,
      ready: missing.length === 0,
      missing,
    });
  }
  const readyCount = components.filter((c) => c.ready).length;
  return {
    plugin: "wren-readiness",
    totalComponents: components.length,
    readyCount,
    components,
  };
}
