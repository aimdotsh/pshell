const english = {
  skip: "Skip to content",
  navLabel: "Site navigation",
  navWorkbench: "Workbench",
  navFeatures: "Capabilities",
  navSecurity: "Security & Local",
  navChangelog: "v0.4.42 Notes",
  navGet: "Download",
  releasePill: "v0.4.42 preview",
  accentPickerLabel: "Choose brand icon color",
  swatchMint: "Mint",
  swatchBlue: "Classic Blue",
  swatchRed: "China Red",
  swatchViolet: "Violet",
  swatchOrange: "Warm Orange",
  swatchGraphite: "Graphite",
  themeToggleLabel: "Dark theme",
  productType: "Open-source desktop workbench",
  heroTitle: "Terminals, files, and remote desktops",
  heroAccent: "One native workbench",
  heroDescription: "Connect to SSH or Mosh hosts, manage files over SFTP, configure tunnels, and open RDP or VNC desktops in one window. The optional AI assistant asks for consent before sharing a remote desktop screenshot.",
  getPshell: "Choose an installer",
  viewSource: "View on GitHub",
  metricsLabel: "Key architecture highlights",
  metricZeroCloud: "cloud sync services",
  metricRDP: "NLA and modern TLS by default for RDP",
  metricAI: "Authorized remote screenshot and input tools",
  metricPlatforms: "Native x64 & ARM64 builds across desktop OSes",
  previewHeading: "Interactive workbench demo",
  previewContext: "Sample sessions",
  previewHosts: "Sample host inventory",
  hosts: "Hosts & Sessions",
  infrastructure: "Linux Infrastructure",
  winGroup: "Internal Desktops",
  previewTabs: "Interactive workbench preview",
  tabTerminal: "SSH / Mosh",
  tabRDP: "RDP Display Levels",
  tabAI: "AI Computer Use",
  tabSFTP: "Hardened SFTP",
  tabForwarding: "Port Forwarding",
  termRoute: "Via bastion-gw jump host · Kitty keyboard protocol",
  clipboardGuardLabel: "Clipboard protection prompt",
  guardBadge: "OSC 52 Guard",
  oscPrompt: "Remote process requested writing 48 B to your local clipboard. Allow?",
  denyBtn: "Deny",
  allowOnceBtn: "Allow once",
  sessionMetaTitle: "Security Posture",
  protocol: "Protocol",
  jump: "Jump Chain",
  hostCert: "Host Certificate",
  hostCertVal: "Cryptographic signature verified",
  vaultKey: "Credential Vault",
  vaultKeyVal: "OS Keychain + AES-256-GCM",
  rdpClipFallback: "Restricted clipboard: automatic scancode typing fallback armed",
  levelsGroupLabel: "Switch display levels",
  levelsLabel: "Display Levels:",
  levelFull: "Full (0–255)",
  levelSoft: "Soft (10–242)",
  levelStudio: "Studio Video (16–235)",
  levelHigh: "High Contrast (28–218)",
  winWindowTitle: "Windows PowerShell · Service Console (win-bastion-04)",
  levelsHintFull: "Browser preview. Try another preset to compare the background and text contrast.",
  levelsHintSoft: "Soft (10–242) reduces the intensity of the sample background.",
  levelsHintStudio: "Studio Video (16–235) makes the sample background nearly white.",
  levelsHintHigh: "High Contrast (28–218) gives the sample text the strongest separation.",
  aiZeroInstall: "Zero remote agent install · Never steals your physical cursor",
  winCertDialogTitle: "IIS TLS Certificate Binding (Port 443)",
  winCertDialogBody: "Current certificate expires in 3 days. Click Rebind Certificate to load the renewed PEM.",
  winRebindBtn: "Rebind Certificate (R)",
  winCancelBtn: "Cancel",
  aiPanelTitle: "AI Assistant · Agent Mode",
  codexIsolated: "Isolated Codex Profile",
  aiUserPrompt: "Inspect the active Windows dialog and complete the port 443 certificate rebinding.",
  disclosureTitle: "🔒 Session Screenshot Consent (DesktopDisclosure)",
  disclosureDesc: "Simulate consent to see sample screenshot sharing and input events. This browser demo uses sample data.",
  approveShotBtn: "Simulate screenshot approval",
  approvedShotBtn: "Reset demo",
  simulationStatus: "Simulation complete. The sample actions are displayed below.",
  traceStep1: "Shared the approved remote desktop screenshot",
  traceStep2: "Clicked the certificate binding button at (642, 318)",
  traceStep3: "Sent Alt+R to the remote desktop",
  thisDevice: "Local Sandboxed Folder",
  sftpLinkSafe: "Unsafe symlink targets blocked",
  localList: "Sample local files",
  remoteList: "Sample remote files",
  fileName: "Name",
  fileSize: "Size / Status",
  sftpDeleteBound: "Delete confirmation bound to displayed path",
  sftpSynced: "Verified · 48.2 MB",
  sftpBlocked: "Unsafe entry filtered",
  forwardingTitle: "Visual Port Forwarding & Loopback Guards",
  forwardGuardBadge: "Dynamic proxies locked to Loopback",
  forwardList: "Sample forwarding rules",
  rule: "Tunnel Rule",
  listen: "Local Listen",
  securityPolicy: "Security Policy",
  status: "Status",
  policyAutoLoopback: "Loopback only · Safe for auto-start",
  policySocksLoopback: "SOCKS5/CONNECT restricted from LAN exposure",
  policyManualExposed: "Non-loopback listener · Manual start required",
  running: "Running",
  manualWait: "Manual start",
  previewCaption: "This demo uses sample sessions. Switch tabs to explore the workbench.",
  featuresEyebrow: "Workbench features",
  featuresTitle: "Connect to and manage remote hosts",
  featuresSubtitle: "A native desktop app rendered with Viva for macOS, Windows, and Linux.",
  f1Title: "SSH / Mosh & 10+ Client Importers",
  f1Desc: "Multi-hop jump hosts, 24-bit color, ligatures, Kitty keyboard protocol and Mosh roaming. Import hosts offline from OpenSSH, Xshell, SecureCRT, FinalShell, Termius, Tabby, WindTerm, MobaXterm or .rdp files.",
  f2Title: "Pure-Go RDP / VNC & Live Display Levels",
  f2Desc: "RDP and VNC support SSH tunnels and client-side display levels. RDP defaults to NLA and TLS 1.2+ with server certificate verification. Restricted RDP clipboard sessions can fall back to keyboard input.",
  f3Title: "Protocol-Level AI Computer Use",
  f3Desc: "With RDP or VNC enabled, the remote machine needs no extra AI agent. You can authorize your selected model to receive remote screenshots. Mouse and keyboard input goes through the remote desktop session.",
  f4Title: "Dual-Pane SFTP & ZMODEM Containment",
  f4Desc: "Side-by-side local and remote browser, transfer queue and built-in editor. Filters traversal entry names, rejects unsafe local download symlinks, and confines MCP rz/sz transfers to approved folders.",
  f5Title: "Visual Tunneling & Exposure Guards",
  f5Desc: "Manage local and remote forwards plus SOCKS5 and HTTP CONNECT. Dynamic proxies listen on loopback. Fixed forwards that allow outside access require manual start.",
  f6Title: "MCP Bridge & Isolated Codex Profile",
  f6Desc: "Make authorized hosts available to Claude Code, Codex, or VS Code through pshell-hosts MCP. Select and copy device codes in the sign-in dialog. pshell uses a separate Codex profile and credentials.",
  localLabel: "Local storage and consent",
  localTitle: "Host settings, credentials, and notes are stored locally",
  localDescription: "pshell stores its data locally without cloud sync. Remote connections and online AI providers use the network. Sharing a remote desktop screenshot with your selected model requires consent for that session.",
  secItem1: "Credential encryption · Passwords and key passphrases use AES-256-GCM. pshell prefers the OS keychain for the master key and warns when it uses a local file.",
  secItem2: "Encrypted backups · Exports use an Argon2id-derived key and a passphrase of at least 12 characters. Existing backups open with their original passphrase.",
  secItem3: "Screenshot consent · Sending remote screenshots requires per-session consent. The app applies redaction rules to tool text. Screenshots can still contain sensitive information.",
  secItem4: "MCP & Redirect Hardening: HTTP MCP rotates bearer tokens on port/toggle changes and blocks critical-risk calls; model requests guard against cross-origin redirect leaks.",
  storageData: "Settings & Notes",
  storageDataValue: "Local SQLite and data directory",
  storageCloud: "Cloud Settings Sync",
  storageCloudValue: "Removed",
  storageCredentials: "Vault Encryption",
  storageBackups: "Portable Backup",
  storageBackupsValue: "Argon2id sealed file (≥12 chars)",
  storageRDP: "RDP defaults",
  storageRDPValue: "Cert check · NLA + TLS 1.2+ · Opt-in clipboard",
  storageUpdates: "Update Policy",
  storageUpdatesValue: "Manual install with SHA-256 verification",
  changelogEyebrow: "Preview release notes",
  changelogTitle: "What’s new in pshell v0.4.42",
  changelogSubtitle: "This release improves connection security, AI screenshot consent, and CLI sign-in.",
  logTagAI: "AI Assistant · CLI · MCP",
  logAI1: "Isolated Codex sign-in · pshell uses a dedicated CODEX_HOME. Sign in again within pshell after upgrading.",
  logAI2: "Copy CLI sign-in details · Select a sign-in link or device code and copy it with the keyboard shortcut or button.",
  logAI3: "Screenshot Consent & Action Preservation: Added per-session DesktopDisclosure prompts, and preserved completed mouse/keyboard summaries even if follow-up capture fails.",
  logAI4: "No Mid-Run Escalation & MCP Guards: Locked risk gates during active runs, redacted tool outputs before storage, rotated HTTP MCP tokens, and confined rz/sz to approved folders.",
  logTagDesktop: "RDP · VNC Remote Desktop",
  logRDP1: "Remote desktop connections · RDP defaults to NLA and TLS 1.2+ with server certificate verification. VNC connections configured with a password reject unauthenticated sessions.",
  logRDP2: "Clipboard Timeout Fallback & Opt-In: New desktop hosts require opt-in clipboard sharing; timed-out RDP paste acknowledgements cleanly fall back or surface actionable errors.",
  logRDP3: "Channel limits · Caps virtual-channel reassembly size and inbound clipboard file lists.",
  logTagNet: "SSH · SFTP · Tunnels · Privacy",
  logNet1: "Triple SFTP Guards: Filtered unsafe remote entry names, rejected out-of-tree local download symlinks, and bound delete confirmations to the displayed folder path.",
  logNet2: "SSH Cert Validation & OSC 52 Prompt: Validated SSH host certificates before trust prompts and required confirmation for remote OSC 52 clipboard writes.",
  logNet3: "Cloud sync and forwarding · Gist, S3, and WebDAV sync were removed. Dynamic proxies listen on loopback and exposed fixed forwards require a manual start.",
  downloadEyebrow: "Built on GitHub Actions",
  downloadTitle: "Download pshell v0.4.42 preview",
  getDescription: "Choose a package for your operating system and processor. These preview packages are unsigned. Verify the download against SHA256SUMS.",
  recommendedForYou: "Your operating system",
  macPackage: "Choose ARM64 for Apple silicon or x64 for Intel Macs.",
  windowsPackage: "Installers (EXE) and portable builds (ZIP) are available for x64 and ARM64.",
  winSetup: "Installer (.exe)",
  winZip: "Portable (.zip)",
  linuxPackage: "Use DEB for Debian or Ubuntu, or choose the tar.gz archive.",
  buildCardTitle: "Build the macOS package from source",
  copy: "Copy",
  verifyCardTitle: "Verify package SHA-256 checksum",
  viewReleases: "All packages and release notes",
  buildGuide: "Release & Verification Docs",
  footerDescription: "Open-source remote access workbench built with Viva.",
  projectLinks: "Project links",
  releasesNav: "Releases",
  issues: "Issues",
  noticeLink: "Notices"
};

