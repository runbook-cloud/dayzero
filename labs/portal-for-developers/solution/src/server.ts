import http from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";
import {
  loadAppConfig,
  loadCatalog,
  parseSimpleYaml,
  validateEntity,
} from "./catalog.ts";
import { buildReadinessSummary } from "./plugin.ts";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const baseDir = path.resolve(__dirname, "..");

const config = loadAppConfig(baseDir);
const entities = loadCatalog(baseDir, config);
const readiness = buildReadinessSummary(entities);

function sendJSON(res: http.ServerResponse, status: number, body: unknown): void {
  const payload = JSON.stringify(body);
  res.writeHead(status, {
    "content-type": "application/json",
    "content-length": String(Buffer.byteLength(payload)),
  });
  res.end(payload);
}

function readBody(req: http.IncomingMessage): Promise<string> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = [];
    req.on("data", (c: Buffer) => chunks.push(c));
    req.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")));
    req.on("error", reject);
  });
}

const server = http.createServer(async (req, res) => {
  const url = new URL(req.url || "/", "http://localhost");
  const pathname = url.pathname;

  if (req.method === "GET" && pathname === "/healthcheck") {
    sendJSON(res, 200, { status: "ok", title: config.app.title });
    return;
  }

  if (req.method === "GET" && pathname === "/") {
    const html = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>${config.app.title}</title></head>
<body>
  <h1>${config.app.title}</h1>
  <p>Organization: ${config.organization.name}</p>
  <p>Catalog entities: ${entities.length}</p>
  <section id="wren-readiness-plugin">
    <h2>Wren Readiness Plugin</h2>
    <p>Ready components: ${readiness.readyCount}/${readiness.totalComponents}</p>
  </section>
</body>
</html>`;
    res.writeHead(200, {
      "content-type": "text/html; charset=utf-8",
      "content-length": String(Buffer.byteLength(html)),
    });
    res.end(html);
    return;
  }

  if (req.method === "GET" && pathname === "/api/catalog/entities") {
    sendJSON(res, 200, entities);
    return;
  }

  const byNameMatch = pathname.match(/^\/api\/catalog\/entities\/by-name\/([^/]+)\/([^/]+)\/([^/]+)$/);
  if (req.method === "GET" && byNameMatch) {
    const [, kind, ns, name] = byNameMatch;
    const found = entities.find(
      (e) =>
        e.kind.toLowerCase() === kind.toLowerCase() &&
        (e.metadata.namespace || "default").toLowerCase() === ns.toLowerCase() &&
        e.metadata.name.toLowerCase() === name.toLowerCase(),
    );
    if (!found) {
      sendJSON(res, 404, { error: "entity not found" });
      return;
    }
    sendJSON(res, 200, found);
    return;
  }

  if (req.method === "POST" && pathname === "/api/catalog/validate-entity") {
    const raw = await readBody(req);
    let doc: Record<string, unknown>;
    try {
      doc = raw.trim().startsWith("{") ? (JSON.parse(raw) as Record<string, unknown>) : parseSimpleYaml(raw);
    } catch {
      sendJSON(res, 400, { valid: false, errors: ["invalid payload syntax"] });
      return;
    }
    const result = validateEntity(doc);
    sendJSON(res, result.valid ? 200 : 400, result);
    return;
  }

  if (req.method === "GET" && pathname === "/api/wren-readiness/summary") {
    sendJSON(res, 200, readiness);
    return;
  }

  sendJSON(res, 404, { error: "not found" });
});

const port = config.backend.listen.port;
server.listen(port, "0.0.0.0", () => {
  console.log(`${config.app.title} listening on :${port} (${entities.length} entities)`);
});
