import { readFileSync, writeFileSync } from "node:fs";
import { createHash } from "node:crypto";

// Use the homepage as the source for the navigation, brand mark and footer.
// Commit the generated HTML so static hosting and browsers without JS can use it.
const root = new URL("../website/", import.meta.url);
const home = readFileSync(new URL("index.html", root), "utf8");
const sharedHeader = /^  <svg width="0"[^\n]*\n[\s\S]*?^  <\/header>$/m;
const sharedFooter = /^  <footer class="site-footer">[\s\S]*?^  <\/footer>$/m;
const header = home.match(sharedHeader)[0];
const footer = home.match(sharedFooter)[0];
const resourceHeader = /^  (?:<svg width="0"[\s\S]*?^  )?<header class="site-header">[\s\S]*?^  <\/header>$/m;
const check = process.argv.includes("--check");

// The runtime dictionary is JSON so the static, no-JS pages can use the
// same labels without executing browser code during generation.
const runtime = readFileSync(new URL("site-chrome.js", root), "utf8");
const english = JSON.parse(runtime.match(/const english = (\{[\s\S]*?\n  \});/)[1]);

function translate(key) {
  if (!Object.hasOwn(english, key)) throw new Error(`Missing English label: ${key}`);
  return english[key].replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll('"', "&quot;");
}

function localized(html, lang) {
  if (lang === "zh") return html;
  return html
    .replaceAll('href="/zh/', 'href="/en/')
    .replaceAll('hreflang="zh-CN"', 'hreflang="en"')
    .replace(/(data-text="(?!releasePill)(\w+)">)[^<]*/g, (_, start, key) => start + translate(key))
    .replace(/aria-label="[^"]*"([^>]*?data-label="(\w+)")/g,
      (_, rest, key) => `aria-label="${translate(key)}"${rest}`)
    .replace(/id="language"[^>]*>EN</, 'id="language" lang="zh-CN" aria-label="中文 · 切换到简体中文" hidden>中文<');
}

for (const lang of ["zh", "en"]) {
  for (const page of ["docs", "download", "changelog"]) {
    const route = `/${lang}/${page}/`;
    const file = new URL(`${lang}/${page}/index.html`, root);
    const source = readFileSync(file, "utf8");
    if (!resourceHeader.test(source) || !sharedFooter.test(source)) {
      throw new Error(`Missing header or footer in ${route}`);
    }
    const pageHeader = localized(header, lang)
      .replace(/<a href="#(workbench|features|security)"/g, '<a href="/#$1"')
      .replace(`href="${route}"`, `href="${route}" aria-current="page"`);
    if (!pageHeader.includes('aria-current="page"')) throw new Error(`Missing link to ${route}`);
    let next = source.replace(resourceHeader, () => pageHeader).replace(sharedFooter, () => localized(footer, lang));
    // Long-lived browser caches must not pair a new picker with the old script.
    if (page === "download") {
      for (const asset of ["download.js", "download.css"]) {
        const text = readFileSync(new URL(asset, root), "utf8").replaceAll("\r\n", "\n");
        const version = createHash("sha256").update(text).digest("hex").slice(0, 12);
        const ref = new RegExp(`"/${asset.replace(".", "\\.")}(?:\\?v=[a-f0-9]+)?"`);
        if (!ref.test(next)) throw new Error(`Missing ${asset} in ${route}`);
        next = next.replace(ref, `"/${asset}?v=${version}"`);
      }
    }
    if (source === next) continue;
    if (check) {
      console.error(`Run node scripts/sync-website-chrome.mjs to update ${route}`);
      process.exitCode = 1;
    } else {
      writeFileSync(file, next);
    }
  }
}
