import { createHash, randomBytes } from "node:crypto";
import { spawnSync } from "node:child_process";
import { writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const [command, id, days = "30", seconds = "3600", answers = "100", file] =
  process.argv.slice(2);
function execute(sql) {
  const p = spawnSync(
    process.execPath,
    [
      "node_modules/wrangler/bin/wrangler.js",
      "d1",
      "execute",
      "DB",
      "--remote",
      "--command",
      sql,
      "--json",
    ],
    {
      cwd: fileURLToPath(new URL(".", import.meta.url)),
      encoding: "utf8",
      env: { ...process.env, WRANGLER_HIDE_BANNER: "true" },
    },
  );
  if (p.status !== 0)
    throw Error("D1 request failed. Check Wrangler login and user ID.");
  const result = JSON.parse(p.stdout)[0];
  if (!result.success) throw Error("D1 command failed");
  return result;
}
if (command === "list" || command === "stats") {
  console.table(
    execute(
      command === "list"
        ? "SELECT id,active,expires,seconds_left,answers_left,device IS NOT NULL AS bound FROM users"
        : "SELECT * FROM daily ORDER BY day DESC LIMIT 30",
    ).results,
  );
} else {
  if (
    !/^[a-zA-Z0-9_-]{1,48}$/.test(id || "") ||
    ![days, seconds, answers].every((n) => /^[1-9][0-9]{0,6}$/.test(n))
  )
    throw Error("Expected ID, days, seconds, answers");
  if (command === "create") {
    const token = "vc_" + randomBytes(32).toString("hex");
    const hash = createHash("sha256").update(token).digest("hex");
    if (!file?.endsWith(".token"))
      throw Error("Choose a new private .token file");
    writeFileSync(file, token, { flag: "wx", mode: 0o600 });
    execute(
      `INSERT INTO users(id,token_hash,expires,seconds_left,answers_left) VALUES('${id}','${hash}',unixepoch()+86400*${days},${seconds},${answers})`,
    );
  } else {
    const commands = new Map([
      ["block", "active=0"],
      ["reset", "device=NULL"],
      [
        "renew",
        `active=1,expires=max(expires,unixepoch())+86400*${days},seconds_left=seconds_left+${seconds},answers_left=answers_left+${answers}`,
      ],
    ]);
    if (!commands.has(command))
      throw Error("Expected create/list/block/reset/renew/stats");
    const result = execute(
      `UPDATE users SET ${commands.get(command)} WHERE id='${id}'`,
    );
    if (!result.meta.changes) throw Error("Unknown ID");
  }
  console.log("OK", command, id);
}
