import { existsSync, readFileSync, writeFileSync } from "node:fs";
import assert from "node:assert/strict";

const github = "https://github.com/aimdotsh/pshell/releases";
const withdrawn = tag => /^v0\.5\.1[456]$/.test(tag);
const read = path => readFileSync("website/" + path, "utf8");
const save = (path, text) => writeFileSync("website/" + path, text);
const escape = s => s.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
const tr = lang => (zh, en) => lang === "zh" ? zh : en;

function notes(tag, lang) {
  const file = "docs/releases/" + tag.slice(1) + ".json";
  if (existsSync(file)) return JSON.parse(readFileSync(file, "utf8"))[lang];
  const summary = tr(lang)("详细变更请查看 GitHub 版本说明。", "See the release notes on GitHub for details.");
  return { summary, feat: summary };
}

function packagesFor(tag, lang) {
  const t = tr(lang), v = tag.slice(1);
  return [
    ["mac", "macOS", a => [[`pshell-${v}-darwin-${a}.dmg`, "DMG"], [`pshell-${v}-darwin-${a}.zip`, "ZIP"]]],
    ["windows", "Windows", a => [[`pshell-${v}-windows-${a}-setup.exe`, t("EXE 安装包", "EXE installer")], [`pshell-${v}-windows-${a}.zip`, t("ZIP 便携版", "Portable ZIP")]]],
    ["linux", "Linux", a => [[`pshell_${v}_${a}.deb`, "DEB"], [`pshell-${v}-linux-${a}.tar.gz`, "tar.gz"]]],
  ];
}

const architectures = key => key === "mac" ? ["arm64", "amd64"] : ["amd64", "arm64"];

// Simple silhouettes keep the platform selector self-contained and themeable.
const icons = {
  mac: '<path d="M17.3 1c.1 1.3-.5 2.7-1.4 3.7-.9 1-2.3 1.8-3.6 1.6-.1-1.3.6-2.7 1.4-3.5S16 1.1 17.3 1ZM20.8 8.5a5 5 0 0 0-2.5 4.3c0 2.3 1.6 4 3.1 4.6-1.2 3-3.1 5.6-5 5.6-1.3 0-2.2-.9-4-.9s-2.8.9-4.1.9C5.8 23 2.6 17.5 2.6 13c0-4 2.4-6.4 5.6-6.4 1.6 0 3 1 4.1 1 1.1 0 2.7-1.1 4.4-1.1 1.7 0 3.2.7 4.1 2Z"/>',
  windows: '<path d="M2 2h9v9H2zm11 0h9v9h-9zM2 13h9v9H2zm11 0h9v9h-9z"/>',
  linux: '<path fill-rule="evenodd" d="M12 1c6 0 4.1 6 6.2 9 2.5 3.6 3.1 6.3 2.1 8.2l2 2c0 1.6-4.7 3.2-6.2 2.6l-1.6-1.3h-5l-1.6 1.3c-1.5.6-6.2-1-6.2-2.6l2-2c-1-1.9-.4-4.6 2.1-8.2C7.9 7 6 1 12 1Zm0 10.7L9 10c-1 3-4 5.9-2 7.3l2.5 2.3h5l2.5-2.3c2-1.4-1-4.3-2-7.3ZM8.5 7.2a1.4 1.9 0 1 0 2.8 0 1.4 1.9 0 1 0-2.8 0Zm4.2 0a1.4 1.9 0 1 0 2.8 0 1.4 1.9 0 1 0-2.8 0Z"/><path d="M9 9.4 12 8l3 1.4-3 1.6z"/>',
  docker: '<path d="M1 12h15c1.5 0 2.2-.3 2.8-.8-1-1.2-1-3.1-.4-4.4 1.3.6 2.2 1.8 2.5 3.3 1-.4 2.3-.2 3.1.2-.4 1.7-2.2 2.6-4.1 2.6-2 5.5-6 7.6-11.2 7.6C4.5 20.5 1 18 1 12Zm1-3h2.3v2.3H2zm3 0h2.3v2.3H5zm3 0h2.3v2.3H8zm3 0h2.3v2.3H11zm3 0h2.3v2.3H14zM5 6h2.3v2.3H5zm3 0h2.3v2.3H8zm3 0h2.3v2.3H11zm0-3h2.3v2.3H11z"/>',
};

