interface Env {
  DB: D1Database;
  AITUNNEL_LLM_API_KEY: string;
  AITUNNEL_STT_API_KEY: string;
  LOGIN: RateLimit;
}
const reply = (status: number, data: unknown = { error: status }) =>
  Response.json(data, { status, headers: { "cache-control": "no-store" } });

async function digest(value: string) {
  const bytes = await crypto.subtle.digest(
    "SHA-256",
    new TextEncoder().encode(value),
  );
  return Array.from(new Uint8Array(bytes), (x) =>
    x.toString(16).padStart(2, "0"),
  ).join("");
}

function validWav(bytes: ArrayBuffer) {
  const n = bytes.byteLength;
  if (n <= 44 || n > 416044 || n % 2) return false;
  const view = new DataView(bytes);
  const u32 = (i: number) => view.getUint32(i, true);
  return (
    u32(0) === 0x46464952 &&
    u32(4) === n - 8 &&
    u32(8) === 0x45564157 &&
    u32(12) === 0x20746d66 &&
    u32(16) === 16 &&
    u32(20) === 65537 &&
    u32(24) === 16000 &&
    u32(28) === 32000 &&
    u32(32) === 1048578 &&
    u32(36) === 0x61746164 &&
    u32(40) === n - 44
  );
}

async function handle(req: Request, env: Env) {
  const path = new URL(req.url).pathname;
  if (path === "/health") return reply(200, { ok: true });
  const audio = path === "/v1/transcribe";
  const activate = path === "/v1/activate";
  if (
    req.method !== "POST" ||
    (!["/v1/me", "/v1/logout", "/v1/usage", "/v1/answer"].includes(path) &&
      !activate &&
      !audio)
  )
    return reply(404);
  const ip = req.headers.get("cf-connecting-ip") || "local";
  if (activate && !(await env.LOGIN.limit({ key: ip })).success)
    return reply(429);
  const token = req.headers
    .get("authorization")
    ?.match(/^Bearer (vc_[a-f0-9]{64})$/)?.[1];
  const device = req.headers.get("x-device-id") || "";
  if (!token || !/^[a-f0-9]{64}$/.test(device)) return reply(401);
  const [hash, dev] = await Promise.all([digest(token), digest(device)]);
  const db = env.DB;
  const valid =
    "token_hash=? AND device=? AND active=1 AND expires>unixepoch()";
  if (activate) {
    await db
      .prepare(
        "UPDATE users SET device=? WHERE token_hash=? AND device IS NULL AND active=1 AND expires>unixepoch()",
      )
      .bind(dev, hash)
      .run();
  }
  if (path === "/v1/logout") {
    await db
      .prepare("UPDATE users SET device=NULL WHERE token_hash=? AND device=?")
      .bind(hash, dev)
      .run();
    return reply(200, {});
  }
  const account = await db
    .prepare(
      "SELECT id,expires,seconds_left AS seconds,answers_left AS answers FROM users WHERE " +
        valid,
    )
    .bind(hash, dev)
    .first<{ id: string }>();
  if (!account) return reply(403);
  if (!audio && path !== "/v1/answer") return reply(200, account);
  const key = req.headers.get("idempotency-key") || "";
  if (!/^[a-f0-9]{32}$/.test(key)) return reply(400);
  const size = Number(req.headers.get("content-length"));
  if (
    !Number.isSafeInteger(size) ||
    size <= 0 ||
    size > (audio ? 420000 : 24000) ||
    req.headers.has("content-encoding")
  )
    return reply(413);
  const apiKey = audio ? env.AITUNNEL_STT_API_KEY : env.AITUNNEL_LLM_API_KEY;
  if (!apiKey) return reply(503);
  const headers = new Headers({ Authorization: "Bearer " + apiKey });
  let body: FormData | string;
  let seconds = 0;
  if (audio) {
    const file = (await req.formData().catch(() => null))?.get("file");
    if (
      !file ||
      typeof file === "string" ||
      !validWav(await file.arrayBuffer())
    )
      return reply(400);
    seconds = Math.ceil((file.size - 44) / 32000);
    body = new FormData();
    body.set("file", file, "phrase.wav");
    body.set("model", "nova-3");
    body.set("language", "ru");
  } else {
    const m = (
      await req
        .json<{ messages?: { role: string; content: string }[] }>()
        .catch(() => null)
    )?.messages;
    if (
      !Array.isArray(m) ||
      m.length !== 2 ||
      m[0]?.role !== "system" ||
      m[1]?.role !== "user" ||
      !m.every((x) => typeof x.content === "string" && x.content.trim())
    )
      return reply(400);
    headers.set("content-type", "application/json");
    body = JSON.stringify({
      model: "deepseek-v4.1-flash-1214",
      stream: true,
      max_tokens: 500,
      messages: m.map(({ role, content }) => ({ role, content })),
    });
  }
  // The trigger and this conditional insert execute as one SQLite statement.
  const answers = audio ? 0 : 1;
  const charged = await db
    .prepare(
      `INSERT INTO requests(user_id,request_id,seconds,answers)
 SELECT id,?,?,? FROM users WHERE ${valid} AND seconds_left>=? AND answers_left>=?
 AND NOT EXISTS(SELECT 1 FROM daily WHERE day=date('now') AND (seconds+?>3600 OR answers+?>100))
 AND (SELECT count(*) FROM requests WHERE user_id=? AND stamp>unixepoch()-60 AND answers=?)<?
 ON CONFLICT(user_id,request_id) DO NOTHING`,
    )
    .bind(
      key,
      seconds,
      answers,
      hash,
      dev,
      seconds,
      answers,
      seconds,
      answers,
      account.id,
      answers,
      audio ? 90 : 10,
    )
    .run();
  if (!charged.meta.changes) return reply(429);
  const url =
    "https://api.aitunnel.ru/v1/" +
    (audio ? "audio/transcriptions" : "chat/completions");
  try {
    const res = await fetch(url, {
      headers,
      method: "POST",
      body,
      redirect: "manual",
      signal: AbortSignal.timeout(55000),
    });
    if (!res.ok) throw Error();
    if (audio) {
      const data = await res.json<{ text: string }>();
      if (typeof data.text !== "string") throw Error();
      return reply(200, { text: data.text });
    }
    if (!res.headers.get("content-type")?.includes("text/event-stream"))
      throw Error();
    return new Response(res.body, {
      headers: {
        "content-type": "text/event-stream",
        "cache-control": "no-store",
      },
    });
  } catch {
    await db
      .prepare("UPDATE requests SET failed=1 WHERE user_id=? AND request_id=?")
      .bind(account.id, key)
      .run();
    return reply(502);
  }
}
export default {
  async fetch(req: Request, env: Env) {
    try {
      return await handle(req, env);
    } catch {
      return reply(503);
    }
  },
};
