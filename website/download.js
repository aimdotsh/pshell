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

  const currentOS = downloadPlatform(navigator);
  const card = document.getElementById(`download-${currentOS}`);
  if (card) {
    card.classList.add("is-current-platform");
    card.querySelector(".platform-match").hidden = false;
  }

  // 将当前操作系统的 SHA-256 校验卡片高亮并置顶，减少用户滚动查找。
  const checksumList = document.querySelector(".checksum-commands");
  if (currentOS && checksumList) {
    const activeChecksum = checksumList.querySelector(`li[data-platform="${currentOS}"]`);
    if (activeChecksum) {
      activeChecksum.classList.add("is-current-platform");
      checksumList.prepend(activeChecksum);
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
