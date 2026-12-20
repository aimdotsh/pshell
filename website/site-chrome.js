(() => {
  const english = {
    "skip": "Skip to content",
    "navLabel": "Site navigation",
    "navWorkbench": "Workbench",
    "navFeatures": "Capabilities",
    "navSecurity": "Security & Local",
    "navDocs": "Docs",
    "navChangelog": "Changelog",
    "navGet": "Download",
    "accentPickerLabel": "Choose brand icon color",
    "swatchMint": "Mint",
    "swatchBlue": "Classic Blue",
    "swatchRed": "China Red",
    "swatchViolet": "Violet",
    "swatchOrange": "Warm Orange",
    "swatchGraphite": "Graphite",
    "themeToggleLabel": "Dark theme",
    "themeToggleLightLabel": "Light theme",
    "footerDescription": "Open-source remote access workbench built with Viva.",
    "projectLinks": "Project links",
    "releasesNav": "Releases",
    "issues": "Issues",
    "noticeLink": "Notices"
  };

  const root = document.documentElement;
  const header = document.querySelector(".site-header");
  const footer = document.querySelector(".site-footer");
  const skipLink = document.querySelector(".skip-link");
  const themeButton = document.querySelector("#theme-toggle");
  const metaTheme = document.querySelector("#meta-theme-color");
  const languageButton = document.querySelector("#language");
  const swatches = [...header.querySelectorAll("[data-accent-choice]")];
  const localizedText = [skipLink, ...header.querySelectorAll("[data-text]"), ...footer.querySelectorAll("[data-text]")];
  const localizedLabels = [...header.querySelectorAll("[data-label]"), ...footer.querySelectorAll("[data-label]")];
  const chineseText = localizedText.map(node => node.textContent);
  const chineseLabels = localizedLabels.map(node => node.getAttribute("aria-label"));

  function readPreference(name) {
    try { return window.localStorage.getItem(name); } catch { return null; }
  }

  function writePreference(name, value) {
    try { window.localStorage.setItem(name, value); } catch {}
  }

  function rewriteLocalizedLinks(isEn) {
    const target = isEn ? "en" : "zh";
    const selector = 'a[href^="/zh/download/"], a[href^="/zh/docs/"], a[href^="/zh/changelog/"], a[href^="/en/download/"], a[href^="/en/docs/"], a[href^="/en/changelog/"]';
    for (const link of document.querySelectorAll(selector)) {
      link.setAttribute("href", link.getAttribute("href").replace(/^\/(zh|en)\//, `/${target}/`));
      if (link.hasAttribute("hreflang")) link.setAttribute("hreflang", isEn ? "en" : "zh-CN");
    }
  }

  function applyLanguage(language) {
    const isEn = language === "en";
    root.dataset.siteLanguage = isEn ? "en" : "zh";
    for (const node of [header, footer, skipLink]) {
      node.lang = isEn ? "en" : "zh-CN";
    }
    localizedText.forEach((node, index) => {
      node.textContent = isEn ? (english[node.dataset.text] ?? chineseText[index]) : chineseText[index];
    });
    localizedLabels.forEach((node, index) => {
      node.setAttribute("aria-label", isEn ? english[node.dataset.label] : chineseLabels[index]);
    });
    rewriteLocalizedLinks(isEn);
    languageButton.textContent = isEn ? "中文" : "EN";
    languageButton.lang = isEn ? "zh-CN" : "en";
    languageButton.setAttribute("aria-label", isEn ? "中文 · 切换到简体中文" : "EN · Switch to English");
    document.dispatchEvent(new Event("pshell-language-change"));
  }

  function applyTheme(theme) {
    const isDark = theme === "dark";
    const isEn = root.dataset.siteLanguage === "en";
    root.dataset.theme = isDark ? "dark" : "light";
    metaTheme.content = isDark ? "#0a101a" : "#f6f8fa";
    themeButton.setAttribute("aria-pressed", String(isDark));
    themeButton.setAttribute("aria-label", isDark
      ? (isEn ? english.themeToggleLightLabel : "浅色主题")
      : (isEn ? english.themeToggleLabel : "深色主题"));
    themeButton.textContent = isDark ? "☀" : "◐";
  }

  function applyAccent(choice) {
    root.dataset.accent = choice;
    for (const button of swatches) {
      const selected = button.dataset.accentChoice === choice;
      button.setAttribute("aria-checked", String(selected));
      button.tabIndex = selected ? 0 : -1;
    }
  }

  function selectAccent(button) {
    const choice = button.dataset.accentChoice;
    applyAccent(choice);
    writePreference("pshell-accent", choice);
  }

  function restorePreferences() {
    const requestedLanguage = new URL(window.location.href).searchParams.get("lang");
    const savedLanguage = readPreference("pshell-language");
    const pathLanguage = window.location.pathname.startsWith("/en/") ? "en"
      : window.location.pathname.startsWith("/zh/") ? "zh" : null;
    applyLanguage(pathLanguage ?? (requestedLanguage === "en" || requestedLanguage === "zh" ? requestedLanguage
      : savedLanguage === "en" || savedLanguage === "zh" ? savedLanguage : "zh"));
    const savedTheme = readPreference("pshell-theme");
    const browserTheme = matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
    applyTheme(savedTheme === "dark" || savedTheme === "light" ? savedTheme : browserTheme);
    const savedAccent = readPreference("pshell-accent");
    applyAccent(swatches.some(button => button.dataset.accentChoice === savedAccent) ? savedAccent : "mint");
  }

  languageButton.addEventListener("click", () => {
    const next = root.dataset.siteLanguage === "en" ? "zh" : "en";
    writePreference("pshell-language", next);
    const resourceMatch = window.location.pathname.match(/^\/(?:zh|en)\/(download|docs|changelog)\/?$/);
    if (resourceMatch) {
      window.location.href = `/${next}/${resourceMatch[1]}/?lang=${next}${window.location.hash}`;
      return;
    }
    const url = new URL(window.location.href);
    url.searchParams.set("lang", next);
    window.history.replaceState(null, "", url);
    applyLanguage(next);
  });

  themeButton.addEventListener("click", () => {
    const next = root.dataset.theme === "dark" ? "light" : "dark";
    applyTheme(next);
    writePreference("pshell-theme", next);
  });

  const offsets = { ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 };
  for (const [index, button] of swatches.entries()) {
    button.addEventListener("click", () => selectAccent(button));
    button.addEventListener("keydown", event => {
      const offset = offsets[event.key];
      if (offset === undefined) return;
      event.preventDefault();
      const next = swatches[(index + offset + swatches.length) % swatches.length];
      selectAccent(next);
      next.focus();
    });
  }

  window.addEventListener("pageshow", event => {
    if (event.persisted) restorePreferences();
  });

  restorePreferences();
  languageButton.hidden = false;
})();
