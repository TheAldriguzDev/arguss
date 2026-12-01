// Compares a regression rerun with the original report, row by row: rows are
// matched by key columns, then every compared column must be identical.
// Columns missing from either CSV are skipped (and listed).
// Usage: node compare_regression.mjs <original.csv> <rerun.csv> <keys,...> <columns,...>
import { readFileSync } from "node:fs";

function parse(text) {
  const rows = [];
  let row = [], field = "", quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c === '"' && text[i + 1] === '"') { field += '"'; i++; }
      else if (c === '"') quoted = false;
      else field += c;
    } else if (c === '"') quoted = true;
    else if (c === ",") { row.push(field); field = ""; }
    else if (c === "\n") { row.push(field); rows.push(row); row = []; field = ""; }
    else if (c !== "\r") field += c;
  }
  if (field || row.length) { row.push(field); rows.push(row); }
  const [header, ...data] = rows;
  return data.map((r) => Object.fromEntries(header.map((h, i) => [h, r[i] ?? ""])));
}

const [origFile, rerunFile, keyList, columnList] = process.argv.slice(2);
const orig = parse(readFileSync(origFile, "utf8"));
const rerun = parse(readFileSync(rerunFile, "utf8"));
const keys = keyList.split(",");
const columns = columnList.split(",").filter((c) => c in (orig[0] || {}) && c in (rerun[0] || {}));
const skipped = columnList.split(",").filter((c) => !columns.includes(c));
const key = (r) => keys.map((k) => r[k]).join("|");
const byKey = new Map(rerun.map((r) => [key(r), r]));

let differences = 0;
for (const o of orig) {
  const r = byKey.get(key(o));
  if (!r) { console.log(`MISSING ${key(o)}`); differences++; continue; }
  for (const c of columns) {
    if (o[c] !== r[c]) { console.log(`DIFF ${key(o)} ${c}: ${JSON.stringify(o[c])} -> ${JSON.stringify(r[c])}`); differences++; }
  }
}
console.log(`rows: original ${orig.length}, rerun ${rerun.length}; compared columns: ${columns.join(" ")}`);
if (skipped.length) console.log(`skipped (absent): ${skipped.join(" ")}`);
console.log(`differences: ${differences}`);
