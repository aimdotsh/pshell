(() => {
  function downloadPlatform({ userAgentData, userAgent, platform, maxTouchPoints }) {
    const browserInfo = `${platform} ${userAgent}`;
    if (userAgentData?.mobile || /\b(Android|iPhone|iPad|iPod|CrOS)\b/i.test(browserInfo)) return;
    // iPadOS desktop mode can report MacIntel and a macOS user agent.
    if (platform === "MacIntel" && maxTouchPoints > 1) return;

    const reportedOS = userAgentData?.platform?.toLowerCase();
    if (reportedOS && reportedOS !== "unknown") {
      return new Map([["macos", "mac"], ["windows", "windows"], ["linux", "linux"]]).get(reportedOS);
    }
    if (/\bMac(?:Intel|PPC|intosh| OS X)\b/i.test(browserInfo)) return "mac";
    if (/\bWin(?:32|64|dows)\b/i.test(browserInfo)) return "windows";
    if (/\bLinux\b/i.test(browserInfo)) return "linux";
  }

  const links = [...document.querySelectorAll(".platform-nav a")];
  const checksums = [...document.querySelectorAll(".checksum-commands li")];
  const macNotes = document.querySelectorAll(".mac-advice, #macos-build, #macos-title");
  const packageNotes = document.querySelector('section[aria-labelledby="install-title"]');
  const verify = document.querySelector('section[aria-labelledby="verify-title"]');
  const currentOS = downloadPlatform(navigator);
  const detected = links.find(link => link.dataset.platform === currentOS);
  if (detected) detected.querySelector(".platform-match").hidden = false;

  function showChecksums(platform) {
    for (const row of checksums) row.hidden = row.dataset.platform !== platform;
    verify.hidden = checksums.every(row => row.hidden);
    for (const note of verify.querySelectorAll("[data-for]")) note.hidden = note.dataset.for !== platform;
  }

  function selectPlatform(active) {
    for (const link of links) {
      const panel = document.getElementById(link.hash.slice(1));
      panel.hidden = active !== link;
      if (active === link) link.setAttribute("aria-current", "true");
      else link.removeAttribute("aria-current");
    }
    const platform = active.dataset.platform;
    for (const note of macNotes) note.hidden = platform !== "mac";
    packageNotes.hidden = !["windows", "linux"].includes(platform);
    for (const note of packageNotes.querySelectorAll("[data-for]")) note.hidden = note.dataset.for !== platform;
    showChecksums(platform);
  }

  // Keep the selector in view on direct links. Without JS anchors still work,
  // and every platform and checksum remains on the page.
  if (links.length) {
    const findPlatform = key => links.find(link => link.dataset.platform === key);
    const initial = detected || links[0];
    function followLink() {
      const target = links.find(link => link.hash === location.hash);
      if (target) selectPlatform(target);
      else if (location.hash.startsWith("#macos-")) selectPlatform(findPlatform("mac"));
      else if (location.hash === "#install-title" && packageNotes.hidden) selectPlatform(findPlatform("windows"));
      else if (!location.hash || (location.hash === "#verify-title" && verify.hidden)) selectPlatform(initial);
    }
    selectPlatform(initial);
    followLink();
    window.addEventListener("hashchange", followLink);
    for (const link of links) {
      link.addEventListener("click", event => {
        if (event.button || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        selectPlatform(link);
        history.replaceState(null, "", link.hash);
      });
    }
  }

  // Open linked instructions or archived releases, including a repeat click
  // after the reader collapsed the section without changing the URL.
  function reveal(hash) {
    const entry = document.getElementById(hash.slice(1));
    if (entry?.matches("details")) entry.open = true;
  }
  reveal(location.hash);
  window.addEventListener("hashchange", () => reveal(location.hash));
  document.querySelectorAll('a[href^="#"]').forEach(link => {
    link.addEventListener("click", () => reveal(link.hash));
  });

  const packages = new Map();
  for (const row of document.querySelectorAll(".checksum-commands li")) {
    const select = row.querySelector("select");
    const [command, digest] = row.querySelectorAll("code");
    function update(highlight = false) {
      const option = select.selectedOptions[0];
      command.textContent = row.dataset.command + " " + option.value;
      digest.textContent = option.dataset.sha256;
      if (highlight) {
        // 切换安装包后触发一次鲜艳高亮动效，让用户明确感知 SHA-256 已更新。
        row.classList.remove("is-updated");
        void row.offsetWidth;
        row.classList.add("is-updated");
        clearTimeout(row._flashTimer);
        row._flashTimer = setTimeout(() => row.classList.remove("is-updated"), 1600);
      }
    }
    for (const option of select.options) {
      packages.set(option.value, () => {
        showChecksums(row.dataset.platform);
        select.value = option.value;
        update(true);
        row.classList.add("is-selected-file");
        clearTimeout(row._syncTimer);
        row._syncTimer = setTimeout(() => row.classList.remove("is-selected-file"), 4000);
      });
    }
    select.hidden = false;
    select.addEventListener("change", () => update(true));
    window.addEventListener("pageshow", () => update(false));
    update(false);
  }
  document.querySelectorAll(".package-choices a").forEach(link => {
    const choose = packages.get(link.pathname.split("/").pop());
    if (choose) link.addEventListener("click", choose);
  });

  const english = document.documentElement.lang.startsWith("en");
  const copiedLabel = english ? "Copied" : "已复制";
  document.querySelectorAll(".code-copy").forEach((button) => {
    const label = button.textContent;
    button.addEventListener("click", async () => {
      const text = button.dataset.copy ?? button.closest(".code-block").querySelector("code").textContent;
      let copied = false;
      try {
        await navigator.clipboard.writeText(text);
        copied = true;
      } catch {
        const area = document.createElement("textarea");
        area.value = text;
        document.body.append(area);
        area.select();
        try {
          copied = document.execCommand("copy");
        } finally {
          area.remove();
        }
      }
      button.textContent = copied ? copiedLabel : (english ? "Copy failed" : "复制失败");
      setTimeout(() => { button.textContent = label; }, 1600);
    });
  });
})();
