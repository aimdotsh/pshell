const english = {
  skip: "Skip to content",
  navLabel: "Site navigation",
  navWorkbench: "Workbench",
  navFeatures: "Capabilities",
  navSecurity: "Security & Local",
  navChangelog: "v0.4.42 Notes",
  navGet: "Download",
  accentPickerLabel: "Choose brand icon color",
  swatchMint: "Mint",
  swatchBlue: "Classic Blue",
  swatchRed: "China Red",
  swatchViolet: "Violet",
  swatchOrange: "Warm Orange",
  swatchGraphite: "Graphite",
  themeToggleLabel: "Toggle dark or light theme",
  productType: "Pixel × Pilot × Private · Viva GPU-Native · 100% Local-First",
  heroTitle: "Beyond the Shell —",
  heroAccent: "From PTY Streams to Pixel-Level AI",
  heroDescription: "Modest in name, boundless in reach. In one zero-Electron GPU-native window, pshell commands SSH/Mosh streams, dual-pane SFTP, hardened tunnels, pure-Go RDP/VNC live display levels, and zero-install protocol-level AI Computer Use.",
  getPshell: "Download pshell v0.4.42",
  viewSource: "View on GitHub",
  metricsLabel: "Key architecture highlights",
  metricZeroCloud: "Cloud sync or background telemetry calls",
  metricRDP: "Default NLA/TLS RDP & live display levels",
  metricAI: "Protocol-level desktop disclosure & mouse/key control",
  metricPlatforms: "Native x64 & ARM64 builds across desktop OSes",
  previewContext: "Local AES-256 Vault · Offline Mode Locked",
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
  levelsHintFull: "Showing raw 0–255 Full range: click Studio Video (16–235) or High Contrast (28–218) above to remap pixel levels live on the client without reconnecting.",
  levelsHintSoft: "Soft (10–242) applied: gently trims near-white background glare while keeping mid-tones smooth.",
  levelsHintStudio: "Studio Video (16–235) applied: cleanly clamps faint background patterns to pure white and sharpens text legibility—also ideal for clean AI OCR.",
  levelsHintHigh: "High Contrast (28–218) applied: maximum foreground-background separation for washed-out remote desktop feeds.",
  aiZeroInstall: "Zero remote agent install · Never steals your physical cursor",
  winCertDialogTitle: "IIS TLS Certificate Binding (Port 443)",
  winCertDialogBody: "Current certificate expires in 3 days. Click Rebind Certificate to load the renewed PEM.",
  winRebindBtn: "Rebind Certificate (R)",
  winCancelBtn: "Cancel",
  aiPanelTitle: "AI Assistant · Agent Mode",
  codexIsolated: "Isolated Codex Profile",
  aiUserPrompt: "Inspect the active Windows dialog and complete the port 443 certificate rebinding.",
  disclosureTitle: "🔒 Session Screenshot Consent (DesktopDisclosure)",
  disclosureDesc: "Allow sharing remote desktop screenshots of 'win-ops-agent' with your selected vision model for this request? Secrets in tool outputs are automatically redacted.",
  approveShotBtn: "Approve session capture & simulate action",
  approvedShotBtn: "✓ Capture approved · Action executed in background",
  traceStep1: "Mapped 1280×720 → 1920×1080 coordinates; secrets auto-redacted",
  traceStep2: "Injected left click at (642, 318); action result preserved even if follow-up shot lags",
  traceStep3: "Sent Alt+R confirmation over virtual channel",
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
  previewCaption: "Interactive native workbench preview · Click any tab or display-level preset above to try it live",
  featuresEyebrow: "Full-Stack Remote Access · Zero Browser Bloat",
  featuresTitle: "Six hardened modules engineered for production & internal infrastructure",
  featuresSubtitle: "Built on the Viva GPU renderer and pure-Go protocol stacks for instant startup and a fraction of Electron memory usage.",
  f1Title: "SSH / Mosh & 10+ Client Importers",
  f1Desc: "Multi-hop jump hosts, 24-bit color, ligatures, Kitty keyboard protocol and Mosh roaming. Import hosts offline from OpenSSH, Xshell, SecureCRT, FinalShell, Termius, Tabby, WindTerm, MobaXterm or .rdp files.",
  f2Title: "Pure-Go RDP / VNC & Live Display Levels",
  f2Desc: "Built-in SSH tunneling, default NLA + TLS 1.2+ certificate verification, live 0–255 / 10–242 / 16–235 / 28–218 display-level remapping, and automatic keyboard-typing fallback when server clipboard channels are disabled.",
  f3Title: "Protocol-Level AI Computer Use",
  f3Desc: "No Python or agent needed on the remote Windows/Linux host. AI inspects local framebuffer snapshots and injects virtual mouse/keyboard events in the background without moving your physical cursor.",
  f4Title: "Dual-Pane SFTP & ZMODEM Containment",
  f4Desc: "Side-by-side local and remote browser, transfer queue and built-in editor. Filters traversal entry names, rejects unsafe local download symlinks, and confines MCP rz/sz transfers to approved folders.",
  f5Title: "Visual Tunneling & Exposure Guards",
  f5Desc: "Manage local, remote, SOCKS5 and HTTP CONNECT tunnels in one view. Dynamic proxies bind strictly to loopback, while non-loopback listeners require explicit manual start.",
  f6Title: "MCP Bridge & Isolated Codex Profile",
  f6Desc: "Expose selected hosts via pshell-hosts MCP to Claude Code, Codex or VS Code. Copy device codes directly from the sign-in dialog while keeping an isolated CODEX_HOME under pshell data.",
  compareTitle: "Why protocol-level remote desktop AI stands apart in enterprise networks",
  compareSubtitle: "Unlike local screen clickers or shell-only AI terminals, pshell closes the loop inside the RDP/VNC client protocol like a software AI-KVM.",
  colCapability: "Operational Dimension",
  colGuiAgent: "Local GUI Agents (UI-TARS, etc.)",
  colTermAI: "Traditional AI Terminals",
  rowZeroInstall: "Air-gapped / locked-down Windows server",
  yesZeroInstall: "✓ Native support (100% zero remote install)",
  noNeedInstall: "✗ Needs runtime on target or hijacks host screen",
  noGui: "✗ SSH shell only; blind to GUI apps",
  rowCursor: "Background execution without stealing cursor",
  yesBgInject: "✓ Virtual-channel input; keep using your Mac/PC",
  noStealMouse: "✗ Moves your physical OS mouse pointer",
  rowRestricted: "Disabled clipboard & noisy background overlays",
  yesLevelsFallback: "✓ Live display-level cleanup + scancode typing fallback",
  noLevels: "✗ OCR degraded by overlays; paste blocked",
  rowPrivacyGate: "Screenshot disclosure & secret redaction gates",
  yesGate: "✓ Per-session disclosure consent + auto Redact",
  partialGate: "△ Full-desktop capture without session scoping",
  termGateOnly: "△ Shell command approval only",
  localLabel: "Zero-Cloud Architecture · Source-Level Offline Privacy",
  localTitle: "Your hosts, keys and ops notes stay strictly on your machine",
  localDescription: "Cloud settings sync (Gist / WebDAV / S3), background auto-updaters and remote completion fetches have been removed at the source level. pshell makes zero network connections except to the servers and AI endpoints you explicitly invoke.",
  secItem1: "Hardware-backed Vault: Passwords and key passphrases are encrypted with AES-256-GCM under your OS keychain, with explicit warnings if file-backed keys are used.",
  secItem2: "Strong Encrypted Backups: Export portable Argon2id-sealed archives (12+ character minimum on new exports; backward-compatible with existing backups).",
  secItem3: "Minimal AI Disclosure: Remote desktop screenshots require explicit per-session consent, and private keys, tokens and passwords are redacted before leaving the tool layer.",
  secItem4: "MCP & Redirect Hardening: HTTP MCP rotates bearer tokens on port/toggle changes and blocks critical-risk calls; model requests guard against cross-origin redirect leaks.",
  storageData: "Settings & Notes",
  storageDataValue: "100% Local SQLite & Data Dir",
  storageCloud: "Cloud Settings Sync",
  storageCloudValue: "Removed at source (zero background jobs)",
  storageCredentials: "Vault Encryption",
  storageBackups: "Portable Backup",
  storageBackupsValue: "Argon2id sealed file (≥12 chars)",
  storageRDP: "RDP / VNC Baseline",
  storageRDPValue: "Cert check · NLA + TLS 1.2+ · Opt-in clipboard",
  storageUpdates: "Update Policy",
  storageUpdatesValue: "Manual install + SHA256SUMS",
  changelogEyebrow: "Latest Engineering Milestone · 40+ Targeted Fixes Merged",
  changelogTitle: "What's new & hardened in pshell v0.4.42",
  changelogSubtitle: "Following a comprehensive security and reliability audit, v0.4.42 upgrades protocol boundaries, AI consent gates and CLI account isolation.",
  logTagAI: "AI Assistant · CLI · MCP",
  logAI1: "Isolated Codex Profile: Uses a dedicated 0700 CODEX_HOME inside pshell data so sign-in and status checks never clobber your global Codex CLI account.",
  logAI2: "CLI Sign-In Copy Support: Select and copy OAuth URLs or device codes directly inside the CLI authentication terminal without leaking clipboard state.",
  logAI3: "Screenshot Consent & Action Preservation: Added per-session DesktopDisclosure prompts, and preserved completed mouse/keyboard summaries even if follow-up capture fails.",
  logAI4: "No Mid-Run Escalation & MCP Guards: Locked risk gates during active runs, redacted tool outputs before storage, rotated HTTP MCP tokens, and confined rz/sz to approved folders.",
  logTagDesktop: "RDP · VNC Remote Desktop",
  logRDP1: "Default NLA & Modern TLS: Enforces certificate verification on protected RDP sessions with NLA + TLS 1.2+ by default; blocks unauthenticated VNC downgrade when a password is set.",
  logRDP2: "Clipboard Timeout Fallback & Opt-In: New desktop hosts require opt-in clipboard sharing; timed-out RDP paste acknowledgements cleanly fall back or surface actionable errors.",
  logRDP3: "Bounded Channels & File Selections: Capped virtual-channel fragment reassembly and inbound clipboard file lists to prevent memory exhaustion.",
  logTagNet: "SSH · SFTP · Tunnels · Privacy",
  logNet1: "Triple SFTP Guards: Filtered unsafe remote entry names, rejected out-of-tree local download symlinks, and bound delete confirmations to the displayed folder path.",
  logNet2: "SSH Cert Validation & OSC 52 Prompt: Validated SSH host certificates before trust prompts and required confirmation for remote OSC 52 clipboard writes.",
  logNet3: "Cloud Sync Removed & Listener Guards: Removed ~9,500 lines of Gist/S3/WebDAV sync code; locked dynamic proxies to loopback and required manual start for exposed forwards.",
  downloadEyebrow: "Reproducible GitHub Actions Builds · Verified with SHA256SUMS",
  downloadTitle: "Download pshell v0.4.42 or build from source",
  getDescription: "All release packages are built reproducibly on GitHub Actions against the pinned Viva revision (ab697bf1). Verify your download against SHA256SUMS.",
  recommendedForYou: "Recommended for your OS",
  macPackage: "macOS 12.0+ · Native Apple Silicon & Intel bundles",
  windowsPackage: "Windows 10/11 · Native Direct3D 11 installers & portable zips",
  winSetupX64: "Installer (.exe)",
  winZipX64: "Portable (.zip)",
  winSetupArm: "Installer (.exe)",
  linuxPackage: "Debian / Ubuntu (.deb), tar.gz archives & Arch PKGBUILD",
  buildCardTitle: "Build from source (Go 1.26+)",
  copy: "Copy",
  verifyCardTitle: "Verify package SHA-256 checksum",
  viewReleases: "All v0.4.42 Assets on GitHub Releases",
  buildGuide: "Release & Verification Docs",
  footerDescription: "Beyond the Shell: GPU-native cockpit from PTY streams to pixels · Built with Viva (Apache-2.0)",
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
  full: "当前为 0–255 原始全色阶：点击上方「视频色阶 (16–235)」或「高对比 (28–218)」实时体验客户端像素重映射，无需重连即可净化高光底纹并增强文字锐度。",
  soft: "已应用 10–242 柔和对比：温和收敛近白高光底纹，同时保留平滑灰阶过渡。",
  studio: "已应用 16–235 标准视频色阶：浅灰背景干扰被干净钳位至纯白，命令行文字锐利清晰，同时大幅提升视觉 AI 截屏识别率。",
  high: "已应用 28–218 高对比度：针对色彩发灰的远程画面最大化前景色与背景分离度。"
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
  if (platform.includes("mac") || ua.includes("macintosh")) return "mac";
  if (platform.includes("win") || ua.includes("windows")) return "windows";
  if (platform.includes("linux") || ua.includes("linux")) return "linux";
  return null;
}

