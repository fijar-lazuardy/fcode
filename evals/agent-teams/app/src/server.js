import * as NodeHttp from "node:http";
import { DATABASE_FILE, MAX_NOTE_LENGTH, PORT } from "./config.js";
import { openDatabase } from "./db.js";

async function body(request) {
  let text = "";
  for await (const chunk of request) text += chunk;
  return text;
}

export function makeServer(db) {
  return NodeHttp.createServer(async (request, response) => {
    const send = (status, value) => {
      response.writeHead(status, { "content-type": "application/json" });
      response.end(JSON.stringify(value));
    };
    const url = new URL(request.url, "http://localhost");
    if (url.pathname === "/health") return send(200, { ok: true });
    if (url.pathname === "/notes" && request.method === "GET") return send(200, db.list());
    if (url.pathname === "/notes" && request.method === "POST") {
      const text = await body(request);
      if (text.length === 0 || text.length > MAX_NOTE_LENGTH) return send(400, { error: "length" });
      return send(201, { id: db.add(text) });
    }
    const note = /^\/notes\/(\d+)$/.exec(url.pathname);
    if (note && request.method === "DELETE") {
      return db.remove(Number(note[1])) ? send(200, { ok: true }) : send(404, { error: "missing" });
    }
    return send(404, { error: "missing" });
  });
}

if (import.meta.main) {
  makeServer(openDatabase(DATABASE_FILE)).listen(PORT, () =>
    console.log(`http://localhost:${PORT}`),
  );
}