function platformNav(tag, lang) {
  const platforms = packagesFor(tag, lang).map(([key, title]) => [key, title]);
  if (hasDocker(tag)) platforms.push(["docker", "Docker"]);
  return platforms.map(([key, title]) => {
    const target = key === "docker" ? key : "download-" + key;
    return `        <a href="#${target}" data-platform="${key}"><svg width="23" height="23" viewBox="0 0 24 24" aria-hidden="true" fill="currentColor">${icons[key]}</svg>${title}<span class="platform-match" hidden>${tr(lang)("当前系统", "Your OS")}</span></a>`;
  }).join("\n");
}

function cards(tag, lang, primary, mirrored = true, assets = []) {
  const t = tr(lang);
  const hints = {
    mac: { arm64: t("适用于 M 系列芯片的 Mac", "Mac with an M-series chip"), amd64: t("适用于 Intel 处理器的 Mac", "Mac with an Intel processor") },
    windows: { amd64: t("Intel 或 AMD 处理器", "Intel or AMD processors"), arm64: t("骁龙等 ARM 处理器", "ARM processors such as Snapdragon") },
    linux: { amd64: "x86_64 · Intel / AMD", arm64: "aarch64 · ARM" },
  };
  const base = mirrored ? "/downloads/" : github + "/download/" + tag + "/";
  return packagesFor(tag, lang).map(([key, name, packages]) => {
    const id = primary ? ` id="download-${key}"` : "";
    const mac = key === "mac";
    const rows = architectures(key).map(arch => {
      const label = arch === "arm64" ? (mac ? t("Apple 芯片（ARM64）", "Apple silicon (ARM64)") : "ARM64") : mac ? "Intel (x64)" : "x64";
      const links = packages(arch).map(([file, title], idx) => {
        const size = primary && assets.find(a => a.name === file)?.size;
        const fileSize = size ? `<small>${(size / 1048576).toFixed(1)} MiB</small>` : "";
        const text = primary && !idx ? t("下载 ", "Download ") + title : title;
        return `<a class="${idx === 0 ? "pkg-primary" : "pkg-secondary"}" href="${base}${file}" aria-label="${name} ${label} ${text}">${text}${fileSize}</a>`;
      }).join(" ");
      const hint = primary ? `<span>${hints[key][arch]}</span>` : "";
      return `          <li><strong>${label}${hint}</strong><div>${links}</div></li>`;
    });
    const body = mac && withdrawn(tag)
      ? `<p>${t("此版本签名不完整，已停止提供 Mac 安装包。", "Mac packages withdrawn due to incomplete signatures.")}</p><a href="#macos-title">${t("查看说明", "Details")}</a>`
      : `<ul class="package-choices">\n${rows.join("\n")}\n        </ul>`;
    let guide = "";
    if (primary) {
      if (mac && !withdrawn(tag)) {
        guide = `\n        <div class="mac-links platform-links"><a class="mac-guide-link" href="#macos-title">${t("图文安装教程", "Install guide")} ↓</a> <a href="#macos-build">${t("从源码打包", "Build from source")} ↓</a> <a href="#verify-title">${t("校验 SHA-256", "Verify SHA-256")} ↓</a></div>`;
      } else if (!mac) {
        guide = `\n        <div class="platform-links"><a href="#install-title">${t("安装包说明", "Package notes")} ↓</a> <a href="#verify-title">${t("校验 SHA-256", "Verify SHA-256")} ↓</a></div>`;
      }
    }
    return `      <article class="platform"${id}>
        <h2>${name}</h2>
        ${body}${guide}
      </article>`;
  }).join("\n");
}

