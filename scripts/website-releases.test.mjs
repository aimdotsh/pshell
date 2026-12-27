// Run against a disposable copy. Never fetch, publish, or modify the real mirror.
import assert from "node:assert/strict";
import { cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { resolve } from "node:path";
import test from "node:test";
import { renderReleases } from "./website-releases.mjs";

function fakeAssets(n) {
  const v = "0.5." + n;
  return ["amd64", "arm64"].flatMap(a => [
    `pshell-${v}-darwin-${a}.dmg`, `pshell-${v}-darwin-${a}.zip`,
    `pshell-${v}-windows-${a}-setup.exe`, `pshell-${v}-windows-${a}.zip`,
    `pshell_${v}_${a}.deb`, `pshell-${v}-linux-${a}.tar.gz`,
  ]).map((name, i) => ({name, digest: "sha256:" + String(n * 100 + i).padStart(64, "0")}));
}

test("stable promotion, preview retention, withdrawal and idempotent refresh", () => {
  const root = process.cwd();
  mkdirSync("tmp", {recursive: true});
  const dir = mkdtempSync(resolve("tmp/site-test-"));
  try {
    cpSync("website", dir + "/website", {recursive: true, filter: file => !file.endsWith("/downloads")});
    cpSync("docs/releases", dir + "/docs/releases", {recursive: true});
    process.chdir(dir);
    const releases = [17, 16, 15, 14].map(n => ({
      assets: fakeAssets(n),
      tag_name: "v0.5." + n, prerelease: [16, 15].includes(n), published_at: "2026-12-" + n + "T00:00:00Z",
    }));
    const load = lang => readFileSync("website/" + lang + "/download/index.html", "utf8");
    const sync = () => renderReleases("v0.5.17", releases.slice(0, 3), releases);
    sync();
    for (const lang of ["zh", "en"]) {
      const html = load(lang);
      assert.match(html, /pshell-0\.5\.17-darwin-arm64\.dmg/);
      assert.equal(html.match(/class="mac-guide-link" href="#macos-title"/g)?.length, 1);
      assert.equal(html.match(/id="macos-title"/g)?.length, 1);
      assert.match(html, /<details class="mac-guide" id="macos-title">/);
      assert.match(html, /<details class="mac-build" id="macos-build">/);
      assert.match(html, /href="#macos-build"/);
      assert.equal(html.match(/<option data-sha256=/g)?.length, 28);
      assert.equal(html.match(/<li data-command=/g)?.length, 3);
      assert.equal(html.match(/class="mac-sketch"/g)?.length, 2);
      assert.doesNotMatch(html, /mac-(not-opened|open-anyway)\.png/);
      for (const image of ["mac-warning.svg", "mac-mark.svg"]) {
        assert(readFileSync("website/styles.css", "utf8").includes("/assets/" + image));
        assert(readFileSync("website/assets/" + image).length > 0);
      }
      assert.match(html, /pshell-0\.5\.16-windows-amd64-setup\.exe/);
      assert.match(html, /pshell_0\.5\.15_arm64\.deb/);
      assert.doesNotMatch(html, /pshell-0\.5\.1[56]-darwin|\/downloads\/pshell[-_]0\.5\.14/);
      assert.match(html, /github\.com\/aimdotsh\/pshell\/releases"/);
      const notes = readFileSync("website/" + lang + "/changelog/index.html", "utf8");
      assert.equal(notes.match(/id="v0\.5\.17"/g)?.length, 1);
      assert.match(notes, /release-entry is-latest" id="v0\.5\.17"/);
      sync();
      assert.equal(load(lang), html);
    }
    const next = {tag_name: "v0.5.18", assets: fakeAssets(18), prerelease: false, published_at: "2026-12-18T00:00:00Z"};
    renderReleases(next.tag_name, [next, ...releases.slice(0, 2)], [next, ...releases]);
    for (const lang of ["zh", "en"]) {
      const build = load(lang).match(/<details class="mac-build"[^>]*>([\s\S]*?)<\/details>/)[1];
      assert.match(build, /git clone --depth 1 --branch v0\.5\.18 /);
      assert.match(build, /pshell\/tree\/v0\.5\.18/);
      const advice = load(lang).match(/<div class="mac-advice">([\s\S]*?)<\/div>/)[1];
      assert.match(advice, /Apple Developer ID/);
      assert.match(advice, /href="https:\/\/github\.com\/aimdotsh\/pshell\/tree\/v0\.5\.18"/);
      assert.doesNotMatch(build, /Apple Developer ID/);
      assert.doesNotMatch(build, /0\.5\.17/);
      assert(load(lang).includes(`<code>${next.assets[6].digest.slice(7)}</code>`));
      assert.doesNotMatch(load(lang), /pshell-0\.5\.15-/);
    }
    assert.doesNotMatch(load("zh"), /ghcr\.io/);
    const desktop = { ...next, assets: fakeAssets(37), tag_name: "v0.5.37" };
    desktop.assets[0].size = 1572864;
    for (let i = 0; i < 2; i++) {
      renderReleases(desktop.tag_name, [desktop], [desktop]);
      for (const lang of ["zh", "en"]) {
        const html = load(lang);
        assert.equal(html.match(/id="docker"/g)?.length, 1);
        assert.equal(html.match(/<nav class="platform-nav"/g)?.length, 1);
        for (const key of ["mac", "windows", "linux", "docker"]) {
          const target = key === "docker" ? key : "download-" + key;
          assert(html.includes(`href="#${target}" data-platform="${key}"`));
          assert.equal(html.split(`id="${target}"`).length, 2);
        }
        assert.match(html, /darwin-amd64\.dmg"[^>]*>[^<]*<small>1\.5 MiB<\/small>/);
        assert(html.indexOf('id="verify-title"') < html.indexOf('id="archive-title"'));
        assert.doesNotMatch(html, /NaN MiB/);
        assert(html.includes("docker build -t pshell-local:v0.5.37 https://github.com/aimdotsh/pshell.git#v0.5.37"));
        assert(html.includes("-e PSHELL_PASSWORD pshell-local:v0.5.37"));
        assert.match(html, /127\.0\.0\.1:8090:8090 -v pshell-data:\/data/);
        assert.match(html, /-e PSHELL_PASSWORD ghcr\.io\/aimdotsh\/pshell:v0\.5\.37/);
        const docs = readFileSync("website/" + lang + "/docs/index.html", "utf8");
        assert.equal(docs.match(/download\/#docker/g)?.length, 1);
      }
    }
    next.assets[0].digest = null;
    assert.throws(() => renderReleases(next.tag_name, [next], [next]), /Missing SHA-256/);
  } finally {
    process.chdir(root);
    rmSync(dir, {recursive: true, force: true});
  }
});
