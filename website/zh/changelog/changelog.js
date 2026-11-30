// Theme, 6-color brand accent, category filter, instant search, and ScrollSpy for pshell changelog
const themeButton = document.querySelector("#theme-toggle");
const metaTheme = document.querySelector("#meta-theme-color");
const swatches = [...document.querySelectorAll("[data-accent-choice]")];

function applyTheme(theme) {
  const resolved = theme === "dark" ? "dark" : "light";
  document.documentElement.dataset.theme = resolved;
  if (metaTheme) metaTheme.content = resolved === "dark" ? "#0a101a" : "#f6f8fa";
  if (themeButton) {
    themeButton.setAttribute("aria-pressed", String(resolved === "dark"));
    themeButton.textContent = resolved === "dark" ? "☀" : "◐";
  }
}

const initialTheme = (() => {
  try {
    const saved = window.localStorage.getItem("pshell-theme");
    if (saved === "dark" || saved === "light") return saved;
  } catch {}
  return window.matchMedia?.("(prefers-color-scheme: dark)").matches ? "dark" : "light";
})();
applyTheme(initialTheme);

themeButton?.addEventListener("click", () => {
  const next = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
  applyTheme(next);
  try { window.localStorage.setItem("pshell-theme", next); } catch {}
});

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

for (const button of swatches) {
  button.addEventListener("click", () => {
    const choice = button.dataset.accentChoice;
    applyAccent(choice);
    try { window.localStorage.setItem("pshell-accent", choice); } catch {}
  });
}

// Category Filter & Instant Keyword Search
const filterButtons = [...document.querySelectorAll("[data-filter]")];
const searchInput = document.querySelector("#changelog-search");
const releaseEntries = [...document.querySelectorAll(".release-entry")];
const railLinks = [...document.querySelectorAll(".rail-link")];
const emptyState = document.querySelector("#changelog-empty");
const statusRegion = document.querySelector("#filter-status");

let currentFilter = "all";
let currentQuery = "";

function updateCounts() {
  const allItems = [...document.querySelectorAll(".change-item")];
  const counts = { all: allItems.length, feat: 0, perf: 0, sec: 0, fix: 0 };
  for (const item of allItems) {
    const kind = item.closest(".change-group")?.dataset.kind;
    if (kind && counts[kind] !== undefined) counts[kind]++;
  }
  for (const btn of filterButtons) {
    const badge = btn.querySelector(".filter-count");
    const kind = btn.dataset.filter;
    if (badge && counts[kind] !== undefined) badge.textContent = String(counts[kind]);
  }
}

function applyFilters() {
  const q = currentQuery.trim().toLowerCase();
  let visibleItems = 0;
  let visibleReleases = 0;

  for (const entry of releaseEntries) {
    const groups = [...entry.querySelectorAll(".change-group")];
    let entryMatches = 0;

    for (const group of groups) {
      const kindMatch = currentFilter === "all" || group.dataset.kind === currentFilter;
      const items = [...group.querySelectorAll(".change-item")];
      let groupMatches = 0;

      for (const item of items) {
        const textMatch = !q || item.textContent.toLowerCase().includes(q);
        const show = kindMatch && textMatch;
        item.hidden = !show;
        if (show) {
          groupMatches++;
          visibleItems++;
        }
      }
      group.hidden = groupMatches === 0;
      entryMatches += groupMatches;
    }

    entry.hidden = entryMatches === 0;
    const rail = railLinks.find(link => link.getAttribute("href") === `#${entry.id}`);
    if (rail) rail.hidden = entryMatches === 0;
    if (entryMatches > 0) visibleReleases++;
  }

  if (emptyState) emptyState.hidden = visibleReleases > 0;
  if (statusRegion) {
    statusRegion.textContent = `当前显示 ${visibleReleases} 个版本，共 ${visibleItems} 条更新记录。`;
  }
}

for (const btn of filterButtons) {
  btn.addEventListener("click", () => {
    currentFilter = btn.dataset.filter;
    for (const b of filterButtons) {
      b.setAttribute("aria-pressed", String(b === btn));
    }
    applyFilters();
  });
}

searchInput?.addEventListener("input", () => {
  currentQuery = searchInput.value;
  applyFilters();
});

// Copy anchor link buttons
for (const btn of document.querySelectorAll(".release-anchor-btn")) {
  btn.addEventListener("click", async () => {
    const targetId = btn.dataset.anchor;
    const url = new URL(window.location.href);
    url.hash = targetId;
    try {
      await navigator.clipboard.writeText(url.toString());
      const prev = btn.textContent;
      btn.textContent = "已复制链接 ✓";
      window.setTimeout(() => { btn.textContent = prev; }, 1800);
    } catch {
      window.location.hash = targetId;
    }
  });
}

// Sticky Rail ScrollSpy
if ("IntersectionObserver" in window && releaseEntries.length > 0) {
  const observer = new IntersectionObserver(entries => {
    const visible = entries.filter(e => e.isIntersecting);
    if (visible.length === 0) return;
    const activeId = visible[0].target.id;
    for (const link of railLinks) {
      link.classList.toggle("active", link.getAttribute("href") === `#${activeId}`);
    }
  }, { rootMargin: "-18% 0px -65% 0px" });

  for (const entry of releaseEntries) observer.observe(entry);
}

updateCounts();
