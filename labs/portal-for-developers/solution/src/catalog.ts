import fs from "node:fs";
import path from "node:path";

export interface EntityRelation {
  type: string;
  targetRef: string;
}

export interface CatalogEntity {
  apiVersion: string;
  kind: string;
  metadata: {
    name: string;
    namespace?: string;
    title?: string;
    description?: string;
    annotations?: Record<string, string>;
  };
  spec: Record<string, unknown>;
  relations?: EntityRelation[];
}

export interface AppConfig {
  app: { title: string };
  organization: { name: string };
  backend: { listen: { port: number } };
  catalog: { locations: Array<{ type: string; target: string }> };
}

// Minimal indentation-based YAML parser for Backstage config and entity manifests.
export function parseSimpleYaml(text: string): Record<string, unknown> {
  const lines = text
    .split(/\r?\n/)
    .map((raw) => raw.replace(/\s+#.*$/, ""))
    .filter((l) => l.trim() !== "" && !l.trim().startsWith("#"));

  function parseScalar(v: string): unknown {
    const s = v.trim();
    if (s === "[]") return [];
    if (s === "{}") return {};
    if (s === "true") return true;
    if (s === "false") return false;
    if (/^-?\d+$/.test(s)) return Number(s);
    if ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'"))) {
      return s.slice(1, -1);
    }
    return s;
  }

  function indentOf(line: string): number {
    let n = 0;
    while (n < line.length && line[n] === " ") n++;
    return n;
  }

  let idx = 0;

  function parseBlock(minIndent: number): unknown {
    if (idx >= lines.length) return {};
    const first = lines[idx];
    const isSeq = first.trim().startsWith("- ");
    if (isSeq) {
      const arr: unknown[] = [];
      while (idx < lines.length) {
        const line = lines[idx];
        const ind = indentOf(line);
        if (ind < minIndent || !line.trim().startsWith("- ")) break;
        const rest = line.trim().slice(2);
        idx++;
        if (rest === "") {
          arr.push(parseBlock(ind + 2));
        } else if (/:(\s|$)/.test(rest)) {
          const colon = rest.indexOf(":");
          const k = rest.slice(0, colon).trim();
          const v = rest.slice(colon + 1).trim();
          const obj: Record<string, unknown> = {};
          obj[k] = v === "" ? parseBlock(ind + 4) : parseScalar(v);
          while (idx < lines.length && indentOf(lines[idx]) > ind) {
            const subLine = lines[idx];
            const subInd = indentOf(subLine);
            const t = subLine.trim();
            const c = t.indexOf(":");
            if (c === -1) break;
            const sk = t.slice(0, c).trim();
            const sv = t.slice(c + 1).trim();
            idx++;
            obj[sk] = sv === "" ? parseBlock(subInd + 2) : parseScalar(sv);
          }
          arr.push(obj);
        } else {
          arr.push(parseScalar(rest));
        }
      }
      return arr;
    }

    const obj: Record<string, unknown> = {};
    while (idx < lines.length) {
      const line = lines[idx];
      const ind = indentOf(line);
      if (ind < minIndent) break;
      const t = line.trim();
      if (t.startsWith("- ")) break;
      const colon = t.indexOf(":");
      if (colon === -1) {
        idx++;
        continue;
      }
      const k = t.slice(0, colon).trim();
      const v = t.slice(colon + 1).trim();
      idx++;
      if (v === "") {
        if (idx < lines.length && indentOf(lines[idx]) > ind) {
          obj[k] = parseBlock(indentOf(lines[idx]));
        } else {
          obj[k] = {};
        }
      } else {
        obj[k] = parseScalar(v);
      }
    }
    return obj;
  }

  return (parseBlock(0) as Record<string, unknown>) || {};
}

export function parseMultiDocYaml(text: string): Record<string, unknown>[] {
  return text
    .split(/^---\s*$/m)
    .map((chunk) => chunk.trim())
    .filter((chunk) => chunk !== "")
    .map((chunk) => parseSimpleYaml(chunk));
}

export function loadAppConfig(baseDir: string): AppConfig {
  const basePath = path.join(baseDir, "app-config.yaml");
  const prodPath = path.join(baseDir, "app-config.production.yaml");
  const base = parseSimpleYaml(fs.readFileSync(basePath, "utf8"));
  const prod = fs.existsSync(prodPath) ? parseSimpleYaml(fs.readFileSync(prodPath, "utf8")) : {};

  const app = {
    ...((base.app as Record<string, unknown>) || {}),
    ...((prod.app as Record<string, unknown>) || {}),
  };
  const org = {
    ...((base.organization as Record<string, unknown>) || {}),
    ...((prod.organization as Record<string, unknown>) || {}),
  };
  const baseBackend = (base.backend as Record<string, unknown>) || {};
  const prodBackend = (prod.backend as Record<string, unknown>) || {};
  const listen = {
    ...((baseBackend.listen as Record<string, unknown>) || {}),
    ...((prodBackend.listen as Record<string, unknown>) || {}),
  };
  const catalog = (base.catalog as Record<string, unknown>) || {};

  return {
    app: { title: String(app.title || "Backstage") },
    organization: { name: String(org.name || "Ledger") },
    backend: { listen: { port: Number(listen.port || 7007) } },
    catalog: {
      locations: ((catalog.locations as Array<{ type: string; target: string }>) || []),
    },
  };
}

export function validateEntity(doc: Record<string, unknown>): { valid: boolean; errors: string[] } {
  const errors: string[] = [];
  const apiVersion = typeof doc.apiVersion === "string" ? doc.apiVersion : "";
  const kind = typeof doc.kind === "string" ? doc.kind : "";
  const metadata = (doc.metadata as Record<string, unknown>) || {};
  const spec = (doc.spec as Record<string, unknown>) || {};

  if (!apiVersion) errors.push("missing required field: apiVersion");
  if (!kind) errors.push("missing required field: kind");
  if (typeof metadata.name !== "string" || metadata.name.trim() === "") {
    errors.push("missing required field: metadata.name");
  }
  const ownerRequiredKinds = new Set(["Domain", "System", "Component", "API", "Resource", "Template"]);
  if (ownerRequiredKinds.has(kind)) {
    if (typeof spec.owner !== "string" || spec.owner.trim() === "") {
      errors.push(`missing required field: spec.owner for kind ${kind}`);
    }
  }
  if (kind === "Component" || kind === "API") {
    if (typeof spec.type !== "string" || spec.type.trim() === "") {
      errors.push(`missing required field: spec.type for kind ${kind}`);
    }
    if (typeof spec.lifecycle !== "string" || spec.lifecycle.trim() === "") {
      errors.push(`missing required field: spec.lifecycle for kind ${kind}`);
    }
  }
  return { valid: errors.length === 0, errors };
}

function normalizeRef(defaultKind: string, raw: string): string {
  if (raw.includes(":")) return raw.toLowerCase();
  return `${defaultKind.toLowerCase()}:default/${raw.toLowerCase()}`;
}

export function computeRelations(entity: CatalogEntity): EntityRelation[] {
  const rels: EntityRelation[] = [];
  const spec = entity.spec || {};
  if (typeof spec.owner === "string") {
    rels.push({ type: "ownedBy", targetRef: normalizeRef("group", spec.owner) });
  }
  if (typeof spec.system === "string") {
    rels.push({ type: "partOf", targetRef: normalizeRef("system", spec.system) });
  }
  if (typeof spec.domain === "string") {
    rels.push({ type: "partOf", targetRef: normalizeRef("domain", spec.domain) });
  }
  if (Array.isArray(spec.providesApis)) {
    for (const api of spec.providesApis) {
      rels.push({ type: "providesApi", targetRef: normalizeRef("api", String(api)) });
    }
  }
  if (Array.isArray(spec.dependsOn)) {
    for (const dep of spec.dependsOn) {
      rels.push({ type: "dependsOn", targetRef: normalizeRef("component", String(dep)) });
    }
  }
  if (Array.isArray(spec.memberOf)) {
    for (const grp of spec.memberOf) {
      rels.push({ type: "memberOf", targetRef: normalizeRef("group", String(grp)) });
    }
  }
  return rels;
}

export function loadCatalog(baseDir: string, config: AppConfig): CatalogEntity[] {
  const entities: CatalogEntity[] = [];
  for (const loc of config.catalog.locations) {
    if (loc.type !== "file") continue;
    const fullPath = path.resolve(baseDir, loc.target);
    const raw = fs.readFileSync(fullPath, "utf8");
    const docs = parseMultiDocYaml(raw);
    for (const doc of docs) {
      const check = validateEntity(doc);
      if (!check.valid) {
        throw new Error(`invalid catalog entity in ${loc.target}: ${check.errors.join("; ")}`);
      }
      const entity = doc as unknown as CatalogEntity;
      entity.metadata.namespace = entity.metadata.namespace || "default";
      entity.relations = computeRelations(entity);
      entities.push(entity);
    }
  }
  return entities;
}
