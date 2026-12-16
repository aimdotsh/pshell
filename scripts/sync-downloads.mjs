// Rebuild the static mirror from public GitHub releases. Only trust a package
// after its GitHub digest and the upstream release manifest both agree.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { renderReleases } from "./website-releases.mjs";

const gh = (...args) => execFileSync("gh", args, { encoding: "utf8", maxBuffer: 32 << 20 });
const latest = gh("api", "repos/{owner}/{repo}/releases/latest", "--jq", ".tag_name").trim();
const releases = JSON.parse(gh("api", "--paginate", "--slurp", "repos/{owner}/{repo}/releases?per_page=100"))
  .flat().filter(r => !r.draft && r.published_at && /^v\d+\.\d+\.\d+$/.test(r.tag_name))
  .sort((a, b) => b.published_at.localeCompare(a.published_at) || b.id - a.id);
const current = releases.find(r => r.tag_name === latest);
assert(current && !current.prerelease, "Missing stable release");
const recent = releases.slice(0, 3);
assert(recent.length && new Set(recent.map(r => r.tag_name)).size === recent.length);
mkdirSync("tmp", { recursive: true });
const stage = mkdtempSync("tmp/website-release-");
const mirror = join(stage, "downloads");
mkdirSync(mirror);

for (const { tag_name: tag, assets } of recent) {
  const dir = join(stage, tag);
  mkdirSync(dir);
  const version = tag.slice(1);
  const blocked = /^0\.5\.1[456]$/.test(version);
  const manifest = tag === latest ? "SHA256SUMS" : "SHA256SUMS-" + tag;
  const valid = (file, asset) => existsSync(file) && "sha256:" + createHash("sha256").update(readFileSync(file)).digest("hex") === asset.digest;
  const wanted = [];
  for (const asset of assets) {
    const name = asset.name;
    assert(asset.state === "uploaded" && /^sha256:[a-f0-9]{64}$/.test(asset.digest));
    assert(/^(SHA256SUMS|pshell[-_][a-zA-Z0-9._-]+)$/.test(name), name);
    const cached = join("website/downloads", name === "SHA256SUMS" ? manifest : name);
    if (valid(cached, asset)) copyFileSync(cached, join(dir, name));
    else wanted.push("--pattern", name);
  }
  if (wanted.length) gh("release", "download", tag, "--dir", dir, ...wanted);
  for (const asset of assets) assert(valid(join(dir, asset.name), asset), asset.name);
  execFileSync("bash", ["tools/release.sh", "--check-dir", dir, "--version", version], { stdio: "inherit" });
  for (const name of readdirSync(dir)) {
    if (blocked && name.includes("-darwin-")) continue;
    if (name === "SHA256SUMS") {
      const body = readFileSync(join(dir, name), "utf8");
      writeFileSync(join(mirror, manifest), blocked ? body.replace(/^.*-darwin-.*\n?/gm, "") : body);
    } else {
      copyFileSync(join(dir, name), join(mirror, name));
    }
  }
}
renderReleases(latest, recent, releases);
execFileSync(process.execPath, ["scripts/sync-website-chrome.mjs"]);
const old = join(stage, "previous");
renameSync("website/downloads", old);
try {
  renameSync(mirror, "website/downloads");
  execFileSync(process.execPath, ["scripts/check-website-downloads.mjs"], { stdio: "inherit" });
} catch (error) {
  if (existsSync("website/downloads")) renameSync("website/downloads", mirror);
  renameSync(old, "website/downloads");
  throw error;
}
rmSync(stage, { recursive: true });
