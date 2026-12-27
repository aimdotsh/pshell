// Verify a static checkout offline. Optionally compare the stable version to
// gh release view --json tagName,isDraft,isPrerelease,assets.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFileSync, readdirSync } from "node:fs";

const root = new URL("../website/", import.meta.url);
const read = path => readFileSync(new URL(path, root), "utf8");
const tag = read("index.html").match(/data-text="releasePill">(v[\d.]+)</)?.[1];
assert(tag, "Missing homepage version");
const files = readdirSync(new URL("downloads/", root));
const manifests = files.filter(f => /^SHA256SUMS(-v\d+\.\d+\.\d+)?$/.test(f));
assert(manifests.length >= 1 && manifests.length <= 3);
const mirrored = new Set();
const hashes = new Map();
for (const manifest of manifests) {
  const version = manifest === "SHA256SUMS" ? tag : manifest.slice("SHA256SUMS-".length);
  assert(!mirrored.has(version));
  mirrored.add(version);
  const expected = new Set();
  const v = version.slice(1);
  for (const arch of ["arm64", "amd64"]) {
    if (!/^0\.5\.1[456]$/.test(v)) {
      for (const ext of ["dmg", "zip"]) expected.add(`pshell-${v}-darwin-${arch}.${ext}`);
    }
    for (const suffix of ["-setup.exe", ".zip"]) expected.add(`pshell-${v}-windows-${arch}${suffix}`);
    for (const ext of ["tar.gz", "PKGBUILD", "SRCINFO"]) expected.add(`pshell-${v}-linux-${arch}.${ext}`);
    expected.add(`pshell_${v}_${arch}.deb`);
  }
  for (const line of read("downloads/" + manifest).trim().split("\n")) {
    const [, digest, file] = line.match(/^([a-f0-9]{64})  (\S+)$/) ?? [];
    assert(expected.delete(file), `Unexpected or withdrawn package: ${line}`);
    const bytes = readFileSync(new URL("downloads/" + file, root));
    assert.equal(createHash("sha256").update(bytes).digest("hex"), digest, file);
    hashes.set(file, { version, digest });
  }
  assert.equal(expected.size, 0, "Missing " + [...expected].join(", "));
}
assert.deepEqual(new Set(files), new Set([...manifests, ...hashes.keys()]));
for (const lang of ["zh", "en"]) {
  const notes = read(`${lang}/changelog/index.html`);
  const page = read(`${lang}/download/index.html`);
  assert.deepEqual([...notes.matchAll(/class="release-entry is-latest" id="([^"]+)"/g)].map(m => m[1]), [tag]);
  assert(page.includes(`pshell <span>${tag}</span></h1>`));
  const links = new Set([...page.matchAll(/href="\/downloads\/([^"?]+)/g)].map(m => m[1]));
  assert.deepEqual(links, new Set(files.filter(file => !/\.(PKGBUILD|SRCINFO)$/.test(file))), lang);
  const displayed = new Map([...page.matchAll(/<option data-sha256="([a-f0-9]{64})">([^<]+)<\/option>/g)]
    .map(([, digest, name]) => [name, digest]));
  const packages = [...page.matchAll(/href="[^"]+\/(pshell[-_][0-9][^"/]+)"/g)].map(m => m[1]);
  assert.deepEqual(new Set(displayed.keys()), new Set(packages), lang + " checksum choices");
  for (const [name, {digest}] of hashes) {
    if (links.has(name)) assert.equal(displayed.get(name), digest, lang + " " + name);
  }
  if (!mirrored.has(tag)) assert(page.includes(`/releases/download/${tag}/`));
  for (const path of ["", ...["docs", "download", "changelog"].map(p => lang + "/" + p + "/")]) {
    assert(read(path + "index.html").includes(`rel="canonical" href="https://pshell.app/${path}"`));
  }
}
if (process.argv[2]) {
  const release = JSON.parse(readFileSync(process.argv[2], "utf8"));
  assert.equal(release.tagName, tag);
  assert.equal(release.isDraft, false);
  assert.equal(release.isPrerelease, false);
  for (const [name, {version, digest}] of hashes) {
    if (version === tag) assert.equal(release.assets.find(file => file.name === name)?.digest, "sha256:" + digest, name);
  }
}
console.log(`Verified ${tag} and the website mirror: ${[...mirrored].join(", ")} (${hashes.size} files)`);