const htmlNodes = new Set(["secItem1", "secItem2", "secItem3", "secItem4", "logAI1", "logAI2", "logAI3", "logAI4", "logRDP1", "logRDP2", "logRDP3", "logNet1", "logNet2", "logNet3"]);

const languageButton = document.querySelector("#language");
const themeButton = document.querySelector("#theme-toggle");
const metaTheme = document.querySelector("#meta-theme-color");
const copyStatus = document.querySelector("#copy-status");
const textNodes = [...document.querySelectorAll("[data-text]")];
const labelNodes = [...document.querySelectorAll("[data-label]")];
const chineseContent = new Map(textNodes.map(node => [node, htmlNodes.has(node.dataset.text) ? node.innerHTML : node.textContent]));
const chineseLabels = new Map(labelNodes.map(node => [node, node.getAttribute("aria-label")]));
const zhTitle = document.title;
const descriptionMeta = document.querySelector('meta[name="description"]');
const zhDescription = descriptionMeta.content;

let language = "zh";
let activeLevel = "full";
let shotApproved = false;

const levelHintsZh = {
  full: document.querySelector("#levels-live-note").textContent,
  soft: "柔和 (10–242) · 示例背景减淡。",
  studio: "视频色阶 (16–235) · 示例背景接近纯白。",
  high: "高对比 (28–218) · 示例文字与背景的对比最明显。"
};

