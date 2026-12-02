// Runs psql against the database of be/.env without ever exposing its
// connection string. The URL is parsed here and passed to psql only through
// PG* environment variables (never on the command line); psql's stdout and
// stderr are redacted (password, user, host, database URL) before printing,
// and failures are reported as a sanitized message.
//
// Usage: node demo/safe_psql.mjs [psql arguments...]   (copied from evaluation/final_ui/scripts)
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const ENV = join(dirname(fileURLToPath(import.meta.url)), "../be/.env");

function databaseURL() {
  let text;
  try { text = readFileSync(ENV, "utf8"); } catch { fail("cannot read be/.env"); }
  const line = text.split("\n").find((l) => /^\s*DATABASE_URL\s*=/.test(l));
  if (!line) fail("DATABASE_URL missing in be/.env");
  const raw = line.slice(line.indexOf("=") + 1).trim().replace(/^["']|["']$/g, "");
  try { return new URL(raw); } catch { fail("DATABASE_URL is not a valid URL (value not shown)"); }
}

function fail(message) {
  process.stderr.write(`safe_psql: ${message}\n`);
  process.exit(2);
}

const url = databaseURL();
const secrets = [url.password, decodeURIComponent(url.password), url.username, decodeURIComponent(url.username), url.hostname, url.href]
  .filter((s) => s && s.length >= 4)
  .sort((a, b) => b.length - a.length);
const redact = (text) => {
  let out = text.replace(/postgres(ql)?:\/\/\S+/gi, "<redacted-url>");
  for (const s of secrets) out = out.split(s).join("<redacted>");
  return out;
};

const env = {
  PATH: process.env.PATH, HOME: process.env.HOME, LANG: "C",
  PGHOST: url.hostname, PGPORT: url.port || "5432", PGDATABASE: decodeURIComponent(url.pathname.slice(1)) || "postgres",
  PGUSER: decodeURIComponent(url.username), PGPASSWORD: decodeURIComponent(url.password),
  PGSSLMODE: url.searchParams.get("sslmode") || "require", PGCONNECT_TIMEOUT: "15",
};
const res = spawnSync("psql", ["-X", "-v", "ON_ERROR_STOP=1", ...process.argv.slice(2)], { env, encoding: "utf8", maxBuffer: 256 * 1024 * 1024 });
if (res.error) fail("cannot run psql: " + redact(String(res.error.message)));
process.stdout.write(redact(res.stdout || ""));
if (res.stderr) process.stderr.write(redact(res.stderr));
if (res.status !== 0) fail(`psql exited with status ${res.status} (output above is redacted)`);
