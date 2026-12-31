import * as NodeAssert from "node:assert/strict";
import * as NodeTest from "node:test";
import { openDatabase } from "../src/db.js";
import { makeServer } from "../src/server.js";

NodeTest.test("adds, lists and deletes a note", async () => {
  const server = makeServer(openDatabase(":memory:")).listen(0);
  const base = `http://localhost:${server.address().port}`;
  const added = await fetch(`${base}/notes`, { method: "POST", body: "milk" });
  NodeAssert.equal(added.status, 201);
  NodeAssert.deepEqual(await (await fetch(`${base}/notes`)).json(), [{ id: 1, text: "milk" }]);
  NodeAssert.equal((await fetch(`${base}/notes/1`, { method: "DELETE" })).status, 200);
  server.close();
});