const levelHintsEn = {
  full: english.levelsHintFull,
  soft: english.levelsHintSoft,
  studio: english.levelsHintStudio,
  high: english.levelsHintHigh
};

function detectClientOS() {
  const ua = navigator.userAgent.toLowerCase();
  const platform = (navigator.userAgentData?.platform || navigator.platform || "").toLowerCase();
  if (navigator.userAgentData?.mobile || /android|iphone|ipad|ipod/.test(ua)) return null;
  if (platform === "macintel" && navigator.maxTouchPoints > 1) return null;
  if (platform.includes("mac") || ua.includes("macintosh")) return "mac";
  if (platform.includes("win") || ua.includes("windows")) return "windows";
  if (platform.includes("linux") || ua.includes("linux")) return "linux";
  return null;
}

function updateDownloadLink() {
  const os = detectClientOS();
  for (const card of document.querySelectorAll("[data-os-card]")) {
    const match = card.dataset.osCard === os;
    card.classList.toggle("recommended", match);
    card.querySelector(".os-rec-badge").hidden = !match;
  }
  document.querySelector("#smart-download-btn").href = os ? `#download-${os}` : "#download";
}

function updateDynamicText() {
  const liveNote = document.querySelector("#levels-live-note");
  if (liveNote) {
    liveNote.textContent = language === "en" ? levelHintsEn[activeLevel] : levelHintsZh[activeLevel];
  }
  const approveBtn = document.querySelector("#approve-shot-btn");
  if (approveBtn && shotApproved) {
    approveBtn.textContent = language === "en" ? english.approvedShotBtn : "重置演示";
  }
}

