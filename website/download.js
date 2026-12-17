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

  const card = document.getElementById(`download-${downloadPlatform(navigator)}`);
  if (card) {
    card.classList.add("is-current-platform");
    card.querySelector(".platform-match").hidden = false;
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
    function update() {
      const option = select.selectedOptions[0];
      command.textContent = row.dataset.command + " " + option.value;
      digest.textContent = option.dataset.sha256;
    }
    for (const option of select.options) {
      packages.set(option.value, () => {
        select.value = option.value;
        update();
      });
    }
    select.hidden = false;
    select.addEventListener("change", update);
    window.addEventListener("pageshow", update);
    update();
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
