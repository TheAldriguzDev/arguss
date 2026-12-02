// Copies stdin to stdout line by line, redacting the database URL and its
// password, user and host (read from be/.env), so backend logs can be
// captured safely. Usage: <backend> 2>&1 | node redact_log.mjs > backend.log
import { readFileSync } from "node:fs";
import { createInterface } from "node:readline";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

let secrets = [];
try {
  const text = readFileSync(join(dirname(fileURLToPath(import.meta.url)), "../../../be/.env"), "utf8");
  const line = text.split("\n").find((l) => /^\s*DATABASE_URL\s*=/.test(l)) || "";
  const url = new URL(line.slice(line.indexOf("=") + 1).trim().replace(/^["']|["']$/g, ""));
  secrets = [url.password, decodeURIComponent(url.password), url.username, decodeURIComponent(url.username), url.hostname, url.href]
    .filter((s) => s && s.length >= 4).sort((a, b) => b.length - a.length);
} catch { /* URL patterns are still redacted */ }

const rl = createInterface({ input: process.stdin });
rl.on("line", (line) => {
  let out = line.replace(/postgres(ql)?:\/\/\S+/gi, "<redacted-url>");
  for (const s of secrets) out = out.split(s).join("<redacted>");
  process.stdout.write(out + "\n");
});