function applyLanguage(next) {
  language = next === "en" ? "en" : "zh";
  const isEn = language === "en";
  document.documentElement.lang = isEn ? "en" : "zh-CN";
  document.title = isEn ? "pshell · Native terminal and remote access workbench" : zhTitle;
  descriptionMeta.content = isEn
    ? "Open-source native remote access workbench for macOS, Windows, and Linux with SSH, Mosh, SFTP, tunneling, RDP, VNC, and optional AI assistance."
    : zhDescription;

  for (const node of textNodes) {
    const key = node.dataset.text;
    if (isEn) {
      node.textContent = english[key] ?? node.textContent;
    } else if (htmlNodes.has(key)) {
      node.innerHTML = chineseContent.get(node);
    } else {
      node.textContent = chineseContent.get(node);
    }
  }
  for (const node of labelNodes) {
    node.setAttribute("aria-label", isEn ? english[node.dataset.label] : chineseLabels.get(node));
  }
  languageButton.textContent = isEn ? "中文" : "EN";
  languageButton.lang = isEn ? "zh-CN" : "en";
  languageButton.setAttribute("aria-label", isEn ? "中文 · 切换到简体中文" : "EN · Switch to English");
  updateDynamicText();
}

function preferredLanguage() {
  try {
    const fromURL = new URL(window.location.href).searchParams.get("lang");
    if (fromURL === "en" || fromURL === "zh") return fromURL;
    return window.localStorage.getItem("pshell-language") || "zh";
  } catch {
    return "zh";
  }
}

