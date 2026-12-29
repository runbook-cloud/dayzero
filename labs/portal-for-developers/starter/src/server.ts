import http from "node:http";

const server = http.createServer((req, res) => {
  if (req.url === "/healthcheck") {
    res.writeHead(200, { "content-type": "application/json" });
    res.end(JSON.stringify({ status: "ok" }));
    return;
  }
  res.writeHead(501, { "content-type": "application/json" });
  res.end(JSON.stringify({ error: "not implemented" }));
});

server.listen(7007, "0.0.0.0");
