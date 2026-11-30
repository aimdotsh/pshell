import { readFileSync, writeFileSync } from "node:fs";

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

for (const page of ["docs", "download", "changelog"]) {
  const route = `/zh/${page}/`;
  const file = new URL(`zh/${page}/index.html`, root);
  const source = readFileSync(file, "utf8");
  if (!resourceHeader.test(source) || !sharedFooter.test(source)) {
    throw new Error(`Missing header or footer in ${route}`);
  }

  const pageHeader = header
    .replace(/<a href="#(workbench|features|security)"/g, '<a href="/#$1"')
    .replace(`href="${route}"`, `href="${route}" aria-current="page"`);
  const next = source.replace(resourceHeader, () => pageHeader).replace(sharedFooter, () => footer);

  if (source === next) continue;
  if (check) {
    console.error(`Run node scripts/sync-website-chrome.mjs to update ${route}`);
    process.exitCode = 1;
  } else {
    writeFileSync(file, next);
  }
}