languageButton.addEventListener("click", () => {
  const next = language === "zh" ? "en" : "zh";
  applyLanguage(next);
  try {
    window.localStorage.setItem("pshell-language", next);
    const url = new URL(window.location.href);
    url.searchParams.set("lang", next);
    window.history.replaceState(null, "", url);
  } catch {}
});

/* Theme & 6-Color Brand Accent Switcher */
function applyTheme(theme) {
  const resolved = theme === "dark" ? "dark" : "light";
  document.documentElement.dataset.theme = resolved;
  if (metaTheme) metaTheme.content = resolved === "dark" ? "#0a101a" : "#f6f8fa";
  themeButton.setAttribute("aria-pressed", String(resolved === "dark"));
  themeButton.textContent = resolved === "dark" ? "☀" : "◐";
}

const initialTheme = (() => {
  try {
    const saved = window.localStorage.getItem("pshell-theme");
    if (saved === "dark" || saved === "light") return saved;
  } catch {}
  return window.matchMedia?.("(prefers-color-scheme: dark)").matches ? "dark" : "light";
})();
applyTheme(initialTheme);

themeButton.addEventListener("click", () => {
  const next = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
  applyTheme(next);
  try { window.localStorage.setItem("pshell-theme", next); } catch {}
});

const swatches = [...document.querySelectorAll("[data-accent-choice]")];
function applyAccent(choice) {
  document.documentElement.dataset.accent = choice;
  for (const btn of swatches) {
    const selected = btn.dataset.accentChoice === choice;
    btn.setAttribute("aria-checked", String(selected));
    btn.tabIndex = selected ? 0 : -1;
  }
}
try {
  const savedAccent = window.localStorage.getItem("pshell-accent");
  if (savedAccent && swatches.some(b => b.dataset.accentChoice === savedAccent)) {
    applyAccent(savedAccent);
  }
} catch {}
function selectAccent(button) {
  const choice = button.dataset.accentChoice;
  applyAccent(choice);
  try { window.localStorage.setItem("pshell-accent", choice); } catch {}
}

for (const button of swatches) {
  button.addEventListener("click", () => selectAccent(button));
  button.addEventListener("keydown", event => {
    const offsets = { ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 };
    const offset = offsets[event.key];
    if (offset === undefined) return;
    event.preventDefault();
    const index = swatches.indexOf(button);
    const next = swatches[(index + offset + swatches.length) % swatches.length];
    selectAccent(next);
    next.focus();
  });
}

/* Workbench Tabs & Sidebar Host Binding */
const tabs = [...document.querySelectorAll('[role="tab"]')];
const hostButtons = [...document.querySelectorAll(".host[data-target-tab]")];

