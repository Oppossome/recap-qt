/* Recap mockups — icons, toast, mockup navigator, small helpers */
(function () {
  const P = {
    screenshot: '<path d="M3 8V5a2 2 0 0 1 2-2h3M16 3h3a2 2 0 0 1 2 2v3M21 16v3a2 2 0 0 1-2 2h-3M8 21H5a2 2 0 0 1-2-2v-3"/><circle cx="12" cy="12" r="3.2"/>',
    video: '<rect x="2" y="6" width="14" height="12" rx="2.5"/><path d="m16 10.5 6-3.5v10l-6-3.5"/>',
    ocr: '<path d="M3 8V5a2 2 0 0 1 2-2h3M16 3h3a2 2 0 0 1 2 2v3M21 16v3a2 2 0 0 1-2 2h-3M8 21H5a2 2 0 0 1-2-2v-3"/><path d="M8 9h8M8 12.5h8M8 16h5"/>',
    pipette: '<path d="m2 22 1-1h3l9-9"/><path d="M3 21v-3l9-9"/><path d="m15 6 3.4-3.4a2.1 2.1 0 1 1 3 3L18 9l.4.4a2.1 2.1 0 1 1-3 3l-3.8-3.8a2.1 2.1 0 1 1 3-3l.4.4Z"/>',
    mic: '<rect x="9" y="2" width="6" height="12" rx="3"/><path d="M5 10v1a7 7 0 0 0 14 0v-1M12 18v4"/>',
    micOff: '<path d="M15 9.3V5a3 3 0 0 0-5.7-1.3M9 9v2a3 3 0 0 0 5.1 2.1"/><path d="M19 10v1a7 7 0 0 1-.6 2.8M5 10v1a7 7 0 0 0 11.2 5.6M12 18v4M3 3l18 18"/>',
    speaker: '<path d="M11 5 6 9H2v6h4l5 4z"/><path d="M15.5 8.5a5 5 0 0 1 0 7M19 5a10 10 0 0 1 0 14"/>',
    speakerOff: '<path d="M11 5 6 9H2v6h4l5 4z"/><path d="m22 9-6 6M16 9l6 6"/>',
    cursor: '<path d="m4.5 4.5 6.8 16.5 2.4-7.1 7.1-2.4z"/>',
    pen: '<path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z"/>',
    line: '<path d="M5 19 19 5"/>',
    arrow: '<path d="M5 19 19 5M9 5h10v10"/>',
    rect: '<rect x="3" y="5" width="18" height="14" rx="2"/>',
    ellipse: '<ellipse cx="12" cy="12" rx="9.5" ry="7"/>',
    highlighter: '<path d="m9 11-6 6v3h9l3-3"/><path d="m22 12-4.6 4.6a2 2 0 0 1-2.8 0l-5.2-5.2a2 2 0 0 1 0-2.8L14 4"/>',
    text: '<path d="M4 7V4h16v3M9 20h6M12 4v16"/>',
    step: '<circle cx="12" cy="12" r="9.5"/><path d="M10 9.5 12.5 8v8.5"/>',
    pixelate: '<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M3 9h18M3 15h18M9 3v18M15 3v18"/>',
    crop: '<path d="M6 2v14a2 2 0 0 0 2 2h14"/><path d="M18 22V8a2 2 0 0 0-2-2H2"/>',
    undo: '<path d="M9 14 4 9l5-5"/><path d="M4 9h10.5a5.5 5.5 0 0 1 0 11H11"/>',
    redo: '<path d="m15 14 5-5-5-5"/><path d="M20 9H9.5a5.5 5.5 0 0 0 0 11H13"/>',
    copy: '<rect x="8" y="8" width="13" height="13" rx="2.5"/><path d="M4 16V5.5A1.5 1.5 0 0 1 5.5 4H16"/>',
    save: '<path d="M12 3v12M7 10l5 5 5-5M5 21h14"/>',
    pin: '<path d="M12 17v5M9 10.8V4h6v6.8l3 3.2v2H6v-2z"/>',
    edit: '<path d="M20 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h6"/><path d="M18.4 2.6a2 2 0 0 1 3 3L12 15l-4 1 1-4z"/>',
    x: '<path d="M18 6 6 18M6 6l12 12"/>',
    check: '<path d="m5 12.5 4.5 4.5L19 7.5"/>',
    pause: '<rect x="6" y="4.5" width="4" height="15" rx="1.2"/><rect x="14" y="4.5" width="4" height="15" rx="1.2"/>',
    play: '<path d="M7 4.5v15l12.5-7.5z"/>',
    stop: '<rect x="5.5" y="5.5" width="13" height="13" rx="2"/>',
    restart: '<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/>',
    trash: '<path d="M3 6h18M8 6V4h8v2M6 6l1 14h10l1-14M10 11v5M14 11v5"/>',
    scissors: '<circle cx="6" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M20 4 8.1 15.9M14.5 14.5 20 20M8.1 8.1 12 12"/>',
    gif: '<rect x="2" y="5" width="20" height="14" rx="2.5"/><path d="M9.5 10H8a1.5 1.5 0 0 0-1.5 1.5v1A1.5 1.5 0 0 0 8 14h1.5v-2M12.5 10v4M15.5 14v-4h3M15.5 12h2"/>',
    sparkles: '<path d="M11 3l1.9 5.1L18 10l-5.1 1.9L11 17l-1.9-5.1L4 10l5.1-1.9z"/><path d="M19 15v5M16.5 17.5h5"/>',
    snow: '<path d="M12 2v20M3.3 7l17.4 10M20.7 7 3.3 17"/><path d="m9 3.5 3 2 3-2M9 20.5l3-2 3 2"/>',
    monitor: '<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/>',
    image: '<rect x="3" y="3" width="18" height="18" rx="2.5"/><circle cx="9" cy="9" r="2"/><path d="m21 15-5-5L5 21"/>',
    folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
    clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
    skipBack: '<path d="M19 20 9 12l10-8zM5 19V5"/>',
    skipFwd: '<path d="m5 4 10 8-10 8zM19 5v14"/>',
    repeat: '<path d="m17 2 4 4-4 4"/><path d="M3 11v-1a4 4 0 0 1 4-4h14M7 22l-4-4 4-4"/><path d="M21 13v1a4 4 0 0 1-4 4H3"/>',
    bracketL: '<path d="M10 4H6v16h4"/><path d="M14 12h6"/>',
    bracketR: '<path d="M14 4h4v16h-4"/><path d="M4 12h6"/>',
    grip: '<circle cx="9" cy="6" r="1"/><circle cx="15" cy="6" r="1"/><circle cx="9" cy="12" r="1"/><circle cx="15" cy="12" r="1"/><circle cx="9" cy="18" r="1"/><circle cx="15" cy="18" r="1"/>',
    chevron: '<path d="m6 9 6 6 6-6"/>',
    external: '<path d="M15 3h6v6M10 14 21 3M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>',
    gear: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/>',
    keyboard: '<rect x="2" y="5" width="20" height="14" rx="2.5"/><path d="M6 9h.01M10 9h.01M14 9h.01M18 9h.01M6 13h.01M18 13h.01M10 13h4M7 16h10"/>',
    search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
    info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7.5h.01"/>',
    warn: '<path d="M12 3 2 20h20z"/><path d="M12 10v4M12 17h.01"/>',
    scroll: '<rect x="5" y="2" width="14" height="20" rx="2.5"/><path d="m9 9 3-3 3 3M9 15l3 3 3-3"/>',
  };

  function icon(name, cls = '') {
    return `<svg class="i ${cls}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${P[name] || ''}</svg>`;
  }

  function hydrate(root = document) {
    root.querySelectorAll('[data-icon]').forEach((el) => {
      if (el.dataset.hydrated) return;
      el.insertAdjacentHTML('afterbegin', icon(el.dataset.icon));
      el.dataset.hydrated = '1';
    });
  }

  let toastEl, toastTimer;
  function toast(msg, { icon: ic = 'check', ms = 2400 } = {}) {
    if (!toastEl) {
      toastEl = document.createElement('div');
      toastEl.className = 'toast glass';
      document.body.appendChild(toastEl);
    }
    toastEl.innerHTML = icon(ic) + `<span>${msg}</span>`;
    toastEl.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toastEl.classList.remove('show'), ms);
  }

  const PAGES = [
    ['index.html', 'Overview'],
    ['01-capture-menu.html', 'Capture menu'],
    ['02-capture-tool.html', 'Capture & annotate'],
    ['03-image-editor.html', 'Image editor'],
    ['04-recording.html', 'Recording'],
    ['05-quick-access.html', 'Quick access'],
    ['06-video-trimmer.html', 'Video trimmer'],
    ['07-settings.html', 'Settings'],
    ['08-history.html', 'History'],
    ['09-scrolling-capture.html', 'Scrolling capture'],
  ];

  function nav() {
    const cur = location.pathname.split('/').pop() || 'index.html';
    if (cur === 'index.html' || cur === '') return;
    const el = document.createElement('div');
    el.className = 'mock-nav';
    el.innerHTML = `<button class="mock-nav-btn">Mockups ▾</button><div class="mock-nav-menu">${PAGES.map(
      ([h, l], i) => `<a href="${h}" class="${h === cur ? 'cur' : ''}"><span>${String(i).padStart(2, '0')}</span>${l}</a>`
    ).join('')}</div>`;
    document.body.appendChild(el);
    el.querySelector('button').addEventListener('click', () => el.classList.toggle('open'));
    document.addEventListener('pointerdown', (e) => { if (!el.contains(e.target)) el.classList.remove('open'); });
  }

  const param = (k) => new URLSearchParams(location.search).get(k);

  function fmtTime(s, withMs = true) {
    s = Math.max(0, s);
    const m = Math.floor(s / 60);
    const sec = s - m * 60;
    const ss = withMs ? sec.toFixed(2).padStart(5, '0') : String(Math.floor(sec)).padStart(2, '0');
    return String(m).padStart(2, '0') + ':' + ss;
  }

  function stamp() {
    return '2026-12-02 14-32-07';
  }

  function stash(key, value) {
    try { sessionStorage.setItem(key, JSON.stringify(value)); return true; } catch { return false; }
  }
  function unstash(key) {
    try { return JSON.parse(sessionStorage.getItem(key) || 'null'); } catch { return null; }
  }

  // Settings (07). localStorage stands in for settings.toml: unlike sessionStorage it is
  // shared between windows, and other windows get a `storage` event when it changes.
  const SETTINGS_KEY = 'recap:settings';
  function readSettings() {
    try { return JSON.parse(localStorage.getItem(SETTINGS_KEY) || '{}'); } catch { return {}; }
  }
  function setting(k, fallback) {
    const s = readSettings();
    return k in s ? s[k] : fallback;
  }
  function setSetting(k, v) {
    const s = readSettings();
    s[k] = v;
    try { localStorage.setItem(SETTINGS_KEY, JSON.stringify(s)); } catch {}
  }
  // Settings › Capture › Enter key does: what Done / Enter does in 02, 03 and 09.
  function enterAction() {
    const v = setting('capture.enter', 'copy');
    return { copy: v !== 'save', save: v !== 'copy' };
  }
  // One Settings window: the named target reuses (and focuses) it if already open.
  function openSettings(section) {
    const w = window.open('07-settings.html' + (section ? `?section=${section}` : ''), 'recap-settings');
    w?.focus();
  }
  // Ctrl+, opens Settings. A page can set UI.onSettingsKey to do something first.
  window.addEventListener('keydown', (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === ',') {
      e.preventDefault();
      if (window.UI.onSettingsKey) window.UI.onSettingsKey(); else openSettings(document.body.dataset.settings);
    }
  });

  document.addEventListener('DOMContentLoaded', () => { hydrate(); nav(); });
  window.UI = { icon, hydrate, toast, param, fmtTime, stamp, stash, unstash, PAGES, SETTINGS_KEY, setting, setSetting, enterAction, openSettings, onSettingsKey: null };
})();
