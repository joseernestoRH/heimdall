// Fails when the production client bundle embeds development identity or
// anything that looks like a credential. Run after `npm run build`.
import { readdirSync, readFileSync, statSync, existsSync } from "node:fs";
import { join } from "node:path";

const roots = [
  new URL("../.next/static", import.meta.url).pathname,
  new URL("../.next/standalone", import.meta.url).pathname,
].filter((p) => existsSync(p));

const forbidden = [
  { pattern: /X-Heimdall-Owner-Id/i, reason: "development owner header" },
  { pattern: /dev-owner/, reason: "development owner ID" },
  { pattern: /heimdall\.dev\.owner/, reason: "development identity storage key" },
  { pattern: /whd1_[A-Za-z0-9]+/, reason: "webhook secret prefix" },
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

if (roots.length === 0) {
  console.error("check-bundle: .next/static not found; run npm run build first");
  process.exit(2);
}

const findings = [];
let scanned = 0;
for (const root of roots) {
  // Only scan client-facing assets under .next/static (and any copied public
  // files in standalone). Server route handlers are not shipped to browsers.
  const clientRoots = root.endsWith("static")
    ? [root]
    : [join(root, ".next", "static"), join(root, "public")].filter((p) => existsSync(p));
  for (const dir of clientRoots) {
    for (const file of walk(dir)) {
      if (!/\.(js|css|html|map|json|txt)$/.test(file)) continue;
      scanned += 1;
      const text = readFileSync(file, "utf8");
      for (const { pattern, reason } of forbidden) {
        if (pattern.test(text)) findings.push(`${file}: ${reason} (${pattern})`);
      }
    }
  }
}

if (findings.length > 0) {
  console.error("check-bundle: forbidden content in production client bundle:");
  for (const f of findings) console.error(`  - ${f}`);
  process.exit(1);
}
console.log(`check-bundle: ${scanned} files scanned, no development identity or secrets found`);