function selectTab(activeTab) {
  for (const tab of tabs) {
    const selected = tab === activeTab;
    tab.setAttribute("aria-selected", String(selected));
    tab.tabIndex = selected ? 0 : -1;
    const panel = document.getElementById(tab.getAttribute("aria-controls"));
    if (panel) panel.hidden = !selected;
  }
  for (const host of hostButtons) {
    host.classList.toggle("selected-host", host.dataset.targetTab === activeTab.id);
  }
}

for (const tab of tabs) {
  tab.addEventListener("click", () => selectTab(tab));
  tab.addEventListener("keydown", event => {
    const index = tabs.indexOf(tab);
    let next;
    switch (event.key) {
      case "ArrowLeft": next = (index - 1 + tabs.length) % tabs.length; break;
      case "ArrowRight": next = (index + 1) % tabs.length; break;
      case "Home": next = 0; break;
      case "End": next = tabs.length - 1; break;
      default: return;
    }
    event.preventDefault();
    selectTab(tabs[next]);
    tabs[next].focus();
  });
}

for (const host of hostButtons) {
  host.addEventListener("click", () => {
    const target = document.getElementById(host.dataset.targetTab);
    if (target) selectTab(target);
  });
}

/* RDP Display Levels Interactive Demo */
const rdpScreen = document.querySelector("#rdp-screen");
const levelButtons = [...document.querySelectorAll(".level-btn")];
for (const btn of levelButtons) {
  btn.addEventListener("click", () => {
    activeLevel = btn.dataset.level;
    if (rdpScreen) rdpScreen.dataset.displayLevel = activeLevel;
    for (const button of levelButtons) {
      button.setAttribute("aria-pressed", String(button === btn));
    }
    updateDynamicText();
  });
}

/* AI Screenshot Disclosure Interactive Demo */
const approveShotBtn = document.querySelector("#approve-shot-btn");
const crosshair = document.querySelector("#ai-crosshair");
const aiTrace = document.querySelector("#ai-trace-log");
const aiDemoStatus = document.querySelector("#ai-demo-status");
if (approveShotBtn) {
  approveShotBtn.addEventListener("click", () => {
    shotApproved = !shotApproved;
    approveShotBtn.classList.toggle("approved", shotApproved);
    approveShotBtn.setAttribute("aria-expanded", String(shotApproved));
    crosshair.hidden = !shotApproved;
    aiTrace.hidden = !shotApproved;
    aiDemoStatus.textContent = shotApproved
      ? (language === "en" ? english.simulationStatus : "演示完成。下方显示操作示例。")
      : "";
    if (!shotApproved) {
      approveShotBtn.textContent = language === "en" ? english.approveShotBtn : chineseContent.get(approveShotBtn);
    } else {
      updateDynamicText();
    }
  });
}

/* Copy Buttons */
for (const btn of document.querySelectorAll("[data-copy-target]")) {
  btn.addEventListener("click", async () => {
    const codeNode = document.getElementById(btn.dataset.copyTarget);
    if (!codeNode) return;
    const isEn = language === "en";
    try {
      await navigator.clipboard.writeText(codeNode.textContent);
      btn.textContent = isEn ? "Copied ✓" : "已复制 ✓";
      copyStatus.textContent = isEn ? "Command copied to clipboard." : "命令已复制到剪贴板。";
    } catch {
      const range = document.createRange();
      range.selectNodeContents(codeNode);
      const sel = window.getSelection();
      sel?.removeAllRanges();
      sel?.addRange(range);
      btn.textContent = isEn ? "Selected" : "已选中";
      copyStatus.textContent = isEn ? "Command selected. Use your system copy shortcut." : "已选中命令，请使用系统复制快捷键。";
    }
    window.setTimeout(() => {
      btn.textContent = language === "en" ? english.copy : chineseContent.get(btn);
      copyStatus.textContent = "";
    }, 2200);
  });
}

updateDownloadLink();
applyLanguage(preferredLanguage());
languageButton.hidden = false;