// GitHub supplies the digest before the staged downloads replace the old mirror.
// Build every option from the same filenames as the download buttons.
function checksumCommands(lang, versions) {
  const t = tr(lang);
  const commands = { mac: "shasum -a 256", windows: "Get-FileHash", linux: "sha256sum" };
  const groups = new Map();
  for (const {tag_name: tag, assets} of versions) {
    const hashes = new Map(assets.map(a => [a.name, a.digest]));
    for (const [key, title, packages] of packagesFor(tag, lang)) {
      if (key === "mac" && withdrawn(tag)) continue;
      if (!groups.has(key)) groups.set(key, { title, files: [] });
      for (const [file] of architectures(key).flatMap(packages)) {
        const digest = hashes.get(file);
        assert(/^sha256:[a-f0-9]{64}$/.test(digest), "Missing SHA-256 for " + file);
        groups.get(key).files.push([file, digest.slice(7)]);
      }
    }
  }
  return [...groups].map(([key, { title, files }]) => {
    const label = key === "windows" ? "Windows PowerShell" : title;
    const options = files.map(([file, hash]) =>
      `              <option data-sha256="${hash}">${file}</option>`).join("\n");
    const [[file, hash]] = files;
    const block = (text, name) => `<div class="code-block"><pre><code>${text}</code></pre><button type="button" class="code-copy" aria-label="${t("复制", "Copy")} ${name}">${t("复制", "Copy")}</button></div>`;
    return `          <li data-command="${commands[key]}" data-platform="${key}">
            <label for="package-${key}">${label}</label>
            <select id="package-${key}">
${options}
            </select>
            <div aria-live="polite">
              ${block(commands[key] + " " + file, label + t(" 命令", " command"))}
              <span>${t("预期 SHA-256", "Expected SHA-256")}</span>
              ${block(hash, label + " SHA-256")}
            </div>
          </li>`;
  }).join("\n");
}

const hasDocker = tag => tag.localeCompare("v0.5.37", "en", { numeric: true }) >= 0;

function dockerInstructions(tag, lang) {
  const t = tr(lang);
  return `      <section class="resource-content" id="docker" aria-labelledby="docker-title">
        <h2 id="docker-title">${t("用 Docker 部署", "Deploy with Docker")}</h2>
        <p>${t("在浏览器中使用单用户工作台。支持 Linux AMD64 和 ARM64。请在私密的 Bash 终端运行并保存随机密码。", "Use a single-user desktop in your browser on Linux AMD64 or ARM64. Run in a private Bash terminal and save the generated password.")}</p>
        <div class="code-block">
          <pre><code>export PSHELL_PASSWORD="$(openssl rand -hex 24)"
printf '%s\\n' "$PSHELL_PASSWORD"
docker run -d --name pshell --restart unless-stopped \\
  --cap-drop ALL --security-opt no-new-privileges \\
  -p 127.0.0.1:8090:8090 -v pshell-data:/data \\
  -e PSHELL_PASSWORD ghcr.io/aimdotsh/pshell:${tag}
unset PSHELL_PASSWORD</code></pre>
          <button type="button" class="code-copy">${t("复制命令", "Copy")}</button>
        </div>
        <details class="mac-build">
          <summary>${t("拉取镜像受限？从本版源码构建并启动", "Unable to pull the image? Build and run this version from source")}</summary>
          <p>${t("使用同一数据卷和端口。只需选择一种方式。构建需要联网下载依赖。", "Choose one method. Both use the same volume and port. Building requires internet access.")}</p>
        <div class="code-block">
          <pre><code>docker build -t pshell-local:${tag} https://github.com/aimdotsh/pshell.git#${tag} &amp;&amp; (
export PSHELL_PASSWORD="$(openssl rand -hex 24)"
printf '%s\\n' "$PSHELL_PASSWORD"
docker run -d --name pshell --restart unless-stopped \\
  --cap-drop ALL --security-opt no-new-privileges \\
  -p 127.0.0.1:8090:8090 -v pshell-data:/data \\
  -e PSHELL_PASSWORD pshell-local:${tag}
)</code></pre>
          <button type="button" class="code-copy">${t("复制命令", "Copy")}</button>
        </div>
        </details>
        <p>${t("在本机打开", "On the host, open")} <code>http://127.0.0.1:8090</code>${t("，用户名为", " and sign in as")} <code>pshell</code>${t("。远程访问请使用 SSH 隧道，勿将端口直接暴露到公网。", ". Use an SSH tunnel for remote access. Keep this port private.")} <a href="https://github.com/aimdotsh/pshell/blob/${tag}/docs/docker.md">${t("部署与备份指南", "Deployment and backup guide")} ↗</a></p>
      </section>`;
}

