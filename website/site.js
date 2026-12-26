const english = {
  navDocs: "Docs",
  navChangelog: "Changelog",
  navGet: "Download",
  productType: "Open-source desktop workbench",
  heroTitle: "Terminals, files, and remote desktops",
  heroAccent: "One native workbench",
  heroDescription: "Connect to SSH or Mosh hosts, manage files over SFTP, configure tunnels, and open RDP or VNC desktops in one window. The macOS app adds on-device text recognition for the AI assistant.",
  getPshell: "Choose an installer",
  viewSource: "View on GitHub",
  metricsLabel: "Key architecture highlights",
  metricZeroCloud: "cloud sync services",
  metricRDP: "NLA and modern TLS by default for RDP",
  metricAI: "Local OCR by default on macOS & Windows",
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
  tabAI: "AI Desktop Controls",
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
  aiZeroInstall: "No remote software to install",
  connectionDialogTitle: "Connection Settings",
  connectionDialogBody: "Open the details to see the current session's display settings.",
  viewDetailsBtn: "View Details",
  winCancelBtn: "Cancel",
  connectionResult: "Connection Details · Display resolution 1920×1080",
  aiPanelTitle: "AI Assistant · Agent Mode",
  localOCRBadge: "Local OCR on macOS & Windows",
  aiUserPrompt: "Open the connection details for this session.",
  disclosureTitle: "Approve sharing recognized text",
  disclosureDesc: "Simulate approval to see how the assistant finds the button by text and checks the result.",
  approveTextBtn: "Simulate text sharing approval",
  resetOCRDemo: "Reset demo",
  simulationStatus: "The sample OCR actions are displayed below.",
  traceStep1: "Read View Details and returned the text and its reference",
  traceStep2: "Checked the button's position, clicked it, and confirmed that Connection Details appeared",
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
  f1Title: "SSH / Mosh, Containers & Importers",
  f1Desc: "Multi-hop jumps, Mosh roaming, command output folding, Docker / Podman browsing over SSH, and built-in TOTP codes. Import hosts offline from ~/.ssh/config, Excel sheets, Xshell, SecureCRT, FinalShell, and 10+ clients.",
  f2Title: "Pure-Go RDP / VNC, AVC444 & One-Click OTP",
  f2Desc: "RDP supports H.264 (AVC420 / AVC444 4:4:4 text) decoding, 32-bit bitmap mode, live display levels and one-click OTP entry. The toolbar names keyboard ownership, supports tab-menu input switching or Mac Caps Lock mapping, and enables NLA + TLS 1.2+ checks by default.",
  f3Title: "AI Desktop Overlay & Local OCR",
  f3Desc: "The AI assistant opens as an overlay drawer on remote desktops without renegotiating resolution. macOS (Vision) and Windows (Windows.Media.Ocr) read screen text locally offline by default, with IME-safe typing and shortcut isolation for nested mstsc sessions.",
  f4Title: "Dual-Pane SFTP & ZMODEM Containment",
  f4Desc: "Side-by-side local and remote browser, transfer queue and built-in editor. Filters traversal entry names, rejects unsafe local download symlinks, and confines MCP rz/sz transfers to approved folders.",
  f5Title: "Visual Tunneling & Exposure Guards",
  f5Desc: "Local and remote forwards distinguish hosts at the same address behind different bastions. SOCKS5 and HTTP CONNECT are supported. Dynamic proxies listen on loopback. Fixed forwards that allow outside access require manual start.",
  f6Title: "Detached Windows, MCP & Local Profiles",
  f6Desc: "Detach command history and resource monitoring into native windows with full-interface zoom. Isolate local profiles with independent locks and bridge authorized hosts to Claude Code, Codex, or VS Code via pshell-hosts MCP.",
  localLabel: "Local storage and consent",
  localTitle: "Host settings, credentials, and notes are stored locally",
  localDescription: "pshell stores settings on your device. Remote connections and online AI providers use the network. The macOS app reads remote desktop text locally and sends the recognized text to your selected model after you approve.",
  secItem1: "Credential encryption · Passwords and key passphrases use AES-256-GCM. pshell prefers the OS keychain for the master key and warns when it uses a local file.",
  secItem2: "Encrypted backups · Exports use an Argon2id-derived key and a passphrase of at least 12 characters. Existing backups open with their original passphrase.",
  secItem3: "Desktop sharing consent. Confirm the session and recipient before sharing recognized text or screenshots. Approval only covers the current request.",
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
  releaseCtaEyebrow: "Latest Stable Release · Apache-2.0 Open Source",
  changelogTitle: "pshell v0.5.35 stable",
  changelogSubtitle: "Add RDP AVC444/v2 4:4:4 text decoding and 32-bit bitmap mode, open the AI assistant as an overlay without resizing remote desktops, confirm incoming RDP files separately and show keyboard ownership on the bar.",
};

const htmlNodes = new Set(["secItem1", "secItem2", "secItem3", "secItem4", "logAI1", "logAI2", "logAI3", "logAI4", "logRDP1", "logRDP2", "logRDP3", "logNet1", "logNet2", "logNet3"]);

const textNodes = [...document.querySelectorAll("main [data-text]")];
const labelNodes = [...document.querySelectorAll("main [data-label]")];
const chineseContent = new Map(textNodes.map(node => [node, htmlNodes.has(node.dataset.text) ? node.innerHTML : node.textContent]));
const chineseLabels = new Map(labelNodes.map(node => [node, node.getAttribute("aria-label")]));
const zhTitle = document.title;
const descriptionMeta = document.querySelector('meta[name="description"]');
const zhDescription = descriptionMeta.content;

let language = "zh";
let activeLevel = "full";
let ocrDemoExpanded = false;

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
  const lang = document.documentElement.dataset.siteLanguage === "en" ? "en" : "zh";
  document.querySelector("#smart-download-btn").href = os ? `/${lang}/download/#download-${os}` : `/${lang}/download/`;
}

function updateDynamicText() {
  const liveNote = document.querySelector("#levels-live-note");
  if (liveNote) {
    liveNote.textContent = language === "en" ? levelHintsEn[activeLevel] : levelHintsZh[activeLevel];
  }
  const approveBtn = document.querySelector("#approve-text-btn");
  if (approveBtn) {
    approveBtn.textContent = ocrDemoExpanded
      ? (language === "en" ? english.resetOCRDemo : "重置演示")
      : (language === "en" ? english.approveTextBtn : chineseContent.get(approveBtn));
    document.querySelector("#ai-demo-status").textContent = ocrDemoExpanded
      ? (language === "en" ? english.simulationStatus : "下方显示本地 OCR 操作示例。")
      : "";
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
  updateDynamicText();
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

/* Local OCR Interactive Demo */
const approveTextBtn = document.querySelector("#approve-text-btn");
const aiTargetBtn = document.querySelector("#ai-target-btn");
const aiDemoResult = document.querySelector("#ai-demo-result");
const aiTrace = document.querySelector("#ai-trace-log");
approveTextBtn.addEventListener("click", () => {
  ocrDemoExpanded = !ocrDemoExpanded;
  approveTextBtn.setAttribute("aria-expanded", String(ocrDemoExpanded));
  aiTargetBtn.toggleAttribute("data-recognized", ocrDemoExpanded);
  aiDemoResult.hidden = !ocrDemoExpanded;
  aiTrace.hidden = !ocrDemoExpanded;
  updateDynamicText();
});

updateDownloadLink();
applyLanguage(document.documentElement.dataset.siteLanguage);
document.addEventListener("pshell-language-change", () => {
  applyLanguage(document.documentElement.dataset.siteLanguage);
  updateDownloadLink();
});
