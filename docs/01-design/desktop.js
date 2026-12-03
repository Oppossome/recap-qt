/* Recap mockups — procedurally drawn fake desktop.
   Desktop.draw(ctx, W, H, { t, cursor, clock }) paints a Linux-style desktop
   in CSS pixels and returns { texts, windows } so the mockups can do real
   window snapping and "OCR" against what was drawn. `t` (seconds) animates the
   terminal, the cursor and the clock so recordings have something to show. */
(function () {
  const MONO = '"JetBrains Mono", "Fira Code", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace';
  const SANS = 'Inter, "Segoe UI", system-ui, -apple-system, sans-serif';

  const CODE = [
    'use std::time::Duration;',
    'use recap::{Capture, Encoder, Region};',
    '',
    'pub struct Recorder {',
    '    region: Region,',
    '    encoder: Encoder,',
    '    paused: bool,',
    '}',
    '',
    'impl Recorder {',
    '    pub fn new(region: Region) -> Self {',
    '        let encoder = Encoder::h264(30);',
    '        Self { region, encoder, paused: false }',
    '    }',
    '',
    '    // Grab one frame from the compositor',
    '    pub async fn tick(&mut self) -> Result<(), Error> {',
    '        if self.paused { return Ok(()); }',
    '        let frame = Capture::frame(&self.region).await?;',
    '        self.encoder.push(frame, Duration::from_millis(33))',
    '    }',
    '}',
  ];
  const TOKEN = /(\/\/.*$)|("(?:[^"\\]|\\.)*")|\b(\d+)\b|\b(fn|let|mut|pub|use|struct|impl|match|if|else|return|self|async|await|enum|for|in|const)\b|\b([A-Z][A-Za-z0-9_]*)\b/g;
  const SYN = { plain: '#c9d1e0', comment: '#6b7591', string: '#a5d6a7', num: '#f7b267', kw: '#c792ea', type: '#82cfff' };

  function rr(ctx, x, y, w, h, r) { ctx.beginPath(); ctx.roundRect(x, y, w, h, r); }

  function blob(ctx, x, y, r, color) {
    const g = ctx.createRadialGradient(x, y, 0, x, y, r);
    g.addColorStop(0, color);
    g.addColorStop(1, 'rgba(0,0,0,0)');
    ctx.fillStyle = g;
    ctx.fillRect(x - r, y - r, r * 2, r * 2);
  }

  function termLines(t) {
    const P = '~/Projects/recap-qt';
    const typed = (s, t0, cps) => s.slice(0, Math.max(0, Math.floor((t - t0) * cps)));
    const out = [];
    out.push([{ s: P, c: '#7aa2f7' }, { s: ' $ ', c: '#959cab' }, { s: typed('cargo build --release', 0.4, 14), c: '#e9ebf1' }]);
    const comp = [[2.4, 'proc-macro2 v1.0.89'], [3.1, 'qt-core v0.6.1'], [3.9, 'recap-capture v0.4.0'], [4.8, 'recap-qt v0.4.0']];
    for (const [at, s] of comp) if (t >= at) out.push([{ s: '   Compiling ', c: '#3ddc97' }, { s, c: '#c9d1e0' }]);
    if (t >= 2.4 && t < 8.2) {
      const p = Math.min(1, (t - 2.4) / 5.6), n = 24, f = Math.round(p * n);
      const bar = '[' + '='.repeat(Math.max(0, f - 1)) + (f < n ? '>' : '=') + ' '.repeat(n - f) + '] ' + Math.round(p * 164) + '/164';
      out.push([{ s: '    Building ', c: '#3fa7ff' }, { s: bar, c: '#c9d1e0' }]);
    }
    if (t >= 8.2) out.push([{ s: '    Finished', c: '#3ddc97' }, { s: ' `release` profile [optimized] in 7.84s', c: '#c9d1e0' }]);
    if (t >= 8.8) out.push([{ s: P, c: '#7aa2f7' }, { s: ' $ ', c: '#959cab' }, { s: typed('./target/release/recap-qt --record', 9.1, 15), c: '#e9ebf1' }]);
    if (t >= 12) out.push([{ s: 'recap: ', c: '#a66bff' }, { s: 'recording region 812x460 @ 30 fps', c: '#c9d1e0' }]);
    if (t >= 12.6) out.push([{ s: 'recap: ', c: '#a66bff' }, { s: 'audio -> system + microphone', c: '#c9d1e0' }]);
    return out;
  }

  function drawCursor(ctx, x, y) {
    ctx.save();
    ctx.translate(x, y);
    ctx.beginPath();
    ctx.moveTo(0, 0); ctx.lineTo(0, 18); ctx.lineTo(4.6, 13.6); ctx.lineTo(7.8, 20.6);
    ctx.lineTo(10.6, 19.4); ctx.lineTo(7.4, 12.6); ctx.lineTo(13, 12.6); ctx.closePath();
    ctx.shadowColor = 'rgba(0,0,0,.4)'; ctx.shadowBlur = 4; ctx.shadowOffsetY = 1;
    ctx.fillStyle = '#fff'; ctx.fill();
    ctx.shadowColor = 'transparent';
    ctx.lineWidth = 1.2; ctx.strokeStyle = '#111'; ctx.stroke();
    ctx.restore();
  }

  function draw(ctx, W, H, opts = {}) {
    const t = opts.t || 0;
    const texts = [];
    const windows = [];
    let z = 0;
    const reg = (text, x, baseline, size, w) => {
      const s = text.trim();
      if (s) texts.push({ text: s, x, y: baseline - size, w, h: size * 1.35, z });
    };

    ctx.save();
    ctx.textBaseline = 'alphabetic';
    ctx.textAlign = 'left';

    // Wallpaper
    const g = ctx.createLinearGradient(0, 0, W, H);
    g.addColorStop(0, '#1b2140');
    g.addColorStop(0.55, '#3a2457');
    g.addColorStop(1, '#0d3a4a');
    ctx.fillStyle = g;
    ctx.fillRect(0, 0, W, H);
    blob(ctx, W * 0.15, H * 0.85, W * 0.38, 'rgba(255,110,150,.38)');
    blob(ctx, W * 0.88, H * 0.18, W * 0.32, 'rgba(80,190,255,.32)');
    blob(ctx, W * 0.62, H * 0.98, W * 0.26, 'rgba(255,190,80,.25)');

    // Top panel
    ctx.fillStyle = 'rgba(8,10,15,.74)';
    ctx.fillRect(0, 0, W, 28);
    ctx.font = `600 12px ${SANS}`; ctx.fillStyle = '#e9ebf1';
    ctx.fillText('Applications', 14, 18);
    ctx.font = `12px ${SANS}`; ctx.fillStyle = '#959cab';
    ctx.fillText('Places', 104, 18);
    ctx.fillText('Recap', 160, 18);
    ctx.textAlign = 'right'; ctx.fillStyle = '#e9ebf1'; ctx.font = `600 12px ${SANS}`;
    const clock = opts.clock || '14:32';
    ctx.fillText('Wed 2 Dec  ' + clock, W - 14, 18);
    ctx.textAlign = 'left';
    // tray glyphs
    const tx = W - 170;
    ctx.fillStyle = '#c9d1e0';
    [0, 1, 2].forEach((i) => { ctx.fillRect(tx + i * 5, 18 - (i + 1) * 3, 3, (i + 1) * 3); });
    rr(ctx, tx + 24, 9, 18, 10, 2); ctx.strokeStyle = '#c9d1e0'; ctx.lineWidth = 1.2; ctx.stroke();
    ctx.fillRect(tx + 26, 11, 11, 6);

    function win(x, y, w, h, title, { dark = true, bg }) {
      z++;
      windows.push({ x, y, w, h, title, z });
      ctx.save();
      ctx.shadowColor = 'rgba(0,0,0,.5)'; ctx.shadowBlur = 40; ctx.shadowOffsetY = 14;
      rr(ctx, x, y, w, h, 10); ctx.fillStyle = bg; ctx.fill();
      ctx.restore();
      ctx.save();
      rr(ctx, x, y, w, h, 10); ctx.clip();
      ctx.fillStyle = dark ? 'rgba(255,255,255,.035)' : '#ececf2';
      ctx.fillRect(x, y, w, 34);
      ctx.fillStyle = dark ? 'rgba(255,255,255,.07)' : 'rgba(0,0,0,.08)';
      ctx.fillRect(x, y + 34, w, 1);
      ['#ff5f57', '#febc2e', '#28c840'].forEach((c, i) => {
        ctx.beginPath(); ctx.arc(x + 18 + i * 18, y + 17, 5.5, 0, Math.PI * 2); ctx.fillStyle = c; ctx.fill();
      });
      ctx.font = `500 12px ${SANS}`; ctx.fillStyle = dark ? '#959cab' : '#575d6c';
      ctx.textAlign = 'center'; ctx.fillText(title, x + w / 2, y + 21); ctx.textAlign = 'left';
      // caller restores (keeps the clip for content)
    }

    // Code editor
    {
      const x = W * 0.04, y = H * 0.08, w = W * 0.5, h = H * 0.6;
      win(x, y, w, h, 'recorder.rs — recap-qt', { bg: '#161922' });
      ctx.fillStyle = '#1d2130'; ctx.fillRect(x, y + 35, w, 30);
      ctx.fillStyle = '#161922'; ctx.fillRect(x + 12, y + 35, 124, 30);
      ctx.fillStyle = '#7c6cff'; ctx.fillRect(x + 12, y + 35, 124, 2);
      ctx.font = `12px ${SANS}`; ctx.fillStyle = '#e9ebf1'; ctx.fillText('recorder.rs', x + 30, y + 55);
      ctx.fillStyle = '#6b7280'; ctx.fillText('encoder.rs', x + 158, y + 55); ctx.fillText('main.rs', x + 250, y + 55);
      ctx.fillStyle = 'rgba(124,108,255,.09)'; ctx.fillRect(x, y + 90 + 18 * 20 - 15, w, 20);
      ctx.font = `13px ${MONO}`;
      let ly = y + 90;
      CODE.forEach((line, i) => {
        if (ly > y + h - 8) return;
        ctx.fillStyle = '#495068'; ctx.textAlign = 'right';
        ctx.fillText(String(i + 1), x + 38, ly); ctx.textAlign = 'left';
        let cx = x + 56, last = 0, m;
        TOKEN.lastIndex = 0;
        const segs = [];
        while ((m = TOKEN.exec(line))) {
          if (m.index > last) segs.push([line.slice(last, m.index), SYN.plain]);
          segs.push([m[0], m[1] ? SYN.comment : m[2] ? SYN.string : m[3] ? SYN.num : m[4] ? SYN.kw : SYN.type]);
          last = TOKEN.lastIndex;
        }
        if (last < line.length) segs.push([line.slice(last), SYN.plain]);
        for (const [s, c] of segs) { ctx.fillStyle = c; ctx.fillText(s, cx, ly); cx += ctx.measureText(s).width; }
        const lead = line.length - line.trimStart().length;
        reg(line, x + 56 + ctx.measureText(line.slice(0, lead)).width, ly, 13, ctx.measureText(line.trim()).width);
        ly += 20;
      });
      ctx.restore();
    }

    // Browser
    {
      const x = W * 0.57, y = H * 0.1, w = W * 0.39, h = H * 0.55;
      win(x, y, w, h, 'Recap — Release notes', { dark: false, bg: '#fbfbfd' });
      rr(ctx, x + 80, y + 44, w - 160, 26, 13); ctx.fillStyle = '#eceef4'; ctx.fill();
      ctx.font = `12px ${SANS}`; ctx.fillStyle = '#6b7080'; ctx.textAlign = 'center';
      ctx.fillText('recap.app/changelog/0.4', x + w / 2, y + 61); ctx.textAlign = 'left';
      const px = x + 28;
      let cy = y + 106;
      ctx.font = `700 22px ${SANS}`; ctx.fillStyle = '#14161c';
      ctx.fillText('Recap 0.4', px, cy); reg('Recap 0.4', px, cy, 22, ctx.measureText('Recap 0.4').width);
      cy += 24;
      ctx.font = `600 13px ${SANS}`; ctx.fillStyle = '#6a5af0';
      const sub = 'Release notes · December 2026';
      ctx.fillText(sub, px, cy); reg(sub, px, cy, 13, ctx.measureText(sub).width);
      cy += 16;
      const hw = w - 56, hh = Math.min(128, h * 0.27);
      const hg = ctx.createLinearGradient(px, cy, px + hw, cy + hh);
      hg.addColorStop(0, '#7c6cff'); hg.addColorStop(0.55, '#ff7e9d'); hg.addColorStop(1, '#ffcf70');
      rr(ctx, px, cy, hw, hh, 10); ctx.fillStyle = hg; ctx.fill();
      ctx.save(); rr(ctx, px, cy, hw, hh, 10); ctx.clip();
      ctx.fillStyle = 'rgba(255,255,255,.18)';
      ctx.beginPath(); ctx.arc(px + hw * 0.82, cy + hh * 0.2, hh * 0.55, 0, 7); ctx.fill();
      ctx.beginPath(); ctx.arc(px + hw * 0.1, cy + hh * 1.05, hh * 0.45, 0, 7); ctx.fill();
      rr(ctx, px + hw * 0.3, cy + hh * 0.22, hw * 0.4, hh * 0.62, 6); ctx.fillStyle = 'rgba(20,22,30,.85)'; ctx.fill();
      ctx.fillStyle = '#ff5f57'; ctx.beginPath(); ctx.arc(px + hw * 0.3 + 9, cy + hh * 0.22 + 9, 3, 0, 7); ctx.fill();
      ctx.strokeStyle = '#ff4d5e'; ctx.lineWidth = 2; ctx.setLineDash([5, 4]);
      ctx.strokeRect(px + hw * 0.36, cy + hh * 0.42, hw * 0.28, hh * 0.3); ctx.setLineDash([]);
      ctx.restore();
      cy += hh + 30;
      ctx.font = `13px ${SANS}`;
      [['#7c6cff', 'Region recording keeps a live outline on screen.'], ['#ff7e9d', 'Pause and resume without splitting the file.'], ['#f0a500', 'New: OCR, colour picker and GIF export.']].forEach(([c, s]) => {
        ctx.fillStyle = c; ctx.beginPath(); ctx.arc(px + 4, cy - 4.5, 3, 0, 7); ctx.fill();
        ctx.fillStyle = '#383d49'; ctx.fillText(s, px + 16, cy); reg(s, px + 16, cy, 13, ctx.measureText(s).width);
        cy += 22;
      });
      cy += 8;
      let tagx = px;
      ctx.font = `600 11px ${SANS}`;
      [['Wayland', '#e7f8ef', '#178a55'], ['X11', '#e8f1ff', '#2b66cc'], ['PipeWire', '#fff1e0', '#b76200']].forEach(([s, bg, fg]) => {
        const tw = ctx.measureText(s).width + 18;
        rr(ctx, tagx, cy - 14, tw, 22, 11); ctx.fillStyle = bg; ctx.fill();
        ctx.fillStyle = fg; ctx.fillText(s, tagx + 9, cy + 1); reg(s, tagx + 9, cy + 1, 11, tw - 18);
        tagx += tw + 6;
      });
      cy += 24;
      rr(ctx, px, cy, 172, 34, 8); ctx.fillStyle = '#7c6cff'; ctx.fill();
      ctx.font = `600 13px ${SANS}`; ctx.fillStyle = '#fff';
      ctx.fillText('Download for Linux', px + 22, cy + 22); reg('Download for Linux', px + 22, cy + 22, 13, ctx.measureText('Download for Linux').width);
      ctx.restore();
    }

    // Terminal
    {
      const x = W * 0.28, y = H * 0.6, w = W * 0.42, h = H * 0.3;
      win(x, y, w, h, 'zsh — recap-qt', { bg: 'rgba(12,14,19,.97)' });
      ctx.font = `12.5px ${MONO}`;
      const lines = termLines(t);
      const lh = 18, maxL = Math.max(1, Math.floor((h - 52) / lh));
      const vis = lines.slice(-maxL);
      let ly = y + 58;
      vis.forEach((segs, i) => {
        let cx = x + 16, full = '';
        for (const { s, c } of segs) { ctx.fillStyle = c; ctx.fillText(s, cx, ly); cx += ctx.measureText(s).width; full += s; }
        reg(full, x + 16, ly, 12.5, cx - x - 16);
        if (i === vis.length - 1 && Math.floor(t * 2) % 2 === 0) { ctx.fillStyle = '#e9ebf1'; ctx.fillRect(cx + 2, ly - 11, 7, 14); }
        ly += lh;
      });
      ctx.restore();
    }

    // Dock
    {
      const icons = [['#5ab8ff', '#2266dd'], ['#ff8f6b', '#e2453c'], ['#4fe0a3', '#119e63'], ['#ffd54a', '#f09a00'], ['#b383ff', '#6d3fe0'], ['#3a3f4c', '#14161c'], ['#ff6fae', '#d1307a']];
      const s = 44, gap = 10, n = icons.length;
      const dw = n * s + (n - 1) * gap + 24, dx = (W - dw) / 2, dy = H - s - 24;
      rr(ctx, dx, dy - 12, dw, s + 24, 18); ctx.fillStyle = 'rgba(18,20,28,.55)'; ctx.fill();
      ctx.strokeStyle = 'rgba(255,255,255,.12)'; ctx.lineWidth = 1; ctx.stroke();
      icons.forEach(([a, b], i) => {
        const ix = dx + 12 + i * (s + gap);
        const ig = ctx.createLinearGradient(ix, dy, ix, dy + s);
        ig.addColorStop(0, a); ig.addColorStop(1, b);
        rr(ctx, ix, dy, s, s, 11); ctx.fillStyle = ig; ctx.fill();
        ctx.fillStyle = 'rgba(255,255,255,.88)'; ctx.strokeStyle = 'rgba(255,255,255,.88)'; ctx.lineWidth = 2.5;
        const c = ix + s / 2, m = dy + s / 2;
        if (i % 3 === 0) { ctx.beginPath(); ctx.arc(c, m, 9, 0, 7); ctx.stroke(); }
        else if (i % 3 === 1) { rr(ctx, c - 9, m - 7, 18, 14, 3); ctx.stroke(); }
        else { ctx.beginPath(); ctx.moveTo(c - 8, m + 7); ctx.lineTo(c, m - 8); ctx.lineTo(c + 8, m + 7); ctx.closePath(); ctx.fill(); }
        if (i < 3) { ctx.fillStyle = 'rgba(255,255,255,.7)'; ctx.beginPath(); ctx.arc(c, dy + s + 6, 2, 0, 7); ctx.fill(); }
      });
    }

    if (opts.cursor) {
      drawCursor(ctx, W * (0.52 + 0.28 * Math.sin(t * 0.6)), H * (0.5 + 0.22 * Math.sin(t * 0.9 + 1)));
    }
    ctx.restore();

    // Drop text hidden behind windows that sit above it
    const visible = texts.filter((tx) => {
      const cx = tx.x + tx.w / 2, cy = tx.y + tx.h / 2;
      return !windows.some((w) => w.z > tx.z && cx > w.x && cx < w.x + w.w && cy > w.y && cy < w.y + w.h);
    });
    return { texts: visible, windows: windows.map(({ x, y, w, h, title }) => ({ x, y, w, h, title })) };
  }

  /* Group text items inside a rectangle into lines — the mock "OCR". */
  function ocr(texts, r) {
    const inside = texts
      .filter((t) => {
        const cx = t.x + t.w / 2, cy = t.y + t.h / 2;
        return cx > r.x && cx < r.x + r.w && cy > r.y && cy < r.y + r.h;
      })
      .sort((a, b) => a.y - b.y || a.x - b.x);
    const lines = [];
    for (const t of inside) {
      const ln = lines.find((l) => Math.abs(l.y - t.y) < t.h * 0.5);
      if (ln) ln.items.push(t); else lines.push({ y: t.y, items: [t] });
    }
    const text = lines.map((l) => l.items.sort((a, b) => a.x - b.x).map((t) => t.text).join('   ')).join('\n');
    return { items: inside, text };
  }

  window.Desktop = { draw, ocr, drawCursor, SANS, MONO };
})();