function downloadPage(tag, lang, recent, current) {
  const t = tr(lang), v = tag.slice(1), mac = !withdrawn(tag);
  const file = lang + "/download/index.html";
  const mirrored = recent.some(r => r.tag_name === tag);
  const checksum = mirrored ? "/downloads/SHA256SUMS?v=" + v : github + "/download/" + tag + "/SHA256SUMS";
  const intro = mac ? t("选择系统和处理器，下载对应的安装包。", "Choose your operating system and processor to get started.")
    : t("正式版提供 Windows 和 Linux 安装包。macOS 下载已暂停。", "Stable release for Windows and Linux. Mac downloads are paused.");
  const source = `https://github.com/aimdotsh/pshell/tree/${tag}`;
  const signing = t("Mac 版采用临时签名，未经 Apple 公证，目前也没有使用 Apple Developer ID 正式签名的计划。",
    "The Mac build is ad hoc signed and not notarized by Apple. We have no plans to sign it with an Apple Developer ID.");
  const advice = t(
    `建议您在自己的 Mac 上<a href="#macos-build">从源码打包</a>。打包前，您可以请 AI 协助审查<a href="${source}">当前版本的源代码</a>及其依赖。`,
    `We recommend <a href="#macos-build">building on your Mac</a>. You can ask AI to help review the <a href="${source}">source for this release</a> and its dependencies first.`);
  const others = recent.filter(r => r.tag_name !== tag).map(({tag_name: other, prerelease}) => `      <details class="release-download" id="${other}">
        <summary>${other} · ${prerelease ? t("预发布版", "Pre-release") : t("正式版", "Stable")}</summary>
        <div class="platform-grid resource-packages">
${cards(other, lang, false)}
        </div>
        <div class="release-footer">
          <a class="release-link-pill" href="/downloads/SHA256SUMS-${other}">SHA256SUMS</a>
          <a class="release-link-pill" href="/${lang}/changelog/#${other}">${t("更新日志", "Changelog")}</a>
        </div>
      </details>`).join("\n");
  const heading = t("下载 pshell", "Download pshell");
  const title = heading + " " + tag;
  const metaDesc = t(
    `下载 pshell ${tag}：面向 macOS、Windows 和 Linux（x64 / ARM64）的开源原生远程运维工作台，提供完整 SHA-256 校验清单。`,
    `Download pshell ${tag} for macOS, Windows, and Linux (x64 / ARM64) with verified SHA-256 checksums.`);
  const docker = hasDocker(tag);
  const main = `    <div class="download-hero">
      <h1>${heading} <span>${tag}</span></h1>
      <p>${intro}</p>
      <div class="download-links">
        <a href="/${lang}/changelog/#${tag}">${t("更新日志", "Changelog")} ↗</a>
        <a href="#archive-title">${t("历史版本", "Older versions")} ↓</a>
        <a href="${github}/tag/${tag}">GitHub Release ↗</a>
      </div>
    </div>
    <div class="download-picker" id="${tag}">
      <nav class="platform-nav" aria-label="${t("选择平台", "Select platform")}">
${platformNav(tag, lang)}
      </nav>
${cards(tag, lang, true, mirrored, current.assets)}
${mac ? `      <div class="mac-advice">
        <p>${signing}</p>
        <p>${advice}</p>
      </div>` : ""}
${docker ? dockerInstructions(tag, lang) : ""}
    </div>
    <div class="resource-content resource-notes">
`;
  const archive = `    <section class="download-archive" aria-labelledby="archive-title">
      <h2 id="archive-title">${t("历史版本", "Older versions")}</h2>
${others}
      <p><a href="${github}">${t("前往 GitHub 下载更早版本", "Download older versions on GitHub")} ↗</a></p>
    </section>
`;
  let page = read(file);
  const start = page.indexOf('    <div class="download-hero">');
  const end = page.indexOf('      <section aria-labelledby="verify-title">');
  const archiveStart = page.indexOf('    <section class="download-archive"');
  const footer = page.indexOf('  </main>');
  assert(start > 0 && end > start && archiveStart > end && footer > archiveStart);
  const tail = page.slice(end, archiveStart)
    .replace(/(pshell[-_]|\/releases\/tag\/v|\/releases\/download\/v|\/blob\/v|\/tree\/v|--branch v)\d+\.\d+\.\d+/g, "$1" + v)
    .replace(/href="[^"]*\/SHA256SUMS(?:\?v=[^"]+)?"/, `href="${checksum}"`)
    .replace(/<ul class="checksum-commands">[\s\S]*?<\/ul>/, () => {
      const versions = [current, ...recent.filter(r => r.tag_name !== tag)];
      return `<ul class="checksum-commands">\n${checksumCommands(lang, versions)}\n        </ul>`;
    });
  page = page.slice(0, start).replace(/<title>.*<\/title>/, `<title>${title} · pshell</title>`)
    .replace(/<meta name="description".*>/, `<meta name="description" content="${metaDesc}">`)
    .replace(/<meta property="og:title".*>/, `<meta property="og:title" content="${title} · pshell">`)
    .replace(/<meta property="og:description".*>/, `<meta property="og:description" content="${metaDesc}">`) + main + tail + archive + page.slice(footer);
  save(file, page);
}

function changeEntry(tag, date, lang) {
  const t = tr(lang), data = notes(tag, lang);
  const groups = [["feat", t("新功能", "Features")], ["fix", t("问题修复", "Fixes")], ["perf", t("体验与性能", "Performance")], ["sec", t("安全与隐私", "Security")]];
  return `        <section class="release-entry" id="${tag}">
          <span class="release-dot" aria-hidden="true"></span>
          <article class="release-card">
            <header class="release-header">
              <div class="release-title-group">
                <h2>${tag}</h2>
              </div>
              <div class="release-meta">
                <time datetime="${date}">${date}</time>
                <button type="button" class="release-anchor-btn" data-anchor="${tag}"># ${t("链接", "Link")}</button>
              </div>
            </header>
            <p class="release-summary">${escape(data.summary)}</p>
${groups.filter(([key]) => data[key]).map(([key, title]) => `            <div class="change-group group-${key}" data-kind="${key}">
              <h3 class="change-group-head">${title}</h3>
              <ul class="change-list"><li class="change-item">${escape(data[key])}</li></ul>
            </div>`).join("\n")}
            <footer class="release-footer">
              <a class="release-link-pill" href="${github}/tag/${tag}">GitHub Release &amp; SHA256SUMS ↗</a>
            </footer>
          </article>
        </section>`;
}

function changelog(tag, lang, recent, releases) {
  const t = tr(lang), file = lang + "/changelog/index.html";
  let page = read(file).replace(/<meta name="description".*>/, `<meta name="description" content="${t("pshell 更新日志，最新正式版 ", "pshell changelog, latest stable ")}${tag}">`)
    .replace(/(<ul class="changelog-stats"[^>]*>)[\s\S]*?<\/ul>/, `$1
        <li><strong>${tag}</strong> ${t("最新正式版", "Latest stable")}</li>
      </ul>`)
    .replaceAll("release-entry is-latest", "release-entry")
    .replace(/<span class="rail-badge">.*?<\/span>/g, "")
    .replace(/^ +<a class="release-link-pill" href="\/(zh|en)\/download\/.*\n/gm, "");
  for (const {tag_name: version, published_at} of [...recent].reverse()) {
    if (page.includes(`id="${version}"`)) continue;
    const date = new Date(published_at).toISOString().slice(0, 10);
    const link = `          <a class="rail-link active" href="#${version}">
            <span class="rail-ver"><span>${version}</span></span>
            <span class="rail-date">${date}</span>
          </a>`;
    page = page.replace('          <a class="rail-link active"', link + '\n          <a class="rail-link"')
      .replace('<div class="changelog-stream">', () => '<div class="changelog-stream">\n' + changeEntry(version, date, lang));
  }
  page = page.replace(/<section class="release-entry" id="(v[\d.]+)"[\s\S]*?<\/section>/g, (section, version) => {
    const release = releases.find(r => r.tag_name === version);
    if (!release) return section;
    const stable = version === tag;
    const label = stable ? t("最新正式版", "Latest stable") : release.prerelease ? t("预发布版", "Pre-release") : t("正式版", "Stable");
    section = section.replace(/^ +<span class="release-tag[^"]*">.*<\/span>\n/m, "")
      .replace(/(<h2[^>]*>v[\d.]+<\/h2>)/, `$1\n                <span class="release-tag${stable ? " tag-latest" : ""}">${label}</span>`);
    if (stable) section = section.replace('class="release-entry"', 'class="release-entry is-latest"');
    if (recent.some(r => r.tag_name === version)) {
      section = section.replace('<footer class="release-footer">', `<footer class="release-footer">
              <a class="release-link-pill" href="/${lang}/download/#${version}">${t("下载", "Download")} ${version}</a>`);
    }
    return section;
  });
  save(file, page.replace(`<span>${tag}</span>`, `<span>${tag}</span><span class="rail-badge">${t("正式版","Stable")}</span>`));
}

export function renderReleases(tag, recent, releases) {
  for (const lang of ["zh", "en"]) {
    downloadPage(tag, lang, recent, releases.find(r => r.tag_name === tag));
    changelog(tag, lang, recent, releases);
    const file = lang + "/docs/index.html";
    const mac = withdrawn(tag) ? tr(lang)("暂停下载。", "Downloads paused.") : tr(lang)("Apple 芯片选 ARM64，Intel 选 x64。", "Choose ARM64 for Apple silicon or x64 for Intel.");
    const dockerLink = hasDocker(tag)
      ? `              <li><strong>Docker</strong> · <a href="/${lang}/download/#docker">${tr(lang)("在浏览器中使用单用户工作台", "Run a personal desktop in your browser")}</a></li>\n` : "";
    save(file, read(file).replace(/^ +<li><strong>Docker<\/strong>.*\n/gm, "")
      .replace(/^( +<li>.*?<strong>Linux<\/strong>.*\n)/m, "$1" + dockerLink)
      .replace(/^ +<li>.*?<strong>macOS<\/strong>.*$/m, `              <li><strong>macOS</strong> ${mac} <a href="/${lang}/download/#macos-title">${tr(lang)("签名说明", "Signature details")}</a></li>`));
  }
  save("index.html", read("index.html").replace(/(changelog\/#|data-text="releasePill">|data-text="changelogTitle">)v[\d.]+/g, "$1" + tag)
    .replace(/(data-text="changelogSubtitle">).*?<\/p>/, (_, start) => start + escape(notes(tag, "zh").summary) + "</p>"));
  save("site.js", read("site.js").replace(/changelogTitle: ".*",/, `changelogTitle: "pshell ${tag} stable",`)
    .replace(/changelogSubtitle: ".*",/, () => "changelogSubtitle: " + JSON.stringify(notes(tag, "en").summary) + ","));
}
