import test from "node:test";
import assert from "node:assert/strict";
import { createHash, randomBytes } from "node:crypto";
import { DatabaseSync } from "node:sqlite";
import { readFileSync, readdirSync } from "node:fs";
import worker from "../src/index.ts";

test("activation, reservation, duplicate, refund, limits and logout", async (t) => {
  const db = new DatabaseSync(":memory:");
  for (const file of readdirSync("migrations").sort())
    db.exec(readFileSync("migrations/" + file, "utf8"));
  const token = "vc_" + randomBytes(32).toString("hex");
  const hash = createHash("sha256").update(token).digest("hex");
  db.prepare(
    "INSERT INTO users(id,token_hash,expires,seconds_left,answers_left) VALUES('test',?,unixepoch()+3600,1,1)",
  ).run(hash);
  const env = {
    AITUNNEL_LLM_API_KEY: "llm",
    AITUNNEL_STT_API_KEY: "stt",
    LOGIN: { limit: () => ({ success: true }) },
    DB: {
      prepare(sql) {
        const stmt = db.prepare(sql);
        return {
          bind(...args) {
            return {
              first: () => stmt.get(...args),
              run: () => ({ meta: stmt.run(...args) }),
            };
          },
        };
      },
    },
  };
  const call = (path, id = "a", device = "b", body) =>
    worker.fetch(
      new Request("https://test/v1/" + path, {
        method: "POST",
        headers: {
          authorization: "Bearer " + token,
          "X-Device-ID": device.repeat(64),
          "Idempotency-Key": id.repeat(32),
          "content-length": String(body?.length || 0),
        },
        body,
      }),
      env,
    );
  const payload = JSON.stringify({
    model: "override",
    messages: [
      { role: "system", content: "test" },
      { role: "user", content: "test" },
    ],
  });
  assert.equal((await call("me")).status, 403);
  assert.equal((await call("activate")).status, 200);
  assert.equal((await call("activate", "a", "c")).status, 403);
  assert.equal((await call("transcribe", "a", "b", "bad")).status, 400);
  const mock = t.mock.method(
    globalThis,
    "fetch",
    async () => new Response(null, { status: 500 }),
  );
  assert.equal((await call("answer", "a", "b", payload)).status, 502);
  assert.equal((await (await call("usage")).json()).answers, 1);
  mock.mock.mockImplementation(
    async () =>
      new Response("data: [DONE]", {
        headers: { "content-type": "text/event-stream" },
      }),
  );
  assert.equal((await call("answer", "a", "b", payload)).status, 429);
  const result = await Promise.all(
    ["b", "c"].map((k) => call("answer", k, "b", payload)),
  );
  assert.deepEqual(result.map((r) => r.status).sort(), [200, 429]);
  assert.equal(mock.mock.callCount(), 2);
  const upstream = mock.mock.calls[1].arguments[1];
  assert.equal(upstream.headers.get("authorization"), "Bearer llm");
  assert.equal(JSON.parse(upstream.body).model, "deepseek-v4.1-flash-1214");
  assert.equal((await (await call("me")).json()).answers, 0);
  assert.equal((await call("logout")).status, 200);
  assert.equal((await call("me")).status, 403);
  db.exec("UPDATE users SET active=0");
  assert.equal((await call("activate")).status, 403);
  db.close();
});
