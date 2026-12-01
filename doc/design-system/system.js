// Shared behaviour for the design-system mockups: theme toggle, switches,
// segmented controls and slider fill. Page-specific code lives in each page.
(function () {
  const root = document.documentElement;
  const themeBtn = document.querySelector("[data-theme-toggle]");
  const label = () => {
    const t = root.dataset.theme || "system";
    themeBtn.textContent = "Theme: " + t;
  };
  try {
    const saved = localStorage.getItem("recap-qt-ds-theme");
    if (saved) root.dataset.theme = saved;
  } catch (e) { /* storage unavailable: follow the system */ }
  if (themeBtn) {
    label();
    themeBtn.addEventListener("click", () => {
      const order = ["system", "dark", "light"];
      const next = order[(order.indexOf(root.dataset.theme || "system") + 1) % order.length];
      if (next === "system") delete root.dataset.theme; else root.dataset.theme = next;
      try { localStorage.setItem("recap-qt-ds-theme", next === "system" ? "" : next); } catch (e) { /* ignore */ }
      label();
    });
  }

  document.addEventListener("click", (e) => {
    const sw = e.target.closest(".sw");
    if (sw) {
      const on = sw.getAttribute("aria-checked") !== "true";
      sw.setAttribute("aria-checked", String(on));
      sw.dispatchEvent(new CustomEvent("toggle", { bubbles: true, detail: on }));
      return;
    }
    const seg = e.target.closest(".seg button");
    if (seg) {
      seg.parentElement.querySelectorAll("button").forEach((b) => b.setAttribute("aria-pressed", String(b === seg)));
      seg.parentElement.dispatchEvent(new CustomEvent("choose", { bubbles: true, detail: seg.dataset.v || seg.textContent }));
    }
  });

  const fill = (r) => r.style.setProperty("--p", ((r.value - r.min) / (r.max - r.min)) * 100 + "%");
  document.querySelectorAll('input[type="range"]').forEach((r) => {
    fill(r);
    r.addEventListener("input", () => fill(r));
  });
  window.recapqtFill = fill;
})();