function updateSmartDownload() {
  const os = detectClientOS();
  const smartBtn = document.querySelector("#smart-download-btn");
  const smartText = document.querySelector("#smart-download-text");
  const baseRelease = "https://github.com/aimdotsh/pshell/releases/download/v0.4.42/";
  document.querySelectorAll("[data-os-card]").forEach(card => {
    const match = card.dataset.osCard === os;
    card.classList.toggle("recommended", match);
    const badge = card.querySelector(".os-rec-badge");
    if (badge) badge.hidden = !match;
  });
  if (!os || !smartBtn || !smartText) return;
  const isEn = language === "en";
  if (os === "mac") {
    smartBtn.href = baseRelease + "pshell-0.4.42-darwin-arm64.dmg";
    smartText.textContent = isEn ? "Download for macOS (.dmg · v0.4.42)" : "下载 macOS 版 (.dmg · v0.4.42)";
  } else if (os === "windows") {
    smartBtn.href = baseRelease + "pshell-0.4.42-windows-amd64-setup.exe";
    smartText.textContent = isEn ? "Download for Windows (.exe · v0.4.42)" : "下载 Windows 版 (.exe · v0.4.42)";
  } else if (os === "linux") {
    smartBtn.href = baseRelease + "pshell_0.4.42_amd64.deb";
    smartText.textContent = isEn ? "Download for Linux (.deb · v0.4.42)" : "下载 Linux 版 (.deb · v0.4.42)";
  }
}

