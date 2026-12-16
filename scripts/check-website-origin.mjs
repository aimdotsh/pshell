// Read-only cutover check. Run from a checkout of the site deployed to Pages.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const origin = "https://pshell.app";
const root = new URL("../website/", import.meta.url);
const local = path => readFileSync(new URL(path, root), "utf8");
const routes = ["/", ...["zh", "en"].flatMap(lang =>
  ["docs", "download", "changelog"].map(page => `/${lang}/${page}/`))];

async function check(path, expected) {
  const url = origin + path;
  const response = await fetch(url, { redirect: "error", signal: AbortSignal.timeout(15000) });
  assert.equal(response.status, 200, url);
  const body = await response.text();
  if (path.endsWith("/")) {
    for (const pattern of [/<html lang="[^"]+"/, /<title>[^<]+<\/title>/, /data-text="releasePill">[^<]+</]) {
      const marker = expected.match(pattern)?.[0];
      assert(marker && body.includes(marker), `Unexpected page at ${url}: missing ${marker}`);
    }
    assert(body.includes('href="https://github.com/aimdotsh/pshell"'), `Unexpected site at ${url}`);
  } else {
    assert(body === expected, `Checksum manifest differs at ${url}`);
  }
  console.log(`OK ${url}`);
}

try {
  for (const path of routes) await check(path, local(path.slice(1) + "index.html"));
  const manifest = local("zh/download/index.html").match(/href="(\/downloads\/SHA256SUMS\?v=[0-9.]+)"/);
  if (manifest) await check(manifest[1], local("downloads/SHA256SUMS"));
} catch (error) {
  console.error(`Website verification failed. ${error.cause?.message ?? error.message}`);
  process.exitCode = 1;
}
