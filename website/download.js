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

  // A changelog deep link should reveal the selected version without hiding
  // the default platform cards or breaking native details interaction.
  function revealVersion() {
    const entry = document.getElementById(location.hash.slice(1));
    if (entry?.matches("details.release-download")) entry.open = true;
  }
  revealVersion();
  window.addEventListener("hashchange", revealVersion);

  const copiedLabel = document.documentElement.lang.startsWith("en") ? "Copied" : "已复制";
  document.querySelectorAll(".code-copy").forEach((button) => {
    const label = button.textContent;
    button.addEventListener("click", async () => {
      const text = button.dataset.copy || "";
      try {
        await navigator.clipboard.writeText(text);
      } catch {
        const area = document.createElement("textarea");
        area.value = text;
        document.body.append(area);
        area.select();
        document.execCommand("copy");
        area.remove();
      }
      button.textContent = copiedLabel;
      setTimeout(() => { button.textContent = label; }, 1600);
    });
  });
})();
