// Keep the static download pages usable without JavaScript. For release checks,
// pass the JSON from gh release view --json tagName,isDraft,isPrerelease,assets.
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";

const root = new URL("../website/", import.meta.url);
const read = path => readFileSync(new URL(path, root), "utf8");
const tag = read("index.html").match(/data-text="releasePill">(v[\d.]+)</)?.[1];
assert(tag, "Missing homepage version");
const hashes = new Map(read("downloads/SHA256SUMS").trim().split("\n").map(line => {
  const [, digest, file] = line.match(/^([a-f0-9]{64})  (\S+)$/) ?? [];
  assert(file && file.includes(tag.slice(1)), `Unexpected package in manifest: ${line}`);
  assert(!/^pshell-0\.5\.1[456]-darwin-/.test(file), `Withdrawn Mac package: ${file}`);
  return [file, digest];
}));
assert.deepEqual(new Set(readdirSync(new URL("downloads/", root))), new Set(["SHA256SUMS", ...hashes.keys()]));
for (const lang of ["zh", "en"]) {
  const notes = read(`${lang}/changelog/index.html`);
  const page = read(`${lang}/download/index.html`);
  assert.deepEqual([...notes.matchAll(/class="release-entry is-latest" id="([^"]+)"/g)].map(m => m[1]), [tag]);
  assert(page.includes(`pshell ${tag}</h1>`));
  assert(page.includes(`/downloads/SHA256SUMS?v=${tag.slice(1)}"`));
  const links = new Set([...page.matchAll(/href="\/downloads\/([^"?]+)"/g)].map(m => m[1]));
  const installers = [...hashes.keys()].filter(file => !/\.(PKGBUILD|SRCINFO)$/.test(file));
  assert(installers.length > 0);
  assert.deepEqual(links, new Set(installers), `${lang} download links do not match the mirror`);
}
if (process.argv[2]) {
  const release = JSON.parse(readFileSync(process.argv[2], "utf8"));
  assert.equal(release.tagName, tag);
  assert.equal(release.isDraft, false);
  assert.equal(release.isPrerelease, false);
  for (const [name, hash] of hashes) {
    assert.equal(release.assets.find(file => file.name === name)?.digest, `sha256:${hash}`, name);
  }
}
console.log(`Verified bilingual downloads for ${tag} (${hashes.size} files)`);
