const english = {
  skip: "Skip to content",
  navLabel: "Site navigation",
  navFeatures: "Features",
  navLocal: "Local data",
  navGet: "Get pshell",
  productType: "Open source · GPU-native · Local-first",
  heroTitle: "Remote operations,",
  heroAccent: "one native workspace",
  heroDescription: "Connect to hosts, transfer files, manage tunnels and open remote desktops with pshell on macOS, Windows and Linux.",
  getPshell: "Get pshell",
  viewSource: "View source",
  previewContext: "Example workspace",
  previewHosts: "Example hosts",
  hosts: "Hosts",
  infrastructure: "Infrastructure",
  workspace: "Workspace",
  runbook: "Ops notes",
  previewTabs: "Workbench preview",
  terminal: "Terminal",
  forwarding: "Port forwarding",
  session: "Session",
  protocol: "Protocol",
  host: "Host",
  jump: "Jump host",
  encoding: "Encoding",
  thisDevice: "This computer",
  localList: "Example local files",
  remoteList: "Example remote files",
  fileName: "Name",
  fileSize: "Size",
  forwardList: "Example forwarding rules",
  rule: "Rule",
  listen: "Listen address",
  status: "Status",
  running: "Running",
  stopped: "Stopped",
  previewCaption: "Interactive workbench preview with sample hosts and data",
  featuresTitle: "Remote operations features",
  terminalTitle: "SSH and Mosh terminals",
  terminalDescription: "Use SSH jump hosts, true color and modern keyboard protocols. Import your existing hosts from OpenSSH, Xshell, SecureCRT and other clients.",
  filesTitle: "SFTP and port forwarding",
  filesDescription: "Browse local and remote files side by side, track transfers and manage local, remote, SOCKS5 and HTTP CONNECT forwards.",
  desktopTitle: "RDP and VNC desktops",
  desktopDescription: "Reach remote desktops over SSH tunnels, enable clipboard sharing when needed and adjust display levels on your computer.",
  assistantTitle: "AI assistant and MCP",
  assistantDescription: "Analyze terminal output and troubleshoot. Review tool calls and remote desktop actions using risk-based approvals.",
  localLabel: "Local-first",
  localTitle: "Host settings, credentials and notes stay on your device",
  localDescription: "pshell keeps its settings local. Export an encrypted backup from Settings to archive or move your configuration, then restore it with your backup password.",
  aiNetworkNote: "If you enable online AI, the model service you select receives the context you provide for that request.",
  storageData: "Data location",
  storageDataValue: "This device",
  storageCredentials: "Credential encryption",
  storageBackups: "Backups",
  storageBackupsValue: "Encrypted file export",
  storageUpdates: "App updates",
  storageUpdatesValue: "Manual installation",
  getDescription: "Public installers and checksums are published on GitHub Releases. You can build from source before the first public release.",
  macPackage: "DMG · Apple silicon / Intel",
  windowsPackage: "EXE installer · x64 / ARM64",
  linuxPackage: "DEB and tar.gz · x64 / ARM64",
  viewReleases: "View releases",
  buildGuide: "Build from source",
  copy: "Copy",
  footerDescription: "An open-source desktop app built with Viva",
  projectLinks: "Project links",
  issues: "Report an issue"
};

const languageButton = document.querySelector("#language");
const copyButton = document.querySelector("#copy-clone");
const copyStatus = document.querySelector("#copy-status");
const command = document.querySelector("#clone-command");
const textNodes = [...document.querySelectorAll("[data-text]")];
const labels = [...document.querySelectorAll("[data-label]")];
const chinese = new Map(textNodes.map(node => [node, node.textContent]));
const chineseLabels = new Map(labels.map(node => [node, node.getAttribute("aria-label")]));
const zhTitle = document.title;
const description = document.querySelector('meta[name="description"]');
const zhDescription = description.content;
let language = "zh";
let copyTimer;

function rememberLanguage() {
  try {
    window.localStorage.setItem("pshell-language", language);
    const url = new URL(window.location.href);
    url.searchParams.set("lang", language);
    window.history.replaceState(null, "", url);
  } catch {
    // The language switch remains usable when storage or history is unavailable.
  }
}

function selectLanguage(next) {
  language = next === "en" ? "en" : "zh";
  const isEnglish = language === "en";
  document.documentElement.lang = isEnglish ? "en" : "zh-CN";
  document.title = isEnglish ? "pshell · Native remote operations workbench" : zhTitle;
  description.content = isEnglish
    ? "pshell is an open-source, GPU-native workbench for SSH, SFTP, forwarding and remote desktops on macOS, Windows and Linux."
    : zhDescription;
  for (const node of textNodes) {
    node.textContent = isEnglish ? english[node.dataset.text] : chinese.get(node);
  }
  for (const node of labels) {
    node.setAttribute("aria-label", isEnglish ? english[node.dataset.label] : chineseLabels.get(node));
  }
  languageButton.textContent = isEnglish ? "中文" : "EN";
  languageButton.lang = isEnglish ? "zh-CN" : "en";
  languageButton.setAttribute("aria-label", isEnglish ? "切换到简体中文" : "Switch to English");
  clearTimeout(copyTimer);
  copyStatus.textContent = "";
}

function preferredLanguage() {
  const fromURL = new URL(window.location.href).searchParams.get("lang");
  if (fromURL === "en" || fromURL === "zh") return fromURL;
  try {
    return window.localStorage.getItem("pshell-language");
  } catch {
    return "zh";
  }
}

languageButton.addEventListener("click", () => {
  selectLanguage(language === "zh" ? "en" : "zh");
  rememberLanguage();
});
selectLanguage(preferredLanguage());
languageButton.hidden = false;
copyButton.hidden = false;

const tabs = [...document.querySelectorAll('[role="tab"]')];

function selectTab(active) {
  for (const tab of tabs) {
    const selected = tab === active;
    tab.setAttribute("aria-selected", String(selected));
    tab.tabIndex = selected ? 0 : -1;
    document.getElementById(tab.getAttribute("aria-controls")).hidden = !selected;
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

copyButton.addEventListener("click", async () => {
  const isEnglish = language === "en";
  clearTimeout(copyTimer);
  try {
    await navigator.clipboard.writeText(command.textContent);
    copyButton.textContent = isEnglish ? "Copied" : "已复制";
    copyStatus.textContent = isEnglish ? "Clone command copied." : "已复制克隆命令。";
  } catch {
    const selection = window.getSelection();
    const range = document.createRange();
    range.selectNodeContents(command);
    selection?.removeAllRanges();
    selection?.addRange(range);
    copyButton.textContent = isEnglish ? "Selected" : "已选中";
    copyStatus.textContent = isEnglish ? "Clone command selected for manual copying." : "已选中克隆命令，可以手动复制。";
  }
  copyTimer = window.setTimeout(() => {
    copyButton.textContent = language === "en" ? english.copy : chinese.get(copyButton);
    copyStatus.textContent = "";
  }, 2500);
});
