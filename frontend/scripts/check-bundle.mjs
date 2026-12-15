// Fails when the production bundle embeds development identity or
// anything that looks like a credential. Run after `npm run build`.
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

const root = new URL("../dist", import.meta.url).pathname;

const forbidden = [
  { pattern: /X-Heimdall-Owner-Id/i, reason: "development owner header" },
  { pattern: /dev-owner/, reason: "development owner ID" },
  { pattern: /heimdall\.dev\.owner/, reason: "development identity storage key" },
  { pattern: /whd1_[A-Za-z0-9]/, reason: "webhook secret prefix" },
  { pattern: /AKIA[0-9A-Z]{16}/, reason: "AWS access key ID" },
  { pattern: /-----BEGIN [A-Z ]*PRIVATE KEY-----/, reason: "private key" },
  { pattern: /fixture\.invalid/, reason: "dev fixture host" },
];

function walk(dir) {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    return statSync(path).isDirectory() ? walk(path) : [path];
  });
}

let files;
try {
  files = walk(root);
} catch {
  console.error(`check-bundle: ${root} not found; run npm run build first`);
  process.exit(2);
}

const findings = [];
for (const file of files) {
  if (!/\.(js|css|html|map|json|txt)$/.test(file)) continue;
  const text = readFileSync(file, "utf8");
  for (const { pattern, reason } of forbidden) {
    if (pattern.test(text)) findings.push(`${file.slice(root.length + 1)}: ${reason} (${pattern})`);
  }
}

if (findings.length > 0) {
  console.error("check-bundle: forbidden content in production bundle:");
  for (const f of findings) console.error(`  - ${f}`);
  process.exit(1);
}
console.log(`check-bundle: ${files.length} files scanned, no development identity or secrets found`);