function updateDynamicText() {
  const liveNote = document.querySelector("#levels-live-note");
  if (liveNote) {
    liveNote.textContent = language === "en" ? levelHintsEn[activeLevel] : levelHintsZh[activeLevel];
  }
  const approveBtn = document.querySelector("#approve-shot-btn");
  if (approveBtn && shotApproved) {
    approveBtn.textContent = language === "en" ? english.approvedShotBtn : "✓ 已批准本次会话截屏 · 后台鼠键已执行";
  }
  updateSmartDownload();
}

function applyLanguage(next) {
  language = next === "en" ? "en" : "zh";
  const isEn = language === "en";
  document.documentElement.lang = isEn ? "en" : "zh-CN";
  document.title = isEn ? "pshell · Beyond the Shell — From PTY Streams to Pixel-Level AI" : zhTitle;
  descriptionMeta.content = isEn
    ? "Beyond the Shell — From PTY streams to pixel-level AI. pshell unifies SSH/Mosh, SFTP, hardened tunnels, pure-Go RDP/VNC live display levels and zero-install AI Computer Use in one local-first native window."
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
  languageButton.setAttribute("aria-label", isEn ? "切换到简体中文" : "Switch to English");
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
    btn.setAttribute("aria-checked", String(btn.dataset.accentChoice === choice));
  }
}
try {
  const savedAccent = window.localStorage.getItem("pshell-accent");
  if (savedAccent && swatches.some(b => b.dataset.accentChoice === savedAccent)) {
    applyAccent(savedAccent);
  }
} catch {}
for (const btn of swatches) {
  btn.addEventListener("click", () => {
    const choice = btn.dataset.accentChoice;
    applyAccent(choice);
    try { window.localStorage.setItem("pshell-accent", choice); } catch {}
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
    for (const b of levelButtons) b.classList.toggle("active", b === btn);
    updateDynamicText();
  });
}

/* AI Screenshot Disclosure Interactive Demo */
const approveShotBtn = document.querySelector("#approve-shot-btn");
const crosshair = document.querySelector("#ai-crosshair");
if (approveShotBtn) {
  approveShotBtn.addEventListener("click", () => {
    shotApproved = !shotApproved;
    approveShotBtn.classList.toggle("approved", shotApproved);
    crosshair?.classList.toggle("pulsing", shotApproved);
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
    }
    window.setTimeout(() => {
      btn.textContent = language === "en" ? english.copy : chineseContent.get(btn);
      copyStatus.textContent = "";
    }, 2200);
  });
}

applyLanguage(preferredLanguage());
languageButton.hidden = false;
