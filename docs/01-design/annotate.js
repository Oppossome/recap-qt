/* Recap mockups — annotation engine shared by the capture tool and the image editor.
   Shapes live in the canvas' pixel space (same space as `base`). Pages own the
   final render: they call ann.drawShapes(ctx) after painting the base image. */
(function () {
  const TOOLS = {
    select: { icon: 'cursor', label: 'Select / move', key: 'v' },
    crop: { icon: 'crop', label: 'Crop', key: 'c' },
    pen: { icon: 'pen', label: 'Pen', key: 'p' },
    line: { icon: 'line', label: 'Line', key: 'l' },
    arrow: { icon: 'arrow', label: 'Arrow', key: 'a' },
    rect: { icon: 'rect', label: 'Rectangle', key: 'r' },
    ellipse: { icon: 'ellipse', label: 'Ellipse', key: 'e' },
    highlighter: { icon: 'highlighter', label: 'Highlighter', key: 'h' },
    text: { icon: 'text', label: 'Text', key: 't' },
    step: { icon: 'step', label: 'Step counter', key: 'n' },
    pixelate: { icon: 'pixelate', label: 'Pixelate', key: 'b' },
  };
  const COLORS = ['#ff4d5e', '#ff9f1a', '#ffd23f', '#3ddc97', '#3fa7ff', '#a66bff', '#ff6fae', '#ffffff', '#111318'];
  const SIZES = [{ v: 2, l: 'Thin' }, { v: 4, l: 'Medium' }, { v: 8, l: 'Thick' }];
  const SANS = 'Inter, "Segoe UI", system-ui, -apple-system, sans-serif';

  const norm = (a, b) => ({ x: Math.min(a.x, b.x), y: Math.min(a.y, b.y), w: Math.abs(a.x - b.x), h: Math.abs(a.y - b.y) });
  const inR = (p, r, pad = 0) => p.x >= r.x - pad && p.x <= r.x + r.w + pad && p.y >= r.y - pad && p.y <= r.y + r.h + pad;
  const isTyping = (e) => /INPUT|TEXTAREA|SELECT/.test(e.target.tagName) || e.target.isContentEditable;
  const isFree = (t) => t === 'pen' || t === 'highlighter';

  function contrast(hex) {
    const m = /^#?([0-9a-f]{6})$/i.exec(hex);
    if (!m) return '#fff';
    const n = parseInt(m[1], 16);
    const l = 0.299 * (n >> 16) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255);
    return l > 165 ? '#111318' : '#ffffff';
  }

  const measureCtx = document.createElement('canvas').getContext('2d');

  class Annotator {
    constructor({ canvas, base, unit = 1, clip, onChange, tool = 'arrow' }) {
      this.canvas = canvas;
      this.base = base;
      this.unit = unit;
      this.clip = clip || (() => null);
      this.onChange = onChange || (() => {});
      this.tool = tool;
      this.color = COLORS[0];
      this.size = 4;
      this.shapes = [];
      this.past = [];
      this.future = [];
      this.draft = null;
      this.selected = null;
      this.drag = null;
      this.pendingCrop = null;
      this.textEl = null;
      this.enabled = true;
      this.allowed = Object.keys(TOOLS);
      this.subs = [];
      canvas.addEventListener('pointerdown', (e) => this.down(e));
      window.addEventListener('pointermove', (e) => this.move(e));
      window.addEventListener('pointerup', (e) => this.up(e));
      window.addEventListener('keydown', (e) => this.key(e));
    }

    /* --- state --- */
    sub(fn) { this.subs.push(fn); fn(this); }
    emit() { this.subs.forEach((f) => f(this)); }
    changed() { this.onChange(); }

    setTool(t) {
      this.commitText();
      this.tool = t;
      this.selected = null;
      if (t !== 'crop') this.pendingCrop = null;
      this.emit(); this.changed();
    }
    setColor(c) {
      this.color = c;
      if (this.selected) { this.snapshot(); this.selected.color = c; }
      this.emit(); this.changed();
    }
    setSize(s) {
      this.size = s;
      if (this.selected) { this.snapshot(); this.selected.size = s; }
      this.emit(); this.changed();
    }
    current() { return { s: JSON.stringify(this.shapes), b: this.base }; }
    snapshot() {
      this.past.push(this.current());
      if (this.past.length > 200) this.past.shift();
      this.future = [];
      this.emit();
    }
    restore(st) { this.shapes = JSON.parse(st.s); this.base = st.b; this.selected = null; }
    undo() {
      this.commitText();
      if (!this.past.length) return;
      this.future.push(this.current());
      this.restore(this.past.pop());
      this.emit(); this.changed();
    }
    redo() {
      if (!this.future.length) return;
      this.past.push(this.current());
      this.restore(this.future.pop());
      this.emit(); this.changed();
    }
    reset() {
      this.shapes = []; this.past = []; this.future = [];
      this.selected = null; this.draft = null; this.pendingCrop = null;
      this.emit();
    }
    deleteSelected() {
      if (!this.selected) return;
      this.snapshot();
      this.shapes = this.shapes.filter((s) => s !== this.selected);
      this.selected = null;
      this.changed();
    }

    /* --- coordinates --- */
    pt(e) {
      const r = this.canvas.getBoundingClientRect();
      return { x: ((e.clientX - r.left) * this.canvas.width) / r.width, y: ((e.clientY - r.top) * this.canvas.height) / r.height };
    }
    toClient(p) {
      const r = this.canvas.getBoundingClientRect();
      const sc = r.width / this.canvas.width;
      return { x: r.left + p.x * sc, y: r.top + p.y * sc, scale: sc };
    }

    /* --- input --- */
    down(e) {
      if (!this.enabled || e.button !== 0 || !this.tool) return;
      const p = this.pt(e);
      const clip = this.clip();
      if (clip && !inR(p, clip)) return;
      if (this.textEl) { this.commitText(); return; }
      const T = this.tool;
      if (T === 'text') { e.preventDefault(); this.startText(p); return; }
      if (T === 'step') {
        this.snapshot();
        this.shapes.push({ type: 'step', color: this.color, size: this.size, u: this.unit, points: [p], n: this.nextStep() });
        this.changed();
        return;
      }
      if (T === 'select') {
        this.selected = this.hit(p);
        this.drag = this.selected ? { last: p, moved: false } : null;
        if (this.selected) { this.color = this.selected.color; this.size = this.selected.size; this.emit(); }
        this.changed();
        return;
      }
      if (T === 'crop') this.pendingCrop = null;
      this.draft = { type: T, color: this.color, size: this.size, u: this.unit, points: isFree(T) ? [p] : [p, { ...p }] };
      this.changed();
    }
    move(e) {
      if (this.drag) {
        const p = this.pt(e);
        if (!this.drag.moved) { this.snapshot(); this.drag.moved = true; }
        const dx = p.x - this.drag.last.x, dy = p.y - this.drag.last.y;
        this.selected.points.forEach((q) => { q.x += dx; q.y += dy; });
        this.drag.last = p;
        this.changed();
        return;
      }
      if (!this.draft) return;
      let p = this.pt(e);
      const d = this.draft;
      if (isFree(d.type)) {
        const l = d.points[d.points.length - 1];
        if (Math.hypot(p.x - l.x, p.y - l.y) > 1.5 * this.unit) d.points.push(p);
      } else {
        const a = d.points[0];
        if (e.shiftKey) {
          if (d.type === 'line' || d.type === 'arrow') {
            const step = Math.PI / 4;
            const ang = Math.round(Math.atan2(p.y - a.y, p.x - a.x) / step) * step;
            const len = Math.hypot(p.x - a.x, p.y - a.y);
            p = { x: a.x + Math.cos(ang) * len, y: a.y + Math.sin(ang) * len };
          } else {
            const s = Math.max(Math.abs(p.x - a.x), Math.abs(p.y - a.y));
            p = { x: a.x + Math.sign(p.x - a.x || 1) * s, y: a.y + Math.sign(p.y - a.y || 1) * s };
          }
        }
        d.points[1] = p;
      }
      this.changed();
    }
    up() {
      if (this.drag) { this.drag = null; return; }
      if (!this.draft) return;
      const d = this.draft;
      this.draft = null;
      const [a, b] = d.points;
      const tiny = isFree(d.type) ? d.points.length < 2 : Math.hypot(b.x - a.x, b.y - a.y) < 4 * this.unit;
      if (tiny) { this.changed(); return; }
      if (d.type === 'crop') { this.pendingCrop = norm(a, b); this.emit(); this.changed(); return; }
      this.snapshot();
      this.shapes.push(d);
      this.changed();
    }
    key(e) {
      if (!this.enabled || isTyping(e)) return;
      const mod = e.ctrlKey || e.metaKey;
      const k = e.key.toLowerCase();
      if (mod && k === 'z') { e.preventDefault(); e.shiftKey ? this.redo() : this.undo(); return; }
      if (mod && k === 'y') { e.preventDefault(); this.redo(); return; }
      if ((e.key === 'Delete' || e.key === 'Backspace') && this.selected) { e.preventDefault(); this.deleteSelected(); return; }
      if (!mod && !e.altKey && k.length === 1) {
        const t = this.allowed.find((name) => TOOLS[name].key === k);
        if (t) { e.preventDefault(); this.setTool(t); }
      }
    }

    /* --- text entry --- */
    fontSize(size, u) { return (12 + size * 3) * u; }
    startText(p) {
      const ta = document.createElement('textarea');
      ta.className = 'annot-text';
      ta.rows = 1;
      ta.spellcheck = false;
      const c = this.toClient(p);
      const fs = this.fontSize(this.size, this.unit) * c.scale;
      Object.assign(ta.style, { left: c.x + 'px', top: c.y + 'px', fontSize: fs + 'px', color: this.color, height: fs * 1.2 + 'px', width: '40px' });
      document.body.appendChild(ta);
      const fit = () => {
        measureCtx.font = `600 ${fs}px ${SANS}`;
        const lines = ta.value.split('\n');
        const w = Math.max(...lines.map((l) => measureCtx.measureText(l).width));
        ta.style.width = Math.max(40, w + fs * 0.6) + 'px';
        ta.style.height = lines.length * fs * 1.2 + 'px';
      };
      ta.addEventListener('input', fit);
      ta.addEventListener('keydown', (ev) => {
        ev.stopPropagation();
        if (ev.key === 'Escape') { ta.value = ''; this.commitText(); }
        else if (ev.key === 'Enter' && !ev.shiftKey) { ev.preventDefault(); this.commitText(); }
      });
      ta.addEventListener('blur', () => this.commitText());
      this.textEl = { ta, p, color: this.color, size: this.size, u: this.unit };
      setTimeout(() => ta.focus(), 0);
    }
    commitText() {
      const t = this.textEl;
      if (!t) return;
      this.textEl = null;
      const v = t.ta.value.replace(/\s+$/, '');
      t.ta.remove();
      if (v) {
        this.snapshot();
        this.shapes.push({ type: 'text', color: t.color, size: t.size, u: t.u, points: [t.p], text: v });
      }
      this.changed();
    }

    /* --- geometry --- */
    nextStep() { return 1 + this.shapes.filter((s) => s.type === 'step').reduce((m, s) => Math.max(m, s.n), 0); }
    stepR(s) { return (10 + s.size * 1.5) * (s.u || 1); }
    bbox(s) {
      const u = s.u || 1;
      if (s.type === 'text') {
        const fs = this.fontSize(s.size, u);
        measureCtx.font = `600 ${fs}px ${SANS}`;
        const lines = s.text.split('\n');
        const w = Math.max(...lines.map((l) => measureCtx.measureText(l).width));
        return { x: s.points[0].x, y: s.points[0].y, w, h: lines.length * fs * 1.2 };
      }
      if (s.type === 'step') {
        const r = this.stepR(s);
        return { x: s.points[0].x - r, y: s.points[0].y - r, w: r * 2, h: r * 2 };
      }
      const xs = s.points.map((p) => p.x), ys = s.points.map((p) => p.y);
      const pad = s.type === 'highlighter' ? s.size * u * 2.5 : s.size * u / 2;
      const x = Math.min(...xs) - pad, y = Math.min(...ys) - pad;
      return { x, y, w: Math.max(...xs) - x + pad, h: Math.max(...ys) - y + pad };
    }
    hit(p) {
      for (let i = this.shapes.length - 1; i >= 0; i--) {
        if (inR(p, this.bbox(this.shapes[i]), 6 * this.unit)) return this.shapes[i];
      }
      return null;
    }

    /* --- rendering --- */
    drawShapes(ctx, { clean = false } = {}) {
      const clip = this.clip();
      ctx.save();
      if (clip) { ctx.beginPath(); ctx.rect(clip.x, clip.y, clip.w, clip.h); ctx.clip(); }
      for (const s of this.shapes) this.drawShape(ctx, s);
      if (this.draft && this.draft.type !== 'crop') this.drawShape(ctx, this.draft);
      if (!clean && this.selected) {
        const b = this.bbox(this.selected), u = this.unit, m = 5 * u;
        ctx.setLineDash([5 * u, 4 * u]);
        ctx.strokeStyle = '#a99dff'; ctx.lineWidth = 1.5 * u;
        ctx.strokeRect(b.x - m, b.y - m, b.w + m * 2, b.h + m * 2);
        ctx.setLineDash([]);
      }
      ctx.restore();
      if (!clean) {
        const c = this.draft && this.draft.type === 'crop' ? norm(this.draft.points[0], this.draft.points[1]) : this.pendingCrop;
        if (c) this.drawCrop(ctx, c);
      }
    }

    drawCrop(ctx, c) {
      const u = this.unit;
      ctx.save();
      ctx.beginPath();
      ctx.rect(0, 0, ctx.canvas.width, ctx.canvas.height);
      ctx.rect(c.x, c.y, c.w, c.h);
      ctx.fillStyle = 'rgba(0,0,0,.58)';
      ctx.fill('evenodd');
      ctx.strokeStyle = 'rgba(255,255,255,.3)'; ctx.lineWidth = 1 * u;
      for (let i = 1; i < 3; i++) {
        ctx.beginPath(); ctx.moveTo(c.x + (c.w * i) / 3, c.y); ctx.lineTo(c.x + (c.w * i) / 3, c.y + c.h); ctx.stroke();
        ctx.beginPath(); ctx.moveTo(c.x, c.y + (c.h * i) / 3); ctx.lineTo(c.x + c.w, c.y + (c.h * i) / 3); ctx.stroke();
      }
      ctx.strokeStyle = '#fff'; ctx.lineWidth = 2 * u;
      ctx.strokeRect(c.x, c.y, c.w, c.h);
      const L = Math.min(18 * u, c.w / 3, c.h / 3);
      ctx.lineWidth = 4 * u;
      [[c.x, c.y, 1, 1], [c.x + c.w, c.y, -1, 1], [c.x, c.y + c.h, 1, -1], [c.x + c.w, c.y + c.h, -1, -1]].forEach(([x, y, sx, sy]) => {
        ctx.beginPath(); ctx.moveTo(x, y + L * sy); ctx.lineTo(x, y); ctx.lineTo(x + L * sx, y); ctx.stroke();
      });
      ctx.restore();
    }

    drawShape(ctx, s) {
      const u = s.u || 1, lw = s.size * u;
      const P = s.points, a = P[0], b = P[1];
      ctx.save();
      ctx.strokeStyle = ctx.fillStyle = s.color;
      ctx.lineWidth = lw;
      ctx.lineCap = 'round';
      ctx.lineJoin = 'round';
      switch (s.type) {
        case 'highlighter':
          ctx.globalAlpha = 0.38;
          ctx.lineWidth = lw * 4 + 6 * u;
          ctx.lineCap = 'butt';
        // falls through: same path as pen
        case 'pen': {
          ctx.beginPath();
          ctx.moveTo(a.x, a.y);
          for (let i = 1; i < P.length - 1; i++) {
            ctx.quadraticCurveTo(P[i].x, P[i].y, (P[i].x + P[i + 1].x) / 2, (P[i].y + P[i + 1].y) / 2);
          }
          const l = P[P.length - 1];
          ctx.lineTo(l.x, l.y);
          ctx.stroke();
          break;
        }
        case 'line':
          ctx.beginPath(); ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y); ctx.stroke();
          break;
        case 'arrow': {
          const ang = Math.atan2(b.y - a.y, b.x - a.x);
          const len = Math.hypot(b.x - a.x, b.y - a.y);
          const hl = Math.min(len * 0.6, 12 * u + lw * 3), hw = hl * 0.6;
          const cos = Math.cos(ang), sin = Math.sin(ang);
          ctx.shadowColor = 'rgba(0,0,0,.3)'; ctx.shadowBlur = 4 * u; ctx.shadowOffsetY = 1 * u;
          ctx.beginPath(); ctx.moveTo(a.x, a.y); ctx.lineTo(b.x - cos * hl * 0.8, b.y - sin * hl * 0.8); ctx.stroke();
          ctx.beginPath();
          ctx.moveTo(b.x, b.y);
          ctx.lineTo(b.x - cos * hl - sin * hw, b.y - sin * hl + cos * hw);
          ctx.lineTo(b.x - cos * hl + sin * hw, b.y - sin * hl - cos * hw);
          ctx.closePath();
          ctx.lineWidth = Math.max(1, lw * 0.5);
          ctx.fill(); ctx.stroke();
          break;
        }
        case 'rect': {
          const r = norm(a, b);
          ctx.beginPath(); ctx.roundRect(r.x, r.y, r.w, r.h, 3 * u); ctx.stroke();
          break;
        }
        case 'ellipse': {
          const r = norm(a, b);
          ctx.beginPath(); ctx.ellipse(r.x + r.w / 2, r.y + r.h / 2, r.w / 2, r.h / 2, 0, 0, Math.PI * 2); ctx.stroke();
          break;
        }
        case 'text': {
          const fs = this.fontSize(s.size, u);
          ctx.font = `600 ${fs}px ${SANS}`;
          ctx.textBaseline = 'top';
          ctx.shadowColor = 'rgba(0,0,0,.45)'; ctx.shadowBlur = 4 * u; ctx.shadowOffsetY = 1 * u;
          s.text.split('\n').forEach((ln, i) => ctx.fillText(ln, a.x + 2 * u, a.y + i * fs * 1.2 + fs * 0.08));
          break;
        }
        case 'step': {
          const r = this.stepR(s);
          ctx.shadowColor = 'rgba(0,0,0,.35)'; ctx.shadowBlur = 6 * u; ctx.shadowOffsetY = 2 * u;
          ctx.beginPath(); ctx.arc(a.x, a.y, r, 0, Math.PI * 2); ctx.fill();
          ctx.shadowColor = 'transparent';
          ctx.lineWidth = 2 * u; ctx.strokeStyle = 'rgba(255,255,255,.92)'; ctx.stroke();
          ctx.fillStyle = contrast(s.color);
          ctx.font = `700 ${r * 1.1}px ${SANS}`;
          ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
          ctx.fillText(String(s.n), a.x, a.y + r * 0.06);
          break;
        }
        case 'pixelate': {
          const base = this.base;
          let r = norm(a, b);
          if (base) {
            const x0 = Math.max(0, r.x), y0 = Math.max(0, r.y);
            r = { x: x0, y: y0, w: Math.min(base.width, r.x + r.w) - x0, h: Math.min(base.height, r.y + r.h) - y0 };
          }
          if (base && r.w >= 1 && r.h >= 1) {
            const bs = Math.max(4, (s.size * 2 + 4) * u);
            const sw = Math.max(1, Math.ceil(r.w / bs)), sh = Math.max(1, Math.ceil(r.h / bs));
            const tmp = Annotator.tmp || (Annotator.tmp = document.createElement('canvas'));
            tmp.width = sw; tmp.height = sh;
            tmp.getContext('2d').drawImage(base, r.x, r.y, r.w, r.h, 0, 0, sw, sh);
            ctx.imageSmoothingEnabled = false;
            ctx.drawImage(tmp, 0, 0, sw, sh, r.x, r.y, r.w, r.h);
          }
          break;
        }
      }
      ctx.restore();
    }
  }

  /* Toolbar: tool buttons + colour/size popover + undo/redo. */
  function buildToolbar(el, ann, { tools, vertical = false, popDir = 'up' }) {
    ann.allowed = tools;
    el.classList.add('annot-bar', vertical ? 'vertical' : 'horizontal');
    const btn = (t) => `<button class="ibtn" data-tool="${t}" data-tip="${TOOLS[t].label}   ${TOOLS[t].key.toUpperCase()}">${UI.icon(TOOLS[t].icon)}</button>`;
    el.innerHTML = `
      <div class="grp tools">${tools.map(btn).join('')}</div>
      <div class="sep"></div>
      <div class="grp style">
        <button class="ibtn style-btn" data-tip="Colour & stroke"><span class="swatch-dot"></span></button>
        <div class="pop style-pop pop-${popDir}">
          <div class="pop-label">Colour</div>
          <div class="colors">${COLORS.map((c) => `<button class="sw" data-color="${c}" style="--c:${c}" aria-label="${c}"></button>`).join('')}<label class="sw custom" title="Custom colour"><input type="color" value="#7c6cff"></label></div>
          <div class="pop-label">Stroke</div>
          <div class="sizes">${SIZES.map((s) => `<button class="sz" data-size="${s.v}"><i style="width:${3 + s.v * 1.5}px;height:${3 + s.v * 1.5}px"></i>${s.l}</button>`).join('')}</div>
        </div>
      </div>
      <div class="sep"></div>
      <div class="grp hist">
        <button class="ibtn" data-act="undo" data-tip="Undo   Ctrl+Z">${UI.icon('undo')}</button>
        <button class="ibtn" data-act="redo" data-tip="Redo   Ctrl+Shift+Z">${UI.icon('redo')}</button>
      </div>`;
    const pop = el.querySelector('.style-pop');
    el.addEventListener('click', (e) => {
      const b = e.target.closest('button');
      if (!b) return;
      if (b.dataset.tool) ann.setTool(b.dataset.tool);
      else if (b.classList.contains('style-btn')) pop.classList.toggle('open');
      else if (b.dataset.color) ann.setColor(b.dataset.color);
      else if (b.dataset.size) ann.setSize(+b.dataset.size);
      else if (b.dataset.act === 'undo') ann.undo();
      else if (b.dataset.act === 'redo') ann.redo();
    });
    el.querySelector('input[type=color]').addEventListener('input', (e) => ann.setColor(e.target.value));
    document.addEventListener('pointerdown', (e) => { if (!e.target.closest('.grp.style')) pop.classList.remove('open'); });
    ann.sub((a) => {
      el.querySelectorAll('[data-tool]').forEach((b) => b.classList.toggle('active', b.dataset.tool === a.tool));
      el.querySelector('.swatch-dot').style.setProperty('--c', a.color);
      el.querySelectorAll('.sw[data-color]').forEach((b) => b.classList.toggle('on', b.dataset.color === a.color));
      el.querySelectorAll('.sz').forEach((b) => b.classList.toggle('on', +b.dataset.size === a.size));
      el.querySelector('[data-act=undo]').disabled = !a.past.length;
      el.querySelector('[data-act=redo]').disabled = !a.future.length;
    });
    return { setPopDir(dir) { pop.className = `pop style-pop pop-${dir}${pop.classList.contains('open') ? ' open' : ''}`; } };
  }

  window.Annot = { Annotator, buildToolbar, TOOLS, COLORS, norm, inR };
})();
