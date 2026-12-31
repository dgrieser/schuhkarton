/* Schuhkarton — single page app (no build step) */
'use strict';
(() => {
  // ---------------------------------------------------------------------------
  // helpers
  // ---------------------------------------------------------------------------
  const $ = (s, el = document) => el.querySelector(s);
  const $$ = (s, el = document) => [...el.querySelectorAll(s)];
  const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const icon = (name, cls = '') => `<svg class="i ${cls}"><use href="#i-${name}"/></svg>`;
  // progress as a ring: a thin track, the share done drawn around it from the top (f: 0 … 1)
  const ring = (f, cls = '') => {
    const p = Math.max(0, Math.min(100, (Number(f) || 0) * 100));
    return `<svg class="ring ${cls}" viewBox="0 0 24 24" aria-hidden="true"><circle class="rt" cx="12" cy="12" r="9.5" pathLength="100"/>`
      + `<circle class="rv${p < 0.5 ? ' zero' : ''}" cx="12" cy="12" r="9.5" pathLength="100" stroke-dasharray="${p.toFixed(1)} 100"/></svg>`;
  };
  // Pause bulk work across gaps between requests. A hidden or abandoned
  // tab must not keep the Pi awake. Buffered playback still counts.
  let lastActive = 0;
  function active() {
    if (document.hidden || Date.now() - lastActive < 15000) return;
    lastActive = Date.now();
    fetch('/api/active', { method: 'POST' }).catch(() => {});
  }
  for (const type of ['pointerdown', 'keydown', 'scroll', 'visibilitychange', 'pageshow'])
    addEventListener(type, active, { capture: true, passive: true });
  document.addEventListener('timeupdate', (e) => {
    if (e.target.matches?.('#viewer video, .quiz video') && !e.target.paused) active();
  }, true);
  active();

  // forms that only group fields (password managers): Enter submits nothing
  document.addEventListener('submit', (e) => { if (e.target.matches?.('form[data-nosubmit]')) e.preventDefault(); });
  const store = {
    get(k, d) { try { const v = localStorage.getItem('schuhkarton-' + k); return v === null ? d : JSON.parse(v); } catch { return d; } },
    set(k, v) { try { localStorage.setItem('schuhkarton-' + k, JSON.stringify(v)); } catch { /* private mode */ } },
  };
  const debounce = (fn, ms) => { let tm; return (...a) => { clearTimeout(tm); tm = setTimeout(() => fn(...a), ms); }; };
  const clamp = (v, a, b) => Math.max(a, Math.min(b, v));
  // language (web/i18n.js): German texts are the keys
  const LANG = window.skLang || 'de';
  const EN = LANG === 'en';
  const t = window.skT || ((s) => s);
  // the loading animation: the logo in the colour the page shows, opening and closing
  const loader = (cls = '') => `<img class="loader ${cls}" alt="${esc(t('Wird geladen …'))}" src="${esc((document.querySelector('img.logo')?.getAttribute('src') || '/assets/logo/aqua.svg').replace(/\.svg$/, '-loading.svg'))}">`;
  const loading = () => `<div class="loading">${loader()}</div>`;
  const nf = new Intl.NumberFormat(window.skLocale);
  const num = (n) => nf.format(n);
  // counted text: pl(3, '{n} Foto', '{n} Fotos') → "3 Fotos" / "3 photos"
  const pl = (n, one, many) => t(n === 1 ? one : many, { n: num(n) });

  const MONTHS_DE = ['Januar', 'Februar', 'März', 'April', 'Mai', 'Juni', 'Juli', 'August', 'September', 'Oktober', 'November', 'Dezember'];
  const DAYS_DE = ['Sonntag', 'Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag', 'Samstag'];
  const MONTHS = EN ? ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'] : MONTHS_DE;
  const DAYS = EN ? ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'] : DAYS_DE;
  const dt = (ts) => new Date(ts * 1000); // capture times are wall-clock values stored as UTC
  const fmtMonth = (ts) => { const d = dt(ts); return `${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`; };
  const fmtDay = (ts) => {
    const d = dt(ts);
    return EN ? `${DAYS[d.getUTCDay()].slice(0, 3)}, ${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`
      : `${DAYS[d.getUTCDay()].slice(0, 2)}., ${d.getUTCDate()}. ${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`;
  };
  const fmtLong = (ts) => {
    const d = dt(ts);
    return EN ? `${DAYS[d.getUTCDay()]}, ${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`
      : `${DAYS[d.getUTCDay()]}, ${d.getUTCDate()}. ${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`;
  };
  const fmtTime = (ts) => { const d = dt(ts); return `${String(d.getUTCHours()).padStart(2, '0')}:${String(d.getUTCMinutes()).padStart(2, '0')}`; };
  const fmtDur = (s) => { s = Math.round(s || 0); const m = Math.floor(s / 60); return m >= 60 ? `${Math.floor(m / 60)}:${String(m % 60).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}` : `${m}:${String(s % 60).padStart(2, '0')}`; };
  const fmtSize = (b) => b > 1e9 ? `${window.skFixed(b / 1e9, 2)} GB` : b > 1e6 ? `${window.skFixed(b / 1e6, 1)} MB` : `${Math.round(b / 1e3)} KB`;
  const years = (a, b) => { const x = dt(a).getUTCFullYear(), y = dt(b).getUTCFullYear(); return x === y ? `${x}` : `${x}–${y}`; };
  const plural = (n, one, many) => `${num(n)} ${n === 1 ? one : many}`;
  const markSnip = (s) => esc(s).replace(/\x01/g, '<mark>').replace(/\x02/g, '</mark>');

  let toastT;
  // toast(msg) shows a short note; with action and onAction it gets a button (e.g. "Rückgängig"),
  // with action a list of [label, onAction] a button each.
  // ms: how long it stays (default: longer with a button). The one kind of message everywhere.
  function toast(msg, action, onAction, ms) {
    const el = $('#toast');
    swipeToast(el);
    clearTimeout(el.goneT);
    el.style.transform = el.style.opacity = el.style.transition = '';
    const acts = !action ? [] : Array.isArray(action) ? action : [[action, onAction]];
    el.innerHTML = `<span>${esc(msg)}</span>${acts.map(([l]) => `<button type="button">${esc(l)}</button>`).join('')}`;
    el.classList.toggle('act', acts.length > 0);
    // over the viewer or a quick round at the top: the buttons, names and faces are below
    el.classList.toggle('at-top', !!document.querySelector('#viewer:not([hidden]), .quiz, .dp-cmp'));
    el.classList.add('on');
    clearTimeout(toastT);
    toastT = setTimeout(() => el.classList.remove('on'), ms || (acts.length ? 10000 : 2400));
    el.querySelectorAll('button').forEach((b, i) => { b.onclick = () => { el.classList.remove('on'); acts[i][1](); }; });
  }

  // on a touch screen a toast can be swiped away: sideways or down (once per element)
  function swipeToast(el) {
    if (el.swipe || !isTouch) return;
    el.swipe = true;
    let st = null;
    const at = (dx, dy) => `translateX(calc(-50% + ${dx}px)) translateY(${dy}px)`;
    el.addEventListener('pointerdown', (e) => {
      if (!el.classList.contains('on') || e.target.closest('button')) return;
      st = { x: e.clientX, y: e.clientY, t: performance.now(), dx: 0, dy: 0, id: e.pointerId, s: el.classList.contains('at-top') ? -1 : 1 };
      el.setPointerCapture(e.pointerId);
      el.style.transition = 'none';
      clearTimeout(toastT); // held: it does not go on its own meanwhile
    });
    el.addEventListener('pointermove', (e) => {
      if (!st || e.pointerId !== st.id) return;
      st.dx = e.clientX - st.x;
      st.dy = (e.clientY - st.y) * st.s; // away from the edge it is at: positive
      // sideways freely, towards its edge freely, away only a little (resisting)
      const dy = st.dy < 0 ? st.dy / 4 : st.dy, far = Math.max(Math.abs(st.dx) / el.offsetWidth, dy / el.offsetHeight / 1.5);
      el.style.transform = at(st.dx, dy * st.s);
      el.style.opacity = String(clamp(1 - far * 0.8, 0.2, 1));
    });
    const end = (e) => {
      if (!st || e.pointerId !== st.id) return;
      const { dx, dy, s } = st, dt = Math.max(1, performance.now() - st.t);
      st = null;
      const side = Math.abs(dx) > Math.max(60, el.offsetWidth * 0.3) || (Math.abs(dx) > 20 && Math.abs(dx) / dt > 0.5);
      const down = !side && (dy > Math.max(30, el.offsetHeight * 0.6) || (dy > 12 && dy / dt > 0.4));
      el.style.transition = 'transform .2s ease, opacity .2s ease';
      if (side || down) {
        el.style.transform = side ? at(Math.sign(dx) * (innerWidth / 2 + el.offsetWidth), dy > 0 ? dy * s : 0) : at(0, (el.offsetHeight + 60) * s);
        el.style.opacity = '0';
        el.goneT = setTimeout(() => { el.classList.remove('on'); el.style.transform = el.style.opacity = el.style.transition = ''; }, 200);
      } else {
        el.style.transform = el.style.opacity = '';
        toastT = setTimeout(() => el.classList.remove('on'), 3000);
      }
    };
    el.addEventListener('pointerup', end);
    el.addEventListener('pointercancel', end);
  }

  // copies text to the clipboard (without the clipboard API: through a hidden field) and says so
  async function copyText(s, done) {
    try {
      await navigator.clipboard.writeText(s);
    } catch {
      const ta = document.createElement('textarea');
      ta.value = s;
      Object.assign(ta.style, { position: 'fixed', opacity: '0', left: '0', top: '0' });
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      ta.remove();
    }
    toast(done);
  }

  // Something that takes a while: after 400 ms the small loading animation
  // shows in its places (.activity: the top bar, the viewer, the header of a
  // full screen view, made with Busy.mark()), never over the content.
  // Requests count unless quiet (polls, background refreshes).
  const Busy = {
    n: 0, timer: 0, on: false,
    start() { if (this.n++ === 0) this.timer = setTimeout(() => this.show(true), 400); },
    end() { if (this.n > 0 && --this.n === 0) { clearTimeout(this.timer); this.show(false); } },
    show(on) { this.on = on; for (const el of document.querySelectorAll('.activity')) el.classList.toggle('on', on); },
    // for a header drawn while something is under way: shown at once then
    mark() { return `<span class="activity${this.on ? ' on' : ''}" aria-hidden="true">${loader()}</span>`; },
  };

  async function api(path, opts) {
    const quiet = opts?.quiet;
    if (!quiet) Busy.start();
    try {
      const r = await fetch(path, opts);
      if (!r.ok) throw new Error(`${r.status} ${await r.text()}`);
      return await r.json();
    } finally {
      if (!quiet) Busy.end();
    }
  }
  const post = (path, body, { quiet = false } = {}) => api(path, { quiet, method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });

  // ---------------------------------------------------------------------------
  // state
  // ---------------------------------------------------------------------------
  const S = {
    items: [], byId: new Map(), version: -1, loadedAt: 0,
    datePreviews: new Map(),
    placePreviews: new Map(), // wizard decisions until a post-save snapshot arrives
    leaving: new Set(), // ids deleted here, kept out of item reloads until the server has done it
    people: [], peopleById: new Map(), peopleInfo: {},
    pending: new Map(), // names given that no person has yet (grouping catches up behind): name -> face {item, idx} or null
    status: null,
    config: {},
    layout: store.get('layout', 'rows'),
    size: 220,
    group: store.get('group', 'month'),
    animate: store.get('animate', false),
    kinds: new Set(['photo', 'video']), // what galleries show: photo, video, doc
    sel: new Set(), selecting: false,
    gallery: null,
  };
  // grid size is remembered per device class
  const devClass = () => (innerWidth <= 720 ? 'phone' : innerWidth <= 1100 ? 'tablet' : 'desktop');
  const DEFAULT_SIZE = { phone: 118, tablet: 170, desktop: 220 };
  S.size = store.get(`size-${devClass()}`, DEFAULT_SIZE[devClass()]);
  const saveSize = () => store.set(`size-${devClass()}`, S.size);
  const canHevc = (() => { const v = document.createElement('video'); return !!(v.canPlayType('video/mp4; codecs="hvc1.1.6.L93.B0"') || v.canPlayType('video/mp4; codecs="hev1.1.6.L93.B0"')); })();
  const isTouch = matchMedia('(hover: none)').matches;
  // keys go to a field that takes text; a slider, a checkbox or a button leaves them to the page
  const isTyping = (el) => !!el.matches?.('textarea, select, [contenteditable], input:not([type=range], [type=checkbox], [type=radio], [type=button], [type=submit], [type=color])');
  // touch: a long press on a button showing only a symbol shows what it does (its title, without
  // the keys); the finger lifting off does not press it
  if (isTouch) {
    let hintT = 0, hold = null, swallow = null, hintEl = null, goneT = 0;
    const keys = /\s*\((?:(?:Esc|Enter|Entf|Shift|[A-Z]|[←→↑↓]|\+)[,\s]*)+\)\s*$/;
    const show = (b) => {
      const text = (b.getAttribute('title') || '').replace(keys, '').trim();
      if (!text) return false;
      if (!hintEl) { hintEl = document.createElement('div'); hintEl.className = 'hold-hint'; hintEl.setAttribute('role', 'tooltip'); document.body.appendChild(hintEl); }
      hintEl.textContent = text;
      hintEl.classList.add('on');
      const r = b.getBoundingClientRect(), w = hintEl.offsetWidth, h = hintEl.offsetHeight;
      const above = r.top - h - 10 >= 8;
      hintEl.style.left = `${clamp(r.left + r.width / 2 - w / 2, 8, innerWidth - w - 8)}px`;
      hintEl.style.top = `${above ? r.top - h - 10 : Math.min(r.bottom + 10, innerHeight - h - 8)}px`;
      navigator.vibrate?.(10);
      return true;
    };
    const hide = () => hintEl?.classList.remove('on');
    addEventListener('pointerdown', (e) => {
      clearTimeout(hintT);
      swallow = hold = null;
      if (e.pointerType === 'mouse') return;
      const b = e.target.closest?.('button[title], a[title], [role="button"][title]');
      // a button with its own long press (a face, a photo) keeps it; one with a text says it already
      if (!b || b.disabled || b.closest('[data-face], .tile') || b.innerText.trim()) return;
      hold = { b, x: e.clientX, y: e.clientY };
      hintT = setTimeout(() => { if (hold?.b === b && show(b)) { swallow = b; clearTimeout(goneT); } }, 480);
    }, true);
    addEventListener('pointermove', (e) => {
      if (hold && Math.abs(e.clientX - hold.x) + Math.abs(e.clientY - hold.y) > 10) { clearTimeout(hintT); hold = null; }
    }, true);
    const up = () => { clearTimeout(hintT); hold = null; if (swallow) { clearTimeout(goneT); goneT = setTimeout(hide, 1600); } };
    addEventListener('pointerup', up, true);
    addEventListener('pointercancel', up, true);
    addEventListener('click', (e) => {
      if (swallow && swallow.contains(e.target)) { e.preventDefault(); e.stopImmediatePropagation(); }
      swallow = null;
    }, true);
    addEventListener('contextmenu', (e) => { if (swallow || hold) e.preventDefault(); }, true);
    addEventListener('scroll', hide, true);
  }
  // a popup that knows how to place itself moves when the keyboard comes or goes
  window.visualViewport?.addEventListener('resize', () => $('#pop')?.position?.());
  // the grip of a bottom sheet: dragging sets the height (set), end(height, start height, speed)
  // follows on release (speed in px per ms, positive = down)
  const gripDrag = (grip, get, set, end) => {
    let drag = null;
    const viewer = () => grip.closest('.viewer') || grip.parentElement;
    grip.addEventListener('pointerdown', (e) => {
      if (e.button || e.target.closest('button')) return; // a button in the grip is pressed, not dragged
      e.preventDefault();
      grip.setPointerCapture(e.pointerId);
      drag = { y: e.clientY, h: get(), ly: e.clientY, lt: e.timeStamp, v: 0 };
      viewer()?.classList.add('sheet-drag');
    });
    grip.addEventListener('pointermove', (e) => {
      if (!drag) return;
      const dt = e.timeStamp - drag.lt;
      if (dt > 0) drag.v = (e.clientY - drag.ly) / dt;
      drag.ly = e.clientY;
      drag.lt = e.timeStamp;
      set(drag.h - (e.clientY - drag.y));
    });
    const up = (e) => {
      if (!drag) return;
      const { h, lt } = drag;
      const v = e.timeStamp - lt > 120 ? 0 : drag.v; // held still before letting go: no flick
      drag = null;
      viewer()?.classList.remove('sheet-drag');
      end(get(), h, v);
    };
    grip.addEventListener('pointerup', up);
    grip.addEventListener('pointercancel', up);
  };
  // a sheet dragged this low or flicked down closes
  const sheetGone = (now, h, v) => now < 110 || (v > 1.2 && now < h);
  // a dialog as a bottom sheet on a phone: a grip on top sets any height (remembered per kind
  // of dialog, key), a flick down or dragging it nearly closed calls onClose. The grip only
  // shows on a phone; elsewhere the dialog stays as it is.
  const phoneMQ = matchMedia('(max-width: 720px)');
  // min: the least height kept (a number, or a function for a height that follows the content)
  function sheetGrip(box, { key, onClose, min = 160 }) {
    const least = () => (typeof min === 'function' ? min() : min);
    const grip = document.createElement('div');
    grip.className = 'sheet-grip';
    grip.title = t('Ziehen: Höhe ändern');
    box.prepend(grip);
    const menu = box.matches('.vmenu, .adm-menu, .pw-pop');
    const set = (h) => {
      // Short menus stop at their natural height, even with a tall saved size.
      box.style.height = `min(${Math.round(Math.max(h, 0))}px, 100dvh - 24px)`;
      box.style.maxHeight = menu ? 'max-content' : 'none';
    };
    const saved = key ? +store.get(`dlg-h-${key}`, 0) : 0;
    if (saved && phoneMQ.matches) set(Math.max(saved * innerHeight, least()));
    gripDrag(grip, () => box.offsetHeight, set, (now, h, v) => {
      if (sheetGone(now, h, v)) { set(h); onClose(); return; }
      const keep = Math.max(now, least());
      set(keep);
      if (key) store.set(`dlg-h-${key}`, Math.round((keep / innerHeight) * 1000) / 1000);
    });
    return grip;
  }
  // a dialog, menu or popup the browser's back button closes (see Back): close does what its own
  // close button does
  function layer(el, close) {
    el.dataset.layer = '';
    el.skClose = close;
    return el;
  }
  // menu: a small list of actions next to a button (a phone: a sheet at the bottom). entries:
  // { icon, label, run, danger }, or { head, sub } for a line on top that is not an action
  // Pass form controls instead of actions for a compact settings dialog.
  function menu(anchor, entries, controls) {
    if (anchor && Date.now() - (anchor.menuShut || 0) < 400) return; // its button pressed again: closed, stays closed
    $('.adm-menu')?.skClose();
    const m = document.createElement('div');
    m.className = anchor?.classList?.contains('scope') ? 'adm-menu scope-menu' : 'adm-menu';
    m.setAttribute('role', controls ? 'dialog' : 'menu');
    if (controls) {
      m.setAttribute('aria-label', anchor.title);
      for (const control of controls) {
        const label = document.createElement('label');
        label.textContent = control.getAttribute('aria-label');
        label.append(control);
        m.append(label);
      }
    } else {
      m.innerHTML = entries.map((e, i) => (e.head !== undefined ? `<div class="mh"><b>${esc(e.head)}</b>${e.sub ? `<small>${esc(e.sub)}</small>` : ''}</div>`
        : `<button type="button" role="menuitem" data-i="${i}" class="${e.danger ? 'danger' : ''}">${icon(e.icon)}<span>${esc(e.label)}</span></button>`)).join('');
    }
    document.body.appendChild(m);
    layer(m, () => { m.remove(); removeEventListener('pointerdown', off, true); });
    const off = (e) => {
      if (m.contains(e.target)) return;
      if (anchor?.contains?.(e.target)) anchor.menuShut = Date.now();
      m.remove();
      removeEventListener('pointerdown', off, true);
    };
    sheetGrip(m, { onClose: () => { m.remove(); removeEventListener('pointerdown', off, true); }, min: 0 });
    if (!phoneMQ.matches) {
      const r = anchor.getBoundingClientRect();
      const w = m.offsetWidth, h = m.offsetHeight;
      // under the button, right-aligned; a button in the left sidebar: left-aligned
      const left = r.left < innerWidth / 3 ? r.left : r.right - w;
      m.style.left = `${clamp(left, 8, innerWidth - w - 8)}px`;
      m.style.top = `${r.bottom + 6 + h > innerHeight - 8 ? Math.max(8, r.top - h - 6) : r.bottom + 6}px`;
    }
    setTimeout(() => { if (m.isConnected) addEventListener('pointerdown', off, true); });
    m.onclick = (e) => {
      const b = e.target.closest('[data-i]');
      if (!b) return;
      m.remove();
      removeEventListener('pointerdown', off, true);
      entries[+b.dataset.i].run();
    };
    // its keys stay in it (Space and Enter press an entry, not the viewer's shortcuts); arrows move
    m.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key === 'Escape') { m.remove(); removeEventListener('pointerdown', off, true); anchor.focus?.(); return; }
      if (controls || (e.key !== 'ArrowDown' && e.key !== 'ArrowUp')) return;
      e.preventDefault();
      const bs = $$('[data-i]', m), i = bs.indexOf(document.activeElement);
      bs[(i + (e.key === 'ArrowDown' ? 1 : bs.length - 1)) % bs.length]?.focus();
    };
    $('select, [data-i]', m)?.focus({ preventScroll: true });
    return m;
  }

  const thumbURL = (it) => `/t/${it.id}/s.jpg?v=${it.v}`;
  const largeURL = (it) => `/t/${it.id}/m.jpg?v=${it.v}`;
  const previewURL = (it) => (it.k === 2 ? `/t/${it.id}/p.mp4?v=${it.v}` : it.lv ? `/t/${it.lv}/p.mp4?v=${it.lk}` : '');
  // A proxy can expose the gallery under a prefix without a root /fr/
  // alias. A missed frame would open the entire video for a still.
  const frameURL = (f) => `${S.me?.home || '/'}fr/${f.item}/${f.ms || 0}?v=${f.v}`;
  const faceURL = (item, idx, v = S.byId.get(item)?.v) => `/f/${item}/${idx}${v ? `?v=${encodeURIComponent(v)}` : ''}`; // v: the crop's version

  // The small image is local. Keep it visible if the NAS preview is
  // slow or unavailable. A late response cannot replace a newer photo.
  function progressive(img, small, large, ready) {
    if (img.dataset.large === large) return;
    img.dataset.large = large;
    img.src = small;
    const full = new Image();
    full.decoding = 'async';
    full.onload = () => {
      if (!img.isConnected || img.dataset.large !== large) return;
      img.src = large;
      ready?.();
    };
    full.onerror = () => { if (img.dataset.large === large) delete img.dataset.large; };
    full.src = large;
  }
  function warmImage(url) {
    if (document.hidden || navigator.connection?.saveData) return;
    const img = new Image();
    img.fetchPriority = 'low';
    img.src = url;
  }

  // Documents (items in folders like "Dokumente", library.documents) are a kind
  // of their own: hidden by default, any mix of photos, videos and documents.
  const KINDS = ['photo', 'video', 'doc'];
  {
    const saved = store.get('kinds', null);
    if (Array.isArray(saved) && saved.some((k) => KINDS.includes(k))) S.kinds = new Set(saved.filter((k) => KINDS.includes(k)));
  }
  const kindOf = (it) => (it.dc ? 'doc' : it.k === 2 ? 'video' : 'photo');
  // Same-named cities and groups share one card and one filter.
  const canonicalPlace = (name) => S.placeAliases?.get(name?.trim().toLowerCase()) || name;
  const placeNames = (it) => {
    it = S.placePreviews.get(it.id) || it;
    const groups = it.vp || [];
    return it.p && !groups.some((s) => s.toLowerCase() === canonicalPlace(it.p).trim().toLowerCase()) ? [it.p, ...groups] : groups;
  };
  const shown = (it) => S.kinds.has(kindOf(it));

  // A slow response from an earlier request cannot replace a newer snapshot.
  let listRequest = 0, listApplied = 0;
  async function loadItems(quiet) {
    const request = ++listRequest;
    const settled = [S.placePreviews, S.datePreviews].map((previews) => ({
      previews, entries: [...previews].filter(([, edit]) => edit.settled),
    }));
    const res = await api('/api/items', { quiet });
    if (request < listApplied) return;
    listApplied = request;
    for (const { previews, entries } of settled) for (const [id, edit] of entries) {
      if (previews.get(id) === edit) previews.delete(id);
    }
    for (const it of res.items) it.dc = !!it.dc; // the server knows the document folders
    // items deleted here whose deletion still waits in the queue stay away until it settled
    const items = S.leaving.size ? res.items.filter((it) => !S.leaving.has(it.id)) : res.items;
    S.placeAliases = new Map(Object.entries(res.placeAliases || {}));
    S.items = items;
    S.byId = new Map(items.map((it) => [it.id, it]));
    if (S.datePreviews.size) {
      for (const [id, edit] of S.datePreviews) {
        const it = S.byId.get(id);
        if (it) Object.assign(it, edit.date);
      }
      items.sort((a, b) => b.t - a.t);
    }
    S.version = res.version;
    S.loadedAt = Date.now();
    updateCounts();
  }

  // replaceIfStill: a page that follows a change (a renamed person has a new id) replaces the one it
  // was made on, but only while that one is still shown: who went elsewhere meanwhile stays there
  function replaceIfStill(was, to) {
    if (location.hash === was) location.replace(to);
  }
  // showHidden shows a hidden group again; back opens the person when it exists again
  async function showHidden(hid, back) {
    const was = location.hash;
    try {
      await post(`/api/people/hidden/${encodeURIComponent(hid)}/show`, {});
    } catch (e) {
      toast(t('Fehler: {e}', { e: String(e.message || e) }));
      return false;
    }
    await loadPeople().catch(() => {});
    await loadItems().catch(() => {});
    toast(t('Wieder sichtbar'));
    if (back && S.peopleById.has(back)) replaceIfStill(was, `#/person/${encodeURIComponent(back)}`);
    return true;
  }
  // people and places: cards in an order and a size of their own, remembered per page
  const CARD = { people: { min: 88, max: 240, step: 8, def: 128 }, places: { min: 150, max: 420, step: 10, def: 210 } };
  const CARD_SORTS = {}; // kind: [[key, label]] of its sort button
  function cardTools(kind, sorts) {
    CARD_SORTS[kind] = sorts;
    const c = CARD[kind];
    return `<label class="zoom" title="${t('Größe')}">${icon(kind === 'people' ? 'people' : 'photos')}<input type="range" min="${c.min}" max="${c.max}" step="${c.step}" value="${store.get(`csize-${kind}`, c.def)}" data-csize aria-label="${t('Größe')}"></label>`;
  }
  // the size goes to the cards in box; a new order draws them again
  function bindCardTools(head, box, kind, redraw) {
    const apply = (v) => box.style.setProperty('--cardw', `${v}px`);
    apply(store.get(`csize-${kind}`, CARD[kind].def));
    $('[data-csize]', head).oninput = (e) => { apply(+e.target.value); store.set(`csize-${kind}`, +e.target.value); };
    box.dataset.cardKind = kind;
    box.addEventListener('sortchange', redraw);
  }

  // a hidden group with its "Wieder zeigen" button
  const hiddenCard = (h) => `<div class="hperson" data-hid="${esc(h.id)}">
    <span class="face"><img src="${faceURL(h.cover.item, h.cover.idx)}" alt="" loading="lazy"></span>
    <div class="hinfo"><b class="${h.name || h.loose ? '' : 'unnamed'}">${esc(h.loose ? t('Einzelne Gesichter') : h.name || t('Ohne Namen'))}</b>
      <span>${h.loose ? pl(h.faces, '{n} Gesicht', '{n} Gesichter') : pl(h.count, '{n} Foto', '{n} Fotos')} · ${h.at ? t('ausgeblendet am {d}', { d: fmtLong(h.at) }) : t('früher ausgeblendet')}</span>
      <div class="hsample">${h.sample.map((f) => `<img src="${faceURL(f.item, f.idx)}" alt="" loading="lazy">`).join('')}</div></div>
    <button class="btn" type="button" data-show>${icon('eye')}<span>${t('Wieder zeigen')}</span></button></div>`;
  // the buttons of the hidden groups in root; after: when the last one is shown again (each:
  // after every one)
  function bindShowHidden(root, after, each = false) {
    for (const b of $$('[data-show]', root)) {
      b.onclick = async () => {
        const row = b.closest('.hperson');
        b.disabled = true;
        if (await showHidden(row.dataset.hid)) {
          row.remove();
          if (each || !$('.hperson', root)) after();
        } else b.disabled = false;
      };
    }
  }

  // peopleReq: the newest request (an older answer arriving later is dropped); pendingGen: names
  // given here since (kept, the answer may be from before them)
  let peopleReq = 0, pendingGen = 0;
  // names given in a quick round whose saving is still queued: name -> { n: writes, cover }; they
  // stay offered though the server does not know them yet
  const unsaved = new Map();
  async function loadPeople({ quiet = false } = {}) {
    const req = ++peopleReq, gen = pendingGen;
    const res = await api('/api/people', { quiet });
    if (req !== peopleReq) return S.people; // a newer one is on its way
    S.people = res.people || [];
    // names given that grouping has not made a person of yet, as the server sees them now (one
    // undone or given another name meanwhile is gone); one given here since stays until asked again
    const pending = new Map((res.pending || []).map((p) => [p.name, p.cover]));
    if (gen !== pendingGen) for (const [n, c] of S.pending) if (!pending.has(n) && !S.people.some((p) => p.name === n)) pending.set(n, c);
    for (const [n, u] of unsaved) if (!pending.has(n) && !S.people.some((p) => p.name === n)) pending.set(n, u.cover);
    S.pending = pending;
    S.faceMode = S.config.faces;
    S.peopleById = new Map(S.people.map((p) => [p.id, p]));
    S.peopleInfo = res;
    updateCounts();
    Quick.refresh(); // faces known now: their quick rounds
    return S.people;
  }

  // a name just saved: offered to choose at once, before grouping made a person of it (on a
  // small machine grouping runs behind); item and idx: its face, for the picture. The server's
  // list is asked for right after, which also drops names undone or replaced
  let pendingT = 0;
  function pendingName(name, item, idx) {
    if (!name || name === '-' || name === '~' || name.startsWith('!') || S.people.some((p) => p.name === name)) return;
    S.pending.set(name, item ? { item, idx } : S.pending.get(name) || null);
    pendingGen++;
    syncPending();
  }
  // the names waiting for grouping as the server sees them (soon, once for several answers)
  function syncPending() {
    clearTimeout(pendingT);
    pendingT = setTimeout(() => loadPeople({ quiet: true }).catch(() => {}), 800);
  }

  // the people with a name, and the names just given that are not a person yet
  function namedPeople() {
    const out = S.people.filter((p) => p.name), has = new Set(out.map((p) => p.name));
    for (const [name, cover] of S.pending) if (!has.has(name)) out.push({ name, cover, count: 1, pending: true });
    for (const { name } of Viewer.faceWrites) {
      if (!name || has.has(name) || S.pending.has(name)) continue;
      out.push({ name, cover: null, count: 1, pending: true });
      has.add(name);
    }
    return out;
  }

  function updateCounts() {
    const c = { all: S.items.filter(shown).length, videos: 0, favs: 0, gps: 0, places: new Set(), people: S.people.filter((p) => p.name).length || S.people.length, docs: 0 };
    for (const it of S.items) {
      if (it.dc) c.docs++; // the documents page shows them whatever the kind switches say
      if (!shown(it)) continue;
      if (it.k === 2) c.videos++;
      if (it.f) c.favs++;
      if (it.la !== undefined) c.gps++;
      for (const name of placeNames(it)) c.places.add(name);
    }
    c.places = c.places.size;
    for (const el of $$('[data-c]')) {
      const v = c[el.dataset.c];
      el.textContent = v ? num(v) : '';
    }
  }

  // ---------------------------------------------------------------------------
  // gallery: virtualized justified rows / square grid / masonry
  // ---------------------------------------------------------------------------
  const BUCKET = 1200;

  class Gallery {
    constructor(host, opts) {
      this.host = host;
      this.opts = Object.assign({ group: 'month', snips: null, header: true, small: false }, opts);
      this.el = document.createElement('div');
      this.el.className = 'gallery';
      host.appendChild(this.el);
      this.items = [];
      this.sections = [];
      this.width = 0;
      this.raf = 0;
      this.onScroll = () => { if (!this.raf) this.raf = requestAnimationFrame(() => { this.raf = 0; this.render(); }); };
      this.scrollRoot = this.opts.scrollRoot || window;
      this.scrollRoot.addEventListener('scroll', this.onScroll, { passive: true });
      this.ro = new ResizeObserver(() => {
        const w = this.el.clientWidth;
        if (w && Math.abs(w - this.width) > 1) this.relayout();
      });
      this.ro.observe(this.el);
      this.el.addEventListener('click', (e) => this.click(e));
      this.el.addEventListener('pointerover', (e) => this.hover(e, true));
      this.el.addEventListener('pointerout', (e) => this.hover(e, false));
      this.io = new IntersectionObserver((ents) => this.visibleVideos(ents), { root: this.opts.scrollRoot ? this.opts.scrollRoot : null, threshold: 0.6 });
      this.visible = new Set();
      this.touch();
    }

    // touch: two-finger pinch changes the tile size, long press selects
    touch() {
      const pts = new Map();
      let p0 = null, longT = 0, press = null;
      const el = this.el;
      const cancelLong = () => { clearTimeout(longT); longT = 0; press = null; };
      el.addEventListener('pointerdown', (e) => {
        this.suppressClick = false; // a flag left over from an earlier press must not swallow this tap
        if (e.pointerType !== 'touch') return;
        pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
        if (pts.size > 1) {
          cancelLong();
          if (pts.size === 2 && !this.opts.small) {
            const [a, b] = [...pts.values()];
            p0 = { d: Math.hypot(a.x - b.x, a.y - b.y) || 1, size: S.size };
          }
          return;
        }
        const tile = e.target.closest('.tile');
        if (!tile) return;
        press = { id: e.pointerId, x: e.clientX, y: e.clientY, tile, sy: this.scrollPos(), t: Date.now() };
        longT = setTimeout(() => {
          const p = press;
          longT = 0;
          press = null;
          // only a finger that is still down on the same tile, alone, and the page did not scroll
          if (!p || pts.size !== 1 || !pts.has(p.id) || !p.tile.isConnected || Viewer.open_ || Math.abs(this.scrollPos() - p.sy) > 2) return;
          this.suppressClick = true;
          S.selecting = true;
          const id = p.tile.dataset.id;
          S.sel.has(id) ? S.sel.delete(id) : S.sel.add(id);
          this.lastSel = id;
          navigator.vibrate?.(12);
          selectionChanged();
        }, 550);
      });
      el.addEventListener('pointermove', (e) => {
        if (!pts.has(e.pointerId)) return;
        pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
        if (press && Math.hypot(e.clientX - press.x, e.clientY - press.y) > 10) cancelLong();
        if (p0 && pts.size === 2) {
          const [a, b] = [...pts.values()];
          const ns = clamp(Math.round((p0.size * Math.hypot(a.x - b.x, a.y - b.y)) / p0.d / 10) * 10, 70, 420);
          if (ns !== S.size && !this.pinchRaf) {
            this.pinchRaf = requestAnimationFrame(() => {
              this.pinchRaf = 0;
              const frac = this.height ? this.viewport().top / this.height : 0;
              S.size = ns;
              this.relayout();
              if (frac > 0) scrollTo({ top: this.el.getBoundingClientRect().top + scrollY + frac * this.height });
              const sz = $('[data-size]');
              if (sz) sz.value = ns;
            });
          }
        }
      });
      // releases are watched on the window: the tile under the finger may be gone by then
      const up = (e) => {
        if (!pts.delete(e.pointerId)) return;
        const p = press;
        cancelLong();
        // a short, still tap opens the tile right away: on some phones the click after
        // closing the viewer never arrives, so the first tap was lost
        if (e.type === 'pointerup' && p && p.id === e.pointerId && !pts.size && p.tile.isConnected &&
            Date.now() - p.t < 500 && Math.abs(this.scrollPos() - p.sy) <= 2 && !Viewer.open_) {
          this.swallowClick();
          this.activate(p.tile, e);
        }
        if (p0 && pts.size < 2) { p0 = null; saveSize(); Scrub.attach(this); }
      };
      const onScroll = () => { if (press) cancelLong(); };
      addEventListener('pointerup', up);
      addEventListener('pointercancel', up);
      addEventListener('blur', cancelLong);
      this.scrollRoot.addEventListener('scroll', onScroll, { passive: true });
      this.untouch = () => {
        cancelLong();
        removeEventListener('pointerup', up);
        removeEventListener('pointercancel', up);
        removeEventListener('blur', cancelLong);
        this.scrollRoot.removeEventListener('scroll', onScroll);
      };
      el.addEventListener('contextmenu', (e) => { if (e.target.closest('.tile') && isTouch) e.preventDefault(); });
    }

    setItems(items, opts = {}) {
      this.items = items;
      Object.assign(this.opts, opts);
      this.index = new Map(items.map((it, i) => [it.id, i]));
      this.relayout();
    }

    scrollPos() { return this.scrollRoot === window ? scrollY : this.scrollRoot.scrollTop; }

    // where an item's tile is, from the gallery's top (undefined: not in it)
    posOf(id) {
      if (!this.index.has(id)) return undefined;
      for (const s of this.sections) {
        const j = s.items.findIndex((it) => it.id === id);
        if (j >= 0) return s.y + s.headH + s.tiles.y[j];
      }
      return undefined;
    }
    // the items from the first one seen on screen on, and how far below the top of the screen it
    // is: the same place again after the items changed (see keepAt)
    anchor() {
      const top = this.viewport().top;
      for (const s of this.sections) {
        if (s.y + s.h <= top) continue;
        const j = s.items.findIndex((it, k) => s.y + s.headH + s.tiles.y[k] + s.tiles.h[k] > top);
        if (j < 0) continue;
        const i = this.index.get(s.items[j].id);
        return { ids: this.items.slice(i, i + 200).map((it) => it.id), off: s.y + s.headH + s.tiles.y[j] - top };
      }
      return null;
    }
    keepAt(a) {
      if (!a) return;
      const id = a.ids.find((x) => this.index.has(x));
      const y = id === undefined ? undefined : this.posOf(id);
      if (y === undefined) return;
      const by = y - a.off - this.viewport().top;
      if (Math.abs(by) < 1) return;
      if (this.scrollRoot === window) scrollBy(0, by);
      else this.scrollRoot.scrollTop += by;
      this.render();
    }

    clearPreviews() {
      clearTimeout(this.previewTimer);
      this.io.disconnect();
      this.visible.clear();
      for (const tile of this.el.querySelectorAll('.tile video')) this.stop(tile.parentElement);
    }

    destroy() {
      this.untouch?.();
      this.scrollRoot.removeEventListener('scroll', this.onScroll);
      this.ro.disconnect();
      this.clearPreviews();
      this.el.remove();
    }

    groups() {
      const g = this.opts.group;
      if (g === 'none') {
        return [{ key: 'all', title: '', items: this.items }];
      }
      const out = [];
      let cur = null;
      for (const it of this.items) {
        const d = dt(it.t);
        const key = g === 'year' ? d.getUTCFullYear() : g === 'day' ? `${d.getUTCFullYear()}-${d.getUTCMonth()}-${d.getUTCDate()}` : `${d.getUTCFullYear()}-${d.getUTCMonth()}`;
        if (!cur || cur.key !== key) {
          cur = { key, title: g === 'year' ? String(d.getUTCFullYear()) : g === 'day' ? fmtDay(it.t) : fmtMonth(it.t), items: [] };
          out.push(cur);
        }
        cur.items.push(it);
      }
      for (const s of out) {
        const places = new Map();
        for (const it of s.items) if (it.p) places.set(it.p, (places.get(it.p) || 0) + 1);
        const top = [...places.entries()].sort((a, b) => b[1] - a[1]).slice(0, 3).map((e) => e[0]);
        s.meta = [pl(s.items.length, '{n} Element', '{n} Elemente'), top.join(', ')].filter(Boolean).join(' · ');
      }
      return out;
    }

    relayout() {
      const w = this.el.clientWidth;
      if (!w) return;
      this.width = w;
      const gap = this.opts.small ? 3 : 4;
      const size = this.opts.small ? 110 : S.size;
      const mode = this.opts.small ? 'rows' : S.layout;
      const headH = this.opts.group === 'none' ? 0 : 54;
      let y = 0;
      this.clearPreviews();
      for (const s of this.sections) s.el?.remove();
      this.sections = this.groups().map((g) => {
        const tiles = layoutTiles(g.items, w, size, gap, mode);
        const h = headH + (tiles.length ? tiles.height : 0) + (headH ? 18 : 0);
        const sec = { ...g, y, h, headH, tiles, el: null, buckets: new Map() };
        y += h;
        return sec;
      });
      this.height = y;
      this.el.style.height = `${y}px`;
      this.el.className = `gallery layout-${mode}${size <= 80 ? ' tiny' : ''}`; // the two smallest sizes: the check circle in the middle
      this.render();
      this.opts.onLayout?.(this);
    }

    viewport() {
      if (this.opts.scrollRoot) {
        // where the gallery is in its scroll box, by their rects (offsetTop counts from the nearest
        // positioned parent, which may lie outside the box: the list under the map on a phone)
        const r = this.opts.scrollRoot;
        return { top: r.getBoundingClientRect().top + r.clientTop - this.el.getBoundingClientRect().top, h: r.clientHeight };
      }
      const top = this.el.getBoundingClientRect().top;
      return { top: -top, h: innerHeight };
    }

    render() {
      const { top, h } = this.viewport();
      const from = top - h * 1.2, to = top + h * 2.2;
      for (const s of this.sections) {
        const vis = s.y + s.h > from && s.y < to;
        if (!vis) {
          if (s.el) {
            for (const tiles of s.buckets.values()) for (const a of tiles) this.forgetTile(a);
            s.el.remove(); s.el = null; s.buckets.clear();
          }
          continue;
        }
        if (!s.el) this.mountSection(s);
        const rel0 = from - s.y - s.headH, rel1 = to - s.y - s.headH;
        const nb = Math.ceil((s.tiles.height || 0) / BUCKET) + 1;
        for (let b = 0; b < nb; b++) {
          const bv = (b + 1) * BUCKET + 600 > rel0 && b * BUCKET < rel1;
          const have = s.buckets.get(b);
          if (bv && !have) this.mountBucket(s, b);
          else if (!bv && have) { for (const el of have) { this.forgetTile(el); el.remove(); } s.buckets.delete(b); }
        }
      }
    }

    mountSection(s) {
      const el = document.createElement('section');
      el.className = 'sec';
      el.style.top = `${s.y}px`;
      el.style.height = `${s.h}px`;
      if (s.headH) {
        el.innerHTML = `<div class="sec-head"><h2>${esc(s.title)}</h2><span class="meta">${esc(s.meta)}</span>
          <button class="btn ghost selall" data-selall>${icon('select')}<span>${t('Auswählen')}</span></button></div>`;
      }
      s.el = el;
      this.el.appendChild(el);
    }

    mountBucket(s, b) {
      const els = [];
      const frag = document.createDocumentFragment();
      const tl = s.tiles;
      for (let i = 0; i < s.items.length; i++) {
        const ty = tl.y[i];
        if (Math.floor(ty / BUCKET) !== b) continue;
        const el = this.tile(s.items[i], tl.x[i], ty + s.headH, tl.w[i], tl.h[i]);
        frag.appendChild(el);
        els.push(el);
      }
      s.el.appendChild(frag);
      s.buckets.set(b, els);
    }

    tile(it, x, y, w, h) {
      const a = document.createElement('a');
      a.className = 'tile' + (S.sel.has(it.id) ? ' sel' : '');
      a.dataset.id = it.id;
      a.href = `#${routeBase()}|${it.id}`;
      a.style.cssText = `left:${x}px;top:${y}px;width:${w}px;height:${h}px`;
      let html = `<img alt="" loading="lazy" decoding="async" src="${thumbURL(it)}">`;
      if (it.k === 2) html += it.bad ? `<span class="badge br bad" title="${esc(t('Video beschädigt'))}">${icon('warn')}</span>`
        : `<span class="badge br">${icon('play', 'fill')}${it.d ? fmtDur(it.d) : ''}</span>`; // length unknown: no "0:00"
      else if (it.lv) html += `<span class="badge tr live">${icon('live')}</span>`;
      if (it.f) html += `<span class="badge bl">${icon('heart', 'fill')}</span>`;
      html += `<span class="check">${icon('check')}</span>`;
      const snip = this.opts.snips?.get(it.id);
      if (snip && w > 120 && h > 100) html += `<span class="snip">${markSnip(snip)}</span>`;
      a.innerHTML = html;
      const img = a.firstChild;
      if (img.complete && img.naturalWidth) img.classList.add('ok');
      else img.onload = () => img.classList.add('ok');
      img.onerror = () => { img.remove(); };
      if (previewURL(it) && (S.animate || (isTouch && it.k === 2 && this.opts.autoplay))) this.io.observe(a);
      return a;
    }

    // The opening tap's click can land on the newly opened viewer or never
    // arrive. A new press always belongs to a different gesture.
    swallowClick() {
      const stop = (ev) => {
        if (!ev.detail) return; // keyboard or programmatic activation
        ev.preventDefault();
        ev.stopPropagation();
        done();
      };
      const done = () => {
        clearTimeout(timer);
        removeEventListener('click', stop, true);
        removeEventListener('pointerdown', done, true);
      };
      const timer = setTimeout(done, 700);
      addEventListener('pointerdown', done, true);
      addEventListener('click', stop, true);
    }

    click(e) {
      const sa = e.target.closest('[data-selall]');
      if (sa) {
        e.preventDefault();
        const sec = this.sections.find((s) => s.el && s.el.contains(sa));
        if (sec) {
          const all = sec.items.every((it) => S.sel.has(it.id));
          for (const it of sec.items) all ? S.sel.delete(it.id) : S.sel.add(it.id);
          selectionChanged();
        }
        return;
      }
      const a = e.target.closest('.tile');
      if (!a) return;
      e.preventDefault();
      if (this.suppressClick) { this.suppressClick = false; return; }
      this.activate(a, e);
    }

    // activate selects (selection mode, check, modifier keys) or opens the tile
    activate(a, e) {
      const id = a.dataset.id;
      // the check circle selects with a mouse; on touch only a long press starts selecting
      const touch = e.pointerType ? e.pointerType === 'touch' : isTouch;
      if (S.selecting || (e.target.closest('.check') && !touch) || e.ctrlKey || e.metaKey || e.shiftKey) {
        if (e.shiftKey && this.lastSel !== undefined) {
          const i0 = this.index.get(this.lastSel), i1 = this.index.get(id);
          const [lo, hi] = i0 < i1 ? [i0, i1] : [i1, i0];
          for (let i = lo; i <= hi; i++) S.sel.add(this.items[i].id);
        } else if (S.sel.has(id)) S.sel.delete(id);
        else S.sel.add(id);
        this.lastSel = id;
        selectionChanged();
        return;
      }
      Viewer.open(this.items, this.index.get(id));
    }

    hover(e, on) {
      if (isTouch) return;
      const a = e.target.closest('.tile');
      if (!a || (e.relatedTarget && a.contains(e.relatedTarget))) return;
      const it = S.byId.get(a.dataset.id);
      if (!it || !previewURL(it)) return;
      clearTimeout(a._hov);
      if (on) a._hov = setTimeout(() => this.play(a, it), it.k === 2 ? 120 : 250);
      else if (!S.animate || navigator.connection?.saveData) this.stop(a);
    }

    play(a, it) {
      if (Viewer.open_ || document.hidden || document.body.classList.contains('locked') || !a.isConnected || a.querySelector('video')) return;
      const v = document.createElement('video');
      v.muted = true; v.loop = true; v.playsInline = true; v.preload = 'auto';
      v.src = previewURL(it);
      v.oncanplay = () => v.classList.add('on');
      v.onerror = () => v.remove();
      a.insertBefore(v, a.firstChild.nextSibling);
      v.play().catch(() => {});
    }

    stop(a) {
      const v = a.querySelector('video');
      if (v) { releaseVideo(v); v.remove(); }
    }

    forgetTile(a) {
      this.io.unobserve(a);
      this.visible.delete(a);
      clearTimeout(a._hov);
      this.stop(a);
    }

    visibleVideos(entries) {
      for (const e of entries) {
        if (e.target.isConnected && e.isIntersecting && e.intersectionRatio >= 0.6) this.visible.add(e.target);
        else { this.visible.delete(e.target); this.stop(e.target); }
      }
      // A fling across a video grid should fetch posters only.
      clearTimeout(this.previewTimer);
      this.previewTimer = setTimeout(() => this.updatePreviews(), 220);
    }

    updatePreviews() {
      if (Viewer.open_ || document.hidden || document.body.classList.contains('locked') || navigator.connection?.saveData) {
        for (const v of this.el.querySelectorAll('.tile video')) this.stop(v.parentElement);
        return;
      }
      let n = 0;
      for (const a of this.visible) {
        const it = S.byId.get(a.dataset.id);
        if (it && n++ < 2) this.play(a, it);
        else this.stop(a);
      }
    }

    refreshTiles() {
      for (const s of this.sections) {
        if (!s.el) continue;
        for (const el of s.el.querySelectorAll('.tile')) el.classList.toggle('sel', S.sel.has(el.dataset.id));
      }
    }

    scrollToItem(id) {
      const i = this.index.get(id);
      if (i === undefined) return;
      for (const s of this.sections) {
        const j = s.items.findIndex((it) => it.id === id);
        if (j >= 0) {
          const y = this.el.getBoundingClientRect().top + scrollY + s.y + s.headH + s.tiles.y[j];
          const vis = y > scrollY + 60 && y + s.tiles.h[j] < scrollY + innerHeight;
          if (!vis) scrollTo({ top: y - innerHeight / 3 });
          return;
        }
      }
    }

    // year marks for the scrubber: [{label, y}], y relative to the gallery top
    marks() {
      const out = [];
      let last = null;
      for (const s of this.sections) {
        if (!s.items.length) continue;
        const yr = dt(s.items[0].t).getUTCFullYear();
        if (yr !== last) { out.push({ label: String(yr), y: s.y }); last = yr; }
      }
      return out;
    }
  }

  function layoutTiles(items, W, size, gap, mode) {
    const n = items.length;
    const x = new Float32Array(n), y = new Float32Array(n), w = new Float32Array(n), h = new Float32Array(n);
    const ar = (it) => clamp(it.a || 1.333, 0.35, 3.2);
    let height = 0;
    if (mode === 'grid') {
      const cols = Math.max(2, Math.round(W / size));
      const c = (W - gap * (cols - 1)) / cols;
      for (let i = 0; i < n; i++) {
        x[i] = (i % cols) * (c + gap);
        y[i] = Math.floor(i / cols) * (c + gap);
        w[i] = h[i] = c;
      }
      height = n ? Math.ceil(n / cols) * (c + gap) - gap : 0;
    } else if (mode === 'masonry') {
      const cols = Math.max(2, Math.round(W / (size * 1.05)));
      const c = (W - gap * (cols - 1)) / cols;
      const colY = new Array(cols).fill(0);
      for (let i = 0; i < n; i++) {
        let k = 0;
        for (let j = 1; j < cols; j++) if (colY[j] < colY[k] - 1) k = j;
        const th = c / ar(items[i]);
        x[i] = k * (c + gap); y[i] = colY[k]; w[i] = c; h[i] = th;
        colY[k] += th + gap;
      }
      height = Math.max(0, ...colY) - gap;
    } else {
      let row = [], rowW = 0, top = 0;
      const flush = (last) => {
        if (!row.length) return;
        const avail = W - gap * (row.length - 1);
        let rh = avail / rowW;
        if (last && rh > size * 1.15) rh = size;
        let left = 0;
        for (const i of row) {
          const tw = ar(items[i]) * rh;
          x[i] = left; y[i] = top; w[i] = tw; h[i] = rh;
          left += tw + gap;
        }
        if (!last || rh !== size) {
          // close rounding gaps on the right edge
          const lastI = row[row.length - 1];
          w[lastI] = W - x[lastI];
        }
        top += rh + gap;
        row = []; rowW = 0;
      };
      for (let i = 0; i < n; i++) {
        row.push(i);
        rowW += ar(items[i]);
        if (rowW * size + gap * (row.length - 1) >= W) flush(false);
      }
      flush(true);
      height = top - gap;
    }
    return { x, y, w, h, height, length: n };
  }

  // ---------------------------------------------------------------------------
  // scrubber (year rail on the right)
  // ---------------------------------------------------------------------------
  const Scrub = {
    el: $('#scrubber'),
    g: null,
    attach(g) {
      this.g = g;
      const marks = g.marks();
      if (g.height < innerHeight * 2.5 || marks.length < 2) { this.detach(); return; }
      document.body.classList.add('has-scrubber');
      this.el.hidden = false;
      const H = this.el.clientHeight;
      const total = g.height;
      let html = '';
      let lastY = -100;
      for (const m of marks) {
        const y = (m.y / total) * H;
        html += y - lastY > 18 ? `<span class="y" style="top:${y}px">${m.label}</span>` : `<span class="dot" style="top:${y}px"></span>`;
        if (y - lastY > 18) lastY = y;
      }
      this.el.innerHTML = html + '<i class="thumb"></i><span class="tip"></span>';
      this.update();
    },
    detach() {
      this.g = null;
      this.el.hidden = true;
      document.body.classList.remove('has-scrubber');
    },
    galleryTop() { return this.g.el.getBoundingClientRect().top + scrollY; },
    update() {
      if (!this.g || this.el.hidden) return;
      const H = this.el.clientHeight;
      const frac = clamp((scrollY - this.galleryTop() + innerHeight / 3) / this.g.height, 0, 1);
      $('.thumb', this.el).style.top = `${frac * H}px`;
    },
    at(clientY) {
      const r = this.el.getBoundingClientRect();
      const frac = clamp((clientY - r.top) / r.height, 0, 1);
      const y = frac * this.g.height;
      let sec = this.g.sections[0];
      for (const s of this.g.sections) { if (s.y <= y) sec = s; else break; }
      const tip = $('.tip', this.el);
      tip.style.top = `${clientY - r.top}px`;
      tip.textContent = sec?.items.length ? fmtMonth(sec.items[0].t) : '';
      return y;
    },
  };
  {
    const el = Scrub.el;
    let drag = false;
    el.addEventListener('pointermove', (e) => { if (Scrub.g) { const y = Scrub.at(e.clientY); if (drag) scrollTo({ top: Scrub.galleryTop() + y - 40 }); } });
    el.addEventListener('pointerdown', (e) => { if (!Scrub.g) return; drag = true; el.classList.add('drag'); el.setPointerCapture(e.pointerId); scrollTo({ top: Scrub.galleryTop() + Scrub.at(e.clientY) - 40 }); });
    el.addEventListener('pointerup', () => { drag = false; el.classList.remove('drag'); });
    addEventListener('scroll', () => Scrub.update(), { passive: true });
  }

  // ---------------------------------------------------------------------------
  // selection
  // ---------------------------------------------------------------------------
  // a page with its own things to select (the trash, everybody's marks) uses the selection bar
  // too, with its actions instead of the ones for photos: { actions: [{ icon, label, short, danger,
  // run(ids) }], sync() shows the selection on the page }. It ends with the page.
  let pageSel = null;
  function pageSelection(ps) {
    pageSel = ps;
    S.sel.clear();
    S.selecting = false;
    for (const b of $$('#selbar .pg')) b.remove();
    if (ps) {
      $('#selClose').insertAdjacentHTML('beforebegin', ps.actions.map((a, i) => `<button class="btn pg${a.danger ? ' adm-del' : ''}" data-pg="${i}">${icon(a.icon)}<span>${esc(a.label)}</span><span class="s">${esc(a.short || a.label)}</span></button>`).join(''));
      for (const b of $$('#selbar .pg')) b.onclick = () => { const ids = [...S.sel]; if (ids.length) ps.actions[+b.dataset.pg].run(ids); };
    }
    $('#selbar').classList.toggle('page', !!ps);
    selectionChanged();
  }
  function selectionChanged() {
    const n = S.sel.size;
    $('#selbar').hidden = n === 0 && !S.selecting;
    fitSelbar();
    $('#selCount').textContent = n ? t('{n} ausgewählt', { n: num(n) }) : isTouch ? t('Elemente antippen') : t('Elemente anklicken');
    document.body.classList.toggle('selecting', S.selecting || n > 0);
    S.gallery?.refreshTiles();
    for (const g of extraGalleries) g.refreshTiles();
    pageSel?.sync();
    if (n && !pageSel) SelPeople.load();
    else SelPeople.clear();
  }
  function endSelection() { S.sel.clear(); S.selecting = false; selectionChanged(); }
  // swiped away: the selection ends, the toast brings it back
  function dropSelection() {
    const ids = [...S.sel], source = pageSel;
    endSelection();
    if (ids.length) toast(pl(ids.length, '{n} Element abgewählt', '{n} Elemente abgewählt'), t('Rückgängig'), () => {
      if (source !== pageSel) return; // never restore event or trash IDs as photo IDs
      for (const id of ids) S.sel.add(id);
      S.selecting = true;
      selectionChanged();
    });
  }
  // the selection bar never smaller than its actions: a height dragged once (kept per device) must not
  // hide the second row (Löschen …) when there are more actions than then
  const selActions = () => {
    const bar = $('#selbar');
    const btns = $$('.btn', bar).filter((b) => b.offsetParent && b.id !== 'selClose');
    if (!btns.length) return 120;
    return Math.max(120, Math.max(...btns.map((b) => b.offsetTop + b.offsetHeight)) + parseFloat(getComputedStyle(bar).paddingBottom) + 2);
  };
  function fitSelbar() {
    const bar = $('#selbar');
    if (bar.hidden || !bar.style.height) return;
    const need = Math.min(selActions(), innerHeight - 24);
    if (bar.offsetHeight < need) bar.style.height = `${Math.round(need)}px`;
  }
  sheetGrip($('#selbar'), { key: 'sel', onClose: dropSelection, min: selActions });
  new ResizeObserver(() => document.body.style.setProperty('--selh', `${$('#selbar').offsetHeight}px`)).observe($('#selbar'));
  // the people in the selection: a chip per person with the number of its photos there; a tap
  // asks who that is in all of them at once (another name, not this person, not a face)
  const SelPeople = {
    el: $('#selPeople'), seq: 0,
    clear() { this.seq++; this.el.hidden = true; this.el.innerHTML = ''; },
    // the chips belong to the selection they were made for: off at once until the new ones come
    load() {
      this.seq++;
      for (const b of $$('.sp', this.el)) b.disabled = true;
      this.later();
    },
    later: debounce(() => SelPeople.fetch(), 250),
    async fetch() {
      const ids = [...S.sel], seq = ++this.seq;
      if (!ids.length || S.config?.faces === 'off') { this.clear(); return; }
      const res = await post('/api/items/people', { ids }).catch(() => null);
      if (seq !== this.seq) return;
      const people = res?.people || [];
      this.el.hidden = !people.length;
      this.el.innerHTML = people.length ? `<h4>${t('Personen')}</h4><div class="sp-list">${people.map((p, i) => `<button type="button" class="sp" data-i="${i}"
        title="${t('{items} · {faces}', { items: pl(p.items, '{n} Foto', '{n} Fotos'), faces: pl(p.faces, '{n} Gesicht', '{n} Gesichter') })}"><img src="${faceURL(p.cover.item, p.cover.idx)}" alt="" loading="lazy"><span class="${p.name ? '' : 'unnamed'}">${esc(p.name || t('Unbenannt'))}</span><small>${num(p.items)}</small></button>`).join('')}</div>` : '';
      for (const b of $$('.sp', this.el)) {
        b.onclick = () => {
          const p = people[+b.dataset.i];
          Viewer.namePop(b, { name: p.name, person: p.id, multi: { chip: b, ids, person: p.id, items: p.items, cover: p.cover } });
        };
      }
    },
  };
  $('#selectBtn').onclick = () => { S.selecting = !S.selecting; selectionChanged(); };
  $('#selClose').onclick = endSelection;
  $('#selFav').onclick = async () => {
    const ids = [...S.sel];
    const on = !ids.every((id) => S.byId.get(id)?.f);
    await post('/api/fav', { ids, on });
    for (const id of ids) { const it = S.byId.get(id); if (it) it.f = on; }
    toast(on ? pl(ids.length, '{n} Element zu Favoriten', '{n} Elemente zu Favoriten') : t('Aus Favoriten entfernt'));
    updateCounts();
    endSelection();
    rerender();
  };
  $('#selZip').onclick = () => {
    const f = $('#zipForm');
    f.ids.value = [...S.sel].join(',');
    f.submit();
    toast(t('Download startet …'));
  };

  // ---------------------------------------------------------------------------
  // viewer
  // ---------------------------------------------------------------------------
  // what is wrong with a damaged video (item bad, see internal/gallery/damaged.go)
  const DAMAGE = {
    truncated: 'Die Aufnahme wurde abgebrochen: das Ende der Datei fehlt und mit ihm das Inhaltsverzeichnis, das jeder Player braucht. Mit dem Werkzeug „untrunc“ und einem heilen Video vom selben Gerät lässt sie sich oft retten.',
    noindex: 'Der Datei fehlt das Inhaltsverzeichnis, das jeder Player braucht. Mit dem Werkzeug „untrunc“ und einem heilen Video vom selben Gerät lässt sie sich oft retten.',
  };
  // Safari supports HLS directly. Other browsers load the local player only
  // on demand. A viewer can close while the player is still downloading.
  const streams = new WeakMap();
  function adaptiveSource(v, url, start, fallback, setQuality) {
    const native = () => {
      v.onerror = () => fallback(v.currentTime || start);
      v.src = url;
      if (start) v.currentTime = start;
    };
    if (!window.MediaSource && v.canPlayType('application/vnd.apple.mpegurl')) return native();
    let hls, menu;
    const stop = () => {
      streams.delete(v);
      setQuality(null);
      hls?.destroy();
    };
    streams.set(v, stop);
    const failed = () => {
      if (streams.get(v) !== stop) return;
      const time = v.currentTime;
      stop();
      fallback(time || start);
    };
    import('/assets/vendor/hls/hls.min.mjs').then(({ default: Hls }) => {
      if (streams.get(v) !== stop) return;
      if (!Hls.isSupported()) {
        if (!v.canPlayType('application/vnd.apple.mpegurl')) return failed();
        stop();
        return native();
      }
      hls = new Hls({ startPosition: start, enableWorker: false, startLevel: 0, capLevelToPlayerSize: true, maxBufferLength: 20 });
      hls.on(Hls.Events.ERROR, (_, data) => { if (data.fatal) failed(); });
      hls.on(Hls.Events.MANIFEST_PARSED, () => {
        if (hls.levels.length < 2 || !v.parentElement?.classList.contains('v-media')) return;
        menu = document.createElement('select');
        menu.className = 'v-quality';
        menu.setAttribute('aria-label', t('Videoqualität'));
        menu.add(new Option(t('Auto'), '-1'));
        hls.levels.forEach((level, i) => menu.add(new Option(`${level.width} × ${level.height}`, String(i))));
        menu.onchange = () => { hls.nextLevel = Number(menu.value); };
        hls.on(Hls.Events.LEVEL_SWITCHED, (_, { level }) => {
          const active = hls.levels[level];
          if (active) menu.options[0].text = `${t('Auto')} · ${Math.min(active.width, active.height)}p`;
        });
        setQuality(menu);
      });
      hls.loadSource(url);
      hls.attachMedia(v);
    }).catch(failed);
  }

  function releaseVideo(v) {
    streams.get(v)?.();
    v.onerror = null;
    v.pause();
    v.removeAttribute('src');
    v.load(); // abort the media request even if the detached element still has listeners
  }

  // f: the item's flags (hevc, cv: no browser plays it, e.g. Motion JPEG,
  // which phones play as sound only, without an error to fall back on).
  // play: false for a video that only stands (shows one moment)
  function videoSource(v, id, f, play = true) {
    const key = (f?.lv === id ? f.lk : f?.v);
    const original = `/v/${id}?v=${encodeURIComponent(key || '')}`;
    const cfg = S.config;
    const viewer = cfg?.transcode && play && v.autoplay && f?.lv !== id;
    const choices = viewer && cfg.presets || [];
    const storageKey = 'video-presets-' + (S.me?.name || '');
    const saved = choices.length > 1 && store.get(storageKey, {})?.[id];
    const manifest = `/v/${id}/hls/${key}-${cfg?.adaptive}/master.m3u8`;
    let preset = choices.includes(saved) ? saved : choices[0];
    let presetMenu, gear, quality, popup;
    if (choices.length > 1) {
      presetMenu = document.createElement('select');
      presetMenu.className = 'v-preset';
      presetMenu.setAttribute('aria-label', t('Videoprofil'));
      for (const key of choices) presetMenu.add(new Option(window.skPresetName(key), key));
      presetMenu.onchange = async () => {
        const next = presetMenu.value;
        popup?.skClose();
        presetMenu.disabled = true;
        const restart = v.currentTime >= 1 && !await seekable(next);
        if (!v.isConnected) return;
        if (restart && !await window.SK.ui.confirmDlg(t('Profil wechseln?'),
          t('Diese Kopie ist noch nicht zum Spulen bereit. Beim Wechsel startet das Video von vorn.'), t('Von vorn starten'))) {
          presetMenu.value = preset;
          presetMenu.disabled = false;
          return;
        }
        if (!v.isConnected) return;
        presetMenu.disabled = false;
        preset = next;
        const previous = Object.entries(store.get(storageKey, {}) || {}).filter(([k]) => k !== id);
        store.set(storageKey, Object.fromEntries([...previous.slice(-199), [id, preset]]));
        const time = v.currentTime;
        const resume = !v.paused || (!v.readyState && v.autoplay);
        releaseVideo(v);
        v.autoplay = resume;
        load(restart ? 0 : time, resume);
      };
    }

    // The viewer owns the cog. The selects stay with this video even when the
    // popup closes, so adaptive updates and pending profile changes still apply.
    function setQuality(select) {
      quality = select;
      const open = popup?.isConnected;
      if (open) popup.skClose();
      if (!gear && (presetMenu || quality)) {
        gear = document.createElement('button');
        gear.id = 'vSettings';
        gear.className = 'vbtn';
        gear.title = t('Videowiedergabe');
        gear.setAttribute('aria-label', gear.title);
        gear.setAttribute('aria-haspopup', 'dialog');
        gear.innerHTML = icon('gear');
        gear.onclick = () => { popup = menu(gear, [], [presetMenu, quality].filter(Boolean)); };
        $('.v-actions').prepend(gear);
      }
      if (gear) {
        gear.hidden = !presetMenu && !quality;
        if (open && !gear.hidden) gear.onclick();
      }
    }
    setQuality(null);

    function regularSources(choice) {
      // A single Adaptive preset has no menu selection. Resolve its fallback
      // here so the seek check and the actual stream use the same source.
      if (viewer && cfg.adaptive && (!choice || choice === 'adaptive')) choice = cfg.adaptiveFallback;
      const direct = !f?.cv && (!f?.hevc || canHevc);
      const automatic = choice === 'auto' || !choice;
      const preferOriginal = !cfg?.transcode || (automatic && direct && !cfg.preferCopy);
      const sources = preferOriginal ? [original] : [];
      if (cfg?.transcode) {
        if (choice && choice !== 'custom') {
          sources.push(original + '&preset=' + encodeURIComponent(choice));
        }
        const tag = cfg.playbackKey ? '&profile=' + encodeURIComponent(cfg.playbackKey) : '';
        if (canHevc && cfg.playbackHEVC) sources.push(original + '&hevc=1' + tag);
        sources.push(original + '&h264=1' + tag);
        if (!preferOriginal && direct) sources.push(original);
      }
      return sources;
    }

    // A growing MP4 has no range support. Ask before leaving the current
    // stream, and let the viewer cancel without interrupting playback.
    async function seekable(next) {
      const probe = (url) => fetch(url, { method: 'HEAD', signal: AbortSignal.timeout(6000) });
      try {
        if (next === 'adaptive' && (await probe(manifest)).ok) return true;
        const url = regularSources(next)[0];
        return url === original || (await probe(url)).headers.get('Accept-Ranges') === 'bytes';
      } catch {
        return false;
      }
    }

    function load(start, resume) {
      if (presetMenu) {
        for (const o of presetMenu.options) o.text = window.skPresetName(o.value);
        presetMenu.value = preset;
      }
      const sources = regularSources(preset);
      const regular = (time) => {
        v.onerror = () => {
          if (!sources.length || ![2, 3, 4].includes(v.error?.code)) return;
          regular(v.currentTime || time);
          if (resume) v.play().catch(() => {});
        };
        v.src = sources.shift();
        if (time > 0) v.currentTime = time;
      };
      if (viewer && cfg.adaptive && key && (!preset || preset === 'adaptive')) {
        adaptiveSource(v, manifest, start, (time) => {
          if (presetMenu) presetMenu.querySelector('option[value="adaptive"]').text = t('Adaptiv · Ersatz');
          regular(time);
          if (resume) v.play().catch(() => {});
        }, setQuality);
      } else regular(start);
    }
    load(0, play);
  }

  function updateGridPreviews() {
    S.gallery?.updatePreviews();
    for (const g of extraGalleries) g.updatePreviews();
  }
  document.addEventListener('visibilitychange', updateGridPreviews);
  new MutationObserver(updateGridPreviews).observe(document.body, { attributes: true, attributeFilter: ['class'] });

  const Viewer = {
    el: $('#viewer'), media: $('#vMedia'), stage: $('#vStage'),
    list: [], i: 0, it: null, detail: null,
    showInfo: store.get('info', !isTouch), showFaces: false, mapOpen: false,
    zoom: { s: 1, x: 0, y: 0 }, slideT: 0, idleT: 0, open_: false,
    mark: null, // a face being marked by hand: { key(e), end() }

    open(list, i, push = true) {
      this.list = list;
      this.i = clamp(i, 0, list.length - 1);
      if (!this.open_) {
        clearTimeout(this.idleT);
        this.el.classList.remove('idle');
        this.open_ = true;
        updateGridPreviews();
        this.el.hidden = false;
        document.body.classList.add('locked');
        if (push) history.pushState({ viewer: true }, '', `#${routeBase()}|${this.list[this.i].id}`);
      }
      this.show();
    },

    close(fromPop = false) {
      if (!this.open_) return;
      this.open_ = false;
      this.stopSlides();
      this.el.hidden = true;
      $('.adm-menu')?.skClose();
      this.clearMedia();
      updateGridPreviews();
      document.body.classList.remove('locked');
      this.mark?.end();
      $('#pop')?.remove();
      if (FS.auto) FS.exit(); // the browser history follows (Back)
      if (S.personStale) {
        S.personStale = false;
        if (route.view === 'person') rerender();
      }
      if (this.it) S.gallery?.scrollToItem(this.it.id);
      this.toPage = this.toCtx = this.ctxFrom = null;
      // shown in context (its own history entry, not the viewer's layer): the address loses the photo
      if (this.inCtx) {
        this.inCtx = false;
        if (/\||%7C/i.test(location.hash)) history.replaceState(null, '', `#${routeBase()}`);
      }
    },

    // Keep the original selection across several switches, including
    // choosing a memory from All photos and returning to a search.
    context(base = '/fotos') {
      const it = this.it;
      if (!it || base === routeBase()) return;
      if (base === '/fotos' && !shown(it)) { S.kinds.add(kindOf(it)); store.set('kinds', [...S.kinds]); updateCounts(); }
      if (!this.ctxFrom && !['fotos', 'ereignis'].includes(route.view)) {
        this.ctxFrom = { base: routeBase(), list: this.list, id: it.id };
      }
      const from = this.ctxFrom;
      const id = from?.base === base && !from.list.some((x) => x.id === it.id) ? from.id : it.id;
      clearTimeout(this.idleT);
      this.el.classList.remove('idle');
      this.toCtx = id;
      location.hash = `#${base}|${id}`;
    },

    renderScope(caption, events = []) {
      const title = $('#vTitle');
      const selection = !['fotos', 'ereignis'].includes(route.view);
      const from = this.ctxFrom;
      const choices = [];
      if (selection || from) choices.push({ icon: selection ? 'check' : 'none', label: t('Gefilterte Auswahl'), run: () => { if (!selection) this.context(from.base); } });
      choices.push({ icon: route.view === 'fotos' ? 'check' : 'none', label: t('Alle Fotos'), run: () => this.context() });
      if (events?.length) {
        choices.push({ head: t('Erinnerungen') });
        for (const event of events) choices.push({
          icon: route.view === 'ereignis' && route.arg === event.id ? 'check' : 'spark',
          label: event.title, run: () => this.context(`/ereignis/${encodeURIComponent(event.id)}`),
        });
      }
      const canSwitch = S.byId.has(this.it.id) && (choices.length > 1 || route.view === 'ereignis');
      title.innerHTML = canSwitch ? `<button class="scope" aria-haspopup="menu"><span>${caption}</span>${icon('down')}</button>` : caption;
      const scope = $('.scope', title);
      if (scope) scope.onclick = () => menu(scope, choices);
    },
    // the viewer takes the list of the page now shown, at photo id: after "All photos" (ctx), or
    // back from there to the page it came from (whose list may come later: a search's results)
    followPage(id, ctx) {
      this.toCtx = null;
      const from = this.ctxFrom?.base === routeBase() ? this.ctxFrom.list : null;
      let list = from || (S.gallery?.el.isConnected ? S.gallery.items : []);
      let i = list.findIndex((x) => x.id === id);
      if (i >= 0) this.toPage = null;
      if (i < 0) { list = route.view === 'ereignis' && S.byId.has(id) ? [S.byId.get(id)] : S.items; i = list.findIndex((x) => x.id === id); } // hidden by a kind switch, or the page not drawn yet
      if (i < 0) return;
      this.list = list;
      this.i = i;
      this.inCtx = ctx;
      if (ctx) history.replaceState({ ...history.state, ctx: true }, ''); // kept over a reload
      this.show();
    },

    step(d) {
      const n = this.i + d;
      if (n < 0 || n >= this.list.length) return;
      this.i = n;
      history.replaceState({ viewer: true }, '', `#${routeBase()}|${this.list[this.i].id}`);
      this.show();
    },

    clearMedia() {
      for (const v of this.media.querySelectorAll('video')) releaseVideo(v);
      this.media.innerHTML = '';
      $('#vSettings')?.remove();
      this.el.classList.remove('video');
      clearTimeout(this.stripT);
      $('#vStrip').classList.remove('away');
    },

    async show() {
      const it = (this.it = this.list[this.i]);
      this.ticks = new Set(); // faces approved with their tick on this visit: the tick stays to untick
      this.allUndo = null; // what was approved before "Alle bestätigen" on this visit
      $('#vApproveAll')?.remove(); // it was for the photo before
      this.mark?.end();
      this.resetZoom();
      $('#pop')?.remove();
      $('.adm-menu')?.skClose(); // its entries were for the photo before
      const m = this.media;
      this.clearMedia();
      if (it.k === 2 && it.bad) {
        // a recording cut off: no player can show it, said instead of a broken player
        m.insertAdjacentHTML('beforeend', `<div class="v-bad">${icon('warn')}<b>${esc(t('Video beschädigt'))}</b>
          <p>${esc(t(DAMAGE[it.bad] || DAMAGE.truncated))}</p><p class="faint">${esc(t('Das Original bleibt, wie es ist; es lässt sich unter „Datei“ herunterladen.'))}</p></div>`);
      } else if (it.k === 2) {
        const v = document.createElement('video');
        v.controls = true; v.autoplay = true; v.playsInline = true;
        v.loop = !!store.get('loop', false);
        v.poster = thumbURL(it);
        // its aspect ratio sizes it to the stage (app.css); the file's own once it is known
        if (it.a > 0) v.style.setProperty('--ar', it.a);
        v.addEventListener('loadedmetadata', () => { if (v.videoWidth && v.videoHeight) v.style.setProperty('--ar', v.videoWidth / v.videoHeight); });
        m.appendChild(v);
        this.el.classList.add('video');
        const playback = () => { if (v.isConnected) this.revealStrip(false); };
        for (const ev of ['play', 'pause', 'ended']) v.addEventListener(ev, playback);
        videoSource(v, it.id, it);
        for (const ev of ['pause', 'play', 'seeked']) v.addEventListener(ev, () => { if (this.it === it) this.drawFaces(); });
        // a video made playable while it plays (no copy for the browser yet) grows as it comes: its
        // player knows only that much of it; the length known from the file is said meanwhile
        if (it.d > 0) {
          const note = document.createElement('div');
          note.className = 'v-grow';
          note.hidden = true;
          m.appendChild(note);
          const check = () => {
            const short = !Number.isFinite(v.duration) || v.duration < it.d - 1.5;
            note.hidden = !short || !v.src || v.error;
            if (short) note.textContent = t('Wird vorbereitet · Länge {d}', { d: fmtDur(it.d) });
          };
          for (const ev of ['loadedmetadata', 'durationchange', 'emptied', 'error']) v.addEventListener(ev, check);
        }
      } else {
        const img = new Image();
        img.className = 'lo';
        img.alt = '';
        img.src = thumbURL(it);
        img.draggable = false;
        m.appendChild(img);
        const big = new Image();
        let waiting = true; // the full picture counts as loading until it is there (or failed)
        const done = () => { if (waiting) { waiting = false; Busy.end(); } };
        Busy.start();
        big.onload = () => {
          done();
          if (!this.open_ || this.it !== it) return;
          img.src = big.src; img.classList.remove('lo'); this.drawFaces();
          if (!it.lv) this.preload();
        };
        big.onerror = done;
        big.src = largeURL(it);
      }
      $('#vLive').hidden = !it.lv;
      this.markLoop();
      this.placeLive();
      $('#vFav').classList.toggle('on', !!it.f);
      $('#vFav').innerHTML = icon('heart', it.f ? 'fill' : '');
      $('#vPrev').hidden = this.i === 0;
      $('#vNext').hidden = this.i >= this.list.length - 1;
      // found by a search, a filter or on a page of its own: one tap shows all photos around it
      const subtitle = [it.ap ? t('ungefähr') : fmtTime(it.t), it.p, t('{i} von {n}', { i: num(this.i + 1), n: num(this.list.length) })].filter(Boolean).map(esc).join(' · ');
      const caption = `<b>${fmtLong(it.t)}</b><span>${subtitle}</span>`;
      this.renderScope(caption);
      this.strip();
      this.detail = null;
      // The old panel still contains actions for the previous photo.
      $('#vInfoPanel').inert = true;
      const d = await this.readDetail(it).catch(() => null);
      if (!this.open_ || this.it !== it || !d) return;
      this.detail = d;
      if (d.events?.length) this.renderScope(caption, d.events);
      this.renderInfo();
      this.drawFaces();
      if (it.lv && store.get('livePlay', true)) this.playLive(true);
    },

    // videos play again from the start when the switch is on (remembered on the device)
    markLoop() {
      const b = $('#vLoop'), on = !!store.get('loop', false);
      b.hidden = this.it?.k !== 2;
      b.classList.toggle('on', on);
      b.setAttribute('aria-pressed', on);
    },
    toggleLoop() {
      if (this.it?.k !== 2) return;
      const on = !store.get('loop', false);
      store.set('loop', on);
      const v = $('video:not(.live-v)', this.media);
      if (v) v.loop = on;
      this.markLoop();
      toast(on ? t('Videos werden wiederholt') : t('Videos werden nicht wiederholt'));
    },
    // a zoomed video has no controls (they would grow with it): it is moved and pinched like a
    // photo, a tap plays or pauses it; fitted again, the controls are back
    videoEl() { return this.it?.k === 2 ? $('video:not(.live-v)', this.media) : null; },

    preload() {
      const next = this.list[this.i + 1];
      if (next?.k === 1) { const im = new Image(); im.fetchPriority = 'low'; im.src = largeURL(next); }
    },

    // During playback only, show thumbnails near the bottom and let a
    // stationary pointer on the seek bar watch without covering the video.
    revealStrip(near) {
      const strip = $('#vStrip'), v = this.videoEl();
      const playing = v && !v.paused && !v.ended;
      clearTimeout(this.stripT);
      strip.classList.toggle('away', !!playing && !near);
      if (playing && near) this.stripT = setTimeout(() => {
        if (!strip.querySelector('button:hover')) strip.classList.add('away');
      }, 2600);
    },

    // Keep thumbnails below the video when they fit in the letterbox.
    // Otherwise leave the lower 76px of the video to its native controls.
    placeStrip() {
      if (!this.videoEl()) return;
      const gap = Math.max(0, (this.stage.clientHeight - this.media.offsetHeight) / 2);
      this.el.style.setProperty('--strip-bottom', `${gap >= 72 ? 0 : gap + 76}px`);
      this.el.style.setProperty('--video-controls', `${gap + 76}px`);
    },

    strip() {
      this.placeStrip();
      const el = $('#vStrip');
      const from = Math.max(0, this.i - 8), to = Math.min(this.list.length, this.i + 9);
      let html = '';
      for (let j = from; j < to; j++) {
        html += `<button data-j="${j}" class="${j === this.i ? 'on' : ''}"><img loading="lazy" src="${thumbURL(this.list[j])}" alt=""></button>`;
      }
      el.innerHTML = html;
    },

    playLive(once) {
      const it = this.it;
      if (!it?.lv) return;
      let v = $('.live-v', this.media);
      if (!v) {
        v = document.createElement('video');
        v.className = 'live-v';
        v.muted = once; v.playsInline = true;
        videoSource(v, it.lv, it);
        v.onended = () => v.classList.remove('on');
        v.oncanplay = () => { v.classList.add('on'); };
        this.media.appendChild(v);
      } else {
        v.currentTime = 0;
        v.muted = once;
        v.classList.add('on');
      }
      v.play().catch(() => {});
    },

    // details as a bottom sheet (phones, tablets): free height, remembered per device class
    sheetMode: matchMedia('(max-width: 900px)'),
    sheetH() { return parseFloat(this.el.style.getPropertyValue('--sheet')) || innerHeight * 0.5; },
    setSheet(h) {
      h = clamp(h, 0, innerHeight - 56);
      this.el.style.setProperty('--sheet', `${Math.round(h)}px`);
    },
    restoreSheet() {
      const f = clamp(+store.get(`sheet-${devClass()}`, 0.5) || 0.5, 0.18, 0.92);
      this.setSheet(innerHeight * f);
    },
    // after a description, text or speech was asked for again: the open info panel follows the
    // result when the background job has it (without touching playback or the place in the viewer)
    watchDetail() {
      const it = this.it;
      if (!it) return;
      clearTimeout(this.watchT);
      const key = (d) => JSON.stringify([d.desc, d.ai, d.keywords, d.category, d.ocr, d.ocrDe, d.ocrEn, d.speech]);
      // base: what is there once the old result was forgotten; shown: what the panel shows. After the
      // result came, a few more looks: a translation of recognised text follows it
      let base = null, shown = null, n = 0, after = -1;
      const tick = async () => {
        if (!this.open_ || this.it !== it || ++n > 180 || after === 0) return; // half an hour at most
        const d = await this.readDetail(it, { quiet: true }).catch(() => null);
        if (!this.open_ || this.it !== it) return;
        if (d) {
          const k = key(d);
          if (base === null) base = k;
          if (k !== shown) { shown = k; this.detail = d; this.renderInfo(); }
          if (k !== base && after < 0) after = 12;
        }
        if (after > 0) after--;
        this.watchT = setTimeout(tick, 10000);
      };
      this.watchT = setTimeout(tick, 1000);
    },

    renderInfo() {
      const p = $('#vInfoPanel');
      p.hidden = !this.showInfo;
      if (this.showInfo && this.sheetMode.matches && !this.el.style.getPropertyValue('--sheet')) this.restoreSheet();
      this.el.classList.toggle('info', this.showInfo);
      $('#vInfo').classList.toggle('on', this.showInfo);
      if (!this.showInfo || !this.detail) return;
      p.inert = false;
      const d = this.detail, it = this.it;
      const exp = d.exposure ? (d.exposure >= 1 ? `${num(d.exposure)} s` : `1/${Math.round(1 / d.exposure)} s`) : '';
      const camera = [d.make, d.model].filter(Boolean).join(' ');
      const shot = [d.fnumber ? `f/${num(d.fnumber)}` : '', exp, d.iso ? `ISO ${d.iso}` : '', d.focal ? `${num(Math.round(d.focal * 10) / 10)} mm` : ''].filter(Boolean).join(' · ');
      const mp = d.w && d.h ? `${d.w} × ${d.h}${d.kind === 1 ? ` · ${window.skFixed(d.w * d.h / 1e6, 1)} MP` : ''}` : '';
      const q = currentQuery();
      const marked = (raw) => {
        let h = esc(raw || '');
        if (q && h) {
          for (const w of q.split(/\s+/).filter((x) => x.length > 2 && !x.includes(':'))) {
            h = h.replace(new RegExp(`(${w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')})`, 'gi'), '<mark>$1</mark>');
          }
        }
        return h;
      };
      // text in the picture in the viewer's language (a translation), the original below it
      const ocrShown = (LANG === 'en' ? d.ocrEn : d.ocrDe) || d.ocr, ocrTr = !!d.ocr && ocrShown !== d.ocr;
      const text = marked(d.desc), ocrText = marked(ocrShown), speechText = marked(d.speech);
      // AI description in the viewer's language (the other one as fallback)
      const ai = d.ai || null;
      let aiText = '', aiTags = [];
      if (ai) {
        aiText = esc(LANG === 'en' ? (ai.en || ai.de) : (ai.de || ai.en));
        aiTags = (LANG === 'en' ? (ai.tagsEn?.length ? ai.tagsEn : ai.tagsDe) : (ai.tagsDe?.length ? ai.tagsDe : ai.tagsEn)) || [];
        if (q) {
          for (const w of q.split(/\s+/).filter((x) => x.length > 2 && !x.includes(':'))) {
            aiText = aiText.replace(new RegExp(`(${w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')})`, 'gi'), '<mark>$1</mark>');
          }
        }
      }
      const groups = (S.byId.get(d.id)?.vp || []).filter((name) => name.toLowerCase() !== (d.place || '').trim().toLowerCase());
      const controls = ['vPlay', 'vFull', 'vLoop'].map((id) => document.getElementById(id));
      const faceButton = $('#vFaces');
      $('#viewControls').append(...controls, faceButton);
      p.innerHTML = `
        <div class="view-controls"></div>
        <h3>${t('Aufnahme')}</h3>
        <div class="big">${fmtLong(d.taken)}</div>
        <div class="muted">${d.takenSrc === 'number' ? t('Datum ungefähr (aus den Fotos mit den Nummern davor und danach)') : d.takenSrc === 'folder' || d.takenSrc === 'mtime' ? t('Datum ungefähr (aus Ordner bzw. Datei)') : t('{time} Uhr', { time: fmtTime(d.taken) })}</div>
        ${d.place || d.gps || groups.length ? `<h3>${t('Ort')}${d.gps ? ` <button class="link ai-redo" data-maptoggle aria-expanded="${this.mapOpen ? 'true' : 'false'}">${icon('pin')}<span>${this.mapOpen ? t('Karte schließen') : t('Karte öffnen')}</span></button>` : ''}</h3>
          <div class="place">${d.place ? `<a class="link" href="#/ort/${encodeURIComponent(d.place)}">${esc(d.place)}</a>` : t('Ohne Ortsname')}
          ${d.geoPlace && d.geoPlace.toLowerCase() !== (d.place || '').toLowerCase() ? `<div class="muted">${t('Ort laut GPS')}: <a class="link" href="#/suche/${encodeURIComponent(`ort:"${d.geoPlace}"`)}">${esc(d.geoPlace)}</a></div>` : ''}
          ${groups.map((name) => `<div class="muted">${t('Virtueller Ort')} · <a class="link" href="#/ort/${encodeURIComponent(name)}">${esc(name)}</a></div>`).join('')}
          ${d.gps ? `<div class="muted">${window.skFixed(d.lat, 5)}${EN ? ', ' : ' · '}${window.skFixed(d.lon, 5)}${d.alt ? ` · ${Math.round(d.alt)} m` : ''}</div>` : ''}</div>
          ${d.gps ? `<div class="minimap" id="vMap"${this.mapOpen ? '' : ' hidden'}></div>` : ''}` : ''}
        <div data-face-info></div>
        ${ai ? `<h3>${t('Beschreibung')} <span class="ai-badge" title="${t('Von einem KI-Modell geschrieben')}">${t('KI')}</span></h3>
          ${aiText ? `<div class="ai-desc">${aiText}</div>` : ''}
          ${aiTags.length ? `<div class="chips">${aiTags.map((k) => `<a class="chip" href="#/suche/${encodeURIComponent(k)}">${esc(k)}</a>`).join('')}</div>` : ''}
          ${Account.can('admin') && S.config.ai === 'on' ? `<button class="link ai-redo" data-redesc>${t('Neu beschreiben')}</button>` : ''}` : ''}
        ${d.ocr ? `<h3>${t('Text im Bild')} <span class="ai-badge" title="${t('Von einem KI-Modell gelesen')}">${t('erkannt')}</span>${ocrTr ? `<span class="ai-badge" title="${t('Von einem KI-Modell übersetzt')}">${t('übersetzt')}</span>` : ''}</h3><div class="text ocr">${ocrText}</div>
          ${ocrTr ? `<details class="ocr-orig"><summary>${t('Original')}</summary><div class="text ocr">${marked(d.ocr)}</div></details>` : ''}
          ${Account.can('admin') && d.ocrOn ? `<button class="link ai-redo" data-reocr>${t('Neu erkennen')}</button>` : ''}`
          : Account.can('admin') && d.ocrOn ? `<button class="link ai-redo" data-reocr>${t('Text neu erkennen')}</button>` : ''}
        ${d.speech ? `<h3>${t('Gesprochen')} <span class="ai-badge" title="${t('Von einem KI-Modell gehört')}">${t('erkannt')}</span></h3><div class="text ocr">${speechText}</div>
          ${Account.can('admin') && d.speechOn ? `<button class="link ai-redo" data-respeech>${t('Neu anhören')}</button>` : ''}`
          : Account.can('admin') && d.speechOn ? `<button class="link ai-redo" data-respeech>${t('Sprache neu erkennen')}</button>` : ''}
        ${d.desc ? `<h3>${d.ocr ? t('Text aus der Datei') : t('Text im Bild')}</h3><div class="text">${text}</div>` : ''}
        ${d.keywords?.length || d.category ? `<h3>${t('Stichwörter')}</h3><div class="chips">${[d.category, ...(d.keywords || [])].filter((v, i, a) => v && a.indexOf(v) === i).map((k) => `<a class="chip" href="#/suche/${encodeURIComponent(k)}">${icon('tag')}${esc(k)}</a>`).join('')}</div>` : ''}
        <h3>${t('Kamera')}</h3><div class="kv">${icon('camera')}<div>${esc(camera || (d.lens || shot ? t('Unbekannt') : t('Keine Kameradaten')))}${d.lens ? `<div class="muted">${esc(d.lens)}</div>` : ''}${shot ? `<div class="muted">${esc(shot)}</div>` : ''}
          <div class="muted">${d.metaTaken ? `${t('Aufnahmezeit')} · ${fmtDay(d.metaTaken)} ${fmtTime(d.metaTaken)}` : t('Kein Aufnahmedatum in den Metadaten')}</div></div></div>
        <h3>${t('Datei')}</h3>
        <div class="kv">${icon('file')}<div>${esc(d.name)}<div class="muted">${[fmtSize(d.size), mp, d.duration ? fmtDur(d.duration) : '', d.codec].filter(Boolean).map(esc).join(' · ')}</div>
          <div class="muted">${t('Geändert')} · ${d.mtime ? new Date(d.mtime * 1000).toLocaleString(window.skLocale) : t('Unbekannt')}</div></div></div>
        <div class="kv">${icon('folder')}<div><a class="link" href="#/alben/${encodeURIComponent(d.album)}">${esc(d.album)}</a><div><code>${esc(d.path)}</code></div></div></div>
        <div class="kv">${icon('download')}<div><a class="link" href="/o/${it.id}?dl=1">${t('Original herunterladen')}</a>${d.mp4 ? ` · <a class="link" href="/v/${it.id}?h264=1&dl=1" title="${t('Für Geräte, die das Original nicht abspielen')}">${t('als MP4')}</a>` : ''} · <a class="link" href="/o/${it.id}" target="_blank" rel="noopener">${t('öffnen')}</a>${it.k === 2 ? '' : ` · <a class="link" href="/print/${it.id}?v=${it.v}" data-print>${t('drucken')}</a>`}</div></div>`;
      $('.view-controls', p).append(...controls);
      this.renderFaceInfo();
      controls[0].setAttribute('aria-pressed', !!this.slideT);
      FS.sync();
      // the map: closed at first, the link next to "Ort" opens and closes it (kept for the next photos);
      // drawn only once open, Leaflet needs a visible box
      const mapBox = $('#vMap', p);
      let mapDrawn = false;
      const drawMap = () => {
        if (mapDrawn || !mapBox || mapBox.hidden || !window.L) return;
        mapDrawn = true;
        const mm = L.map(mapBox, { zoomControl: false, attributionControl: false }).setView([d.lat, d.lon], 13);
        tileLayer().addTo(mm);
        L.circleMarker([d.lat, d.lon], { radius: 7, color: '#fff', weight: 2, fillColor: '#f3b549', fillOpacity: 1 }).addTo(mm);
      };
      drawMap();
      $('[data-maptoggle]', p)?.addEventListener('click', (e) => {
        this.mapOpen = !this.mapOpen;
        const b = e.currentTarget;
        b.setAttribute('aria-expanded', this.mapOpen ? 'true' : 'false');
        $('span', b).textContent = this.mapOpen ? t('Karte schließen') : t('Karte öffnen');
        mapBox.hidden = !this.mapOpen;
        drawMap();
      });
      $('[data-redesc]', p)?.addEventListener('click', () => window.SK?.redescribe?.([it.id]));
      $('[data-reocr]', p)?.addEventListener('click', () => window.SK?.rerecognize?.([it.id]));
      $('[data-respeech]', p)?.addEventListener('click', () => window.SK?.retranscribe?.([it.id]));
      $('[data-print]', p)?.addEventListener('click', (e) => { e.preventDefault(); printItem(it, d); });
    },

    faceChecks: new Set(),
    async checkFaces() {
      const it = this.it;
      if (!it || this.faceChecks.has(it.id)) return;
      if (this.detail.facesMine) { toast(t('Zuerst die Bestätigung für das Foto aufheben')); return; }
      this.faceChecks.add(it.id);
      this.renderFaceInfo();
      this.drawFaces();
      const here = () => this.open_ && this.it?.id === it.id;
      try {
        const job = await post(`/api/faces/${it.id}/check`, {}, { quiet: true });
        if (job.pending && here()) toast(t('Gesichtsprüfung eingereiht'));
        const res = await window.SK.ui.untilDone(job);
        if (!res.ok) throw new Error(t(res.error || 'Fehler'));
        if (here()) this.showFaces = true;
        await this.refreshItem(it);
        if (here()) toast(t('Gesichter geprüft'));
      } catch (e) {
        toast(t('Fehler: {e}', { e: e.message }));
      } finally {
        this.faceChecks.delete(it.id);
        if (here()) { this.renderFaceInfo(); this.drawFaces(); }
      }
    },

    // Update just this section. A save must not recreate the map, lose a
    // note being typed or move the viewer to a different photo.
    renderFaceInfo() {
      const p = $('#vInfoPanel [data-face-info]');
      if (!p || !this.showInfo || !this.detail) return;
      const d = this.detail, it = this.it, rows = this.visibleFaces();
      const checking = this.faceChecks.has(it.id);
      const recheck = it.k === 1 && Account.can('admin') && (checking || S.config.faces !== 'off')
        ? `<button type="button" class="check-faces" data-checkfaces title="${t('Gesichter neu suchen und offene Namen prüfen')}"${checking || rows.some((f) => f.saving) ? ' disabled' : ''}>
            ${icon(checking ? 'clock' : 'refresh')}${t(checking ? 'Wird geprüft …' : 'Neu prüfen')}</button>` : '';
      const approveBtn = !this.showFaceApproval(d, rows) ? ''
        : d.facesMine ? `<button type="button" class="btn ghost" data-unapprove aria-pressed="true" aria-label="${t('Bestätigung aufheben')}" title="${t('Bestätigung aufheben')}">${icon('check')}${t('Bestätigt')}</button>`
          : `<button type="button" class="btn ghost" data-approve title="${t('Die Gesichter in diesem Bild sind vollständig (auch wenn keins da ist): keins kommt dazu oder fällt weg, wenn neu gesucht wird')}">${icon('check')}${t('Bestätigen')}</button>`;
      const faces = rows.map((f) => {
        if (f.saving) {
          const pic = f.idx >= 0 ? faceURL(it.id, f.idx, f.v) : f.pic;
          return `<a class="ok" aria-busy="true" title="${esc(t('Wird gespeichert …'))}">${pic ? `<img src="${esc(pic)}" alt="">` : icon('face')}<span class="face-ok">${icon('clock')}</span>${esc(f.name || t('Unbekannt'))}</a>`;
        }
        const per = f.person ? S.peopleById.get(f.person) : null;
        const name = f.name || (per ? t('Unbenannt') : t('Unbekannt'));
        const at = it.k === 2 ? `<small class="face-t" data-seek title="${t('Im Video zeigen')}">${icon('play', 'fill')}${fmtDur(f.t)}</small>` : '';
        // a named face not approved yet: the tick to approve it at once (as on the picture)
        const ok = this.tickable(f) ? `<button type="button" class="face-ok face-tick${f.ok ? ' on' : ''}" data-tick title="${f.ok ? t('Bestätigung aufheben') : t('Bestätigen')}" aria-pressed="${!!f.ok}">${icon('check')}</button>`
          : f.ok ? `<span class="face-ok" title="${t('Bestätigt')}">${icon('check')}</span>` : '';
        return `<a href="${f.person ? `#/person/${encodeURIComponent(f.person)}` : '#'}" data-face="${f.idx}"${ok ? ' class="ok"' : ''}><img src="${esc(f.pic || faceURL(it.id, f.idx, f.v))}" alt="">${ok}${esc(name)}${at}</a>`;
      }).join('');
      const faceButton = $('#vFaces');
      $('#viewControls').append(faceButton);
      p.innerHTML = `${faces || Account.can('user') ? `<h3>${t('Personen')}${recheck}</h3>
          <div class="face-controls" role="group" aria-label="${t('Gesichter')}">
            ${Account.can('user') ? `<button type="button" class="btn ghost" data-markface title="${t('Ein Gesicht selbst einrahmen, z.B. wenn es nicht erkannt wurde')}">${icon('face-plus')}${t('Markieren')}</button>` : ''}
            ${approveBtn}
          </div>${faces ? `<div class="faces">${faces}</div>` : ''}` : ''}`;
      $('.face-controls', p)?.prepend(faceButton);
      faceButton.setAttribute('aria-pressed', this.showFaces);
      $('[data-checkfaces]', p)?.addEventListener('click', () => this.checkFaces());
      if (checking) {
        for (const b of $$('[data-markface], [data-approve], [data-unapprove]', p)) b.disabled = true;
        const faces = $('.faces', p);
        if (faces) faces.inert = true;
      }
      $('[data-markface]', p)?.addEventListener('click', () => this.markFace());
      $('[data-approve]', p)?.addEventListener('click', () => this.approveFaces({ all: true, ok: true }));
      $('[data-unapprove]', p)?.addEventListener('click', () => this.approveFaces({ all: true, ok: false }));
      // a person: a tap opens the person (no person yet: asks for the name); a long press or
      // a right click opens the face's menu
      for (const a of $$('[data-face]', p)) {
        const f = rows.find((x) => x.idx === +a.dataset.face);
        let longT = 0, press = null, held = false;
        a.onpointerdown = (e) => {
          held = false;
          if (e.pointerType === 'mouse') return;
          press = { x: e.clientX, y: e.clientY };
          clearTimeout(longT);
          longT = setTimeout(() => { if (!a.isConnected || this.it !== it) return; held = true; press = null; this.faceInfoMenu(a, f, e.clientX, e.clientY, true); }, 450);
        };
        a.onpointermove = (e) => { if (press && Math.abs(e.clientX - press.x) + Math.abs(e.clientY - press.y) > 8) { clearTimeout(longT); press = null; } };
        a.onpointerup = a.onpointercancel = () => { clearTimeout(longT); press = null; };
        a.oncontextmenu = (e) => {
          e.preventDefault();
          if (!press && !held) this.faceInfoMenu(a, f, e.clientX, e.clientY, false); // a mouse; a finger has the timer
        };
        a.onclick = (e) => {
          if (held) { e.preventDefault(); held = false; return; } // the finger lifting off after a long press
          if (e.target.closest('[data-seek]')) { e.preventDefault(); this.seekFace(f); return; }
          const tk = e.target.closest('[data-tick]');
          if (tk) { e.preventDefault(); this.tickFace(f, tk); return; }
          if (!f.person || e.altKey) { e.preventDefault(); this.namePop(a, f); }
          else this.close(true);
        };
      }
    },

    // whether a face gets the tick to approve it at once: named, not approved yet, or ticked on this
    // visit (to untick); gone once the photo is shown again
    tickable(f) {
      return Account.can('user') && !!f.name && (!f.ok || (!!f.mine && this.ticks?.has(f.idx)));
    },

    // approves a face with its tick (ticked: takes it back); the tick shows the change at once
    tickFace(f, tk) {
      if (tk.disabled) return; // one change at a time: the next click goes by what was saved
      const it = this.it;
      this.ticks.add(f.idx);
      tk.classList.toggle('on', !f.ok);
      tk.disabled = true;
      this.approveFaces({ faces: [f.idx], ok: !f.ok }).then((done) => { if (!done && this.it === it) { this.renderInfo(); this.drawFaces(); } });
    },

    // Both the details and the overlay use the full list, including other video frames.
    // A whole-item approval can be undone. An empty photo can still be approved explicitly.
    showFaceApproval(d, faces) {
      if (!Account.can('user') || (this.it.k !== 1 && this.it.k !== 2) || faces.some((f) => f.saving)) return false;
      return d.facesMine || (!d.facesOK && (!faces.length || faces.some((f) => !f.ok)));
    },

    drawApproveAll(d, faces) {
      if (!this.showFaceApproval(d, faces) || (d.facesMine && !this.ticks?.has('all'))) return;
      const all = document.createElement('button');
      all.type = 'button';
      all.id = 'vApproveAll';
      all.className = `v-approve-all${d.facesMine ? ' on' : ''}`;
      all.title = d.facesMine ? t('Bestätigung aufheben') : t('Alle Gesichter in diesem Bild stimmen: sie bleiben so, wenn neu gesucht wird');
      // both labels take the room of the longer one: the button and its tick stay in place
      all.innerHTML = `${icon('check')}<span class="v-aa-l"><span class="off">${t('Alle bestätigen')}</span><span class="on">${t('Bestätigt')}</span></span>`;
      const it = this.it;
      all.onclick = (e) => {
        e.stopPropagation();
        if (all.disabled || this.it !== it) return;
        const ok = !d.facesMine;
        this.ticks.add('all');
        all.classList.toggle('on', ok);
        all.disabled = true;
        // unticked: back to what was approved before (faces approved one by one stay)
        const req = ok ? { all: true, ok: true } : this.allUndo ? { undo: this.allUndo } : { all: true, ok: false };
        this.approveFaces(req).then((res) => {
          if (ok && res && this.it === it) this.allUndo = res.undo;
          if (!res && this.it === it) this.drawFaces();
        });
      };
      $('#vStage').appendChild(all);
    },

    // a tick that another name or frame covers, or that lies beyond the right edge, goes to the
    // left of its name (kept on the right when it is no better there)
    placeTicks(ov) {
      const stage = $('#vStage').getBoundingClientRect(), right = Math.min(stage.right, innerWidth) - 2;
      const out = (tk) => tk.getBoundingClientRect().right > right;
      const covered = (tk) => {
        const r = tk.getBoundingClientRect(), e = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
        return !e || e.closest('.v-tick') !== tk;
      };
      for (const sp of $$('.tick-left', ov)) sp.classList.remove('tick-left'); // measured anew
      for (const tk of $$('.v-tick', ov)) {
        const sp = tk.parentElement, wasOut = out(tk);
        if (!wasOut && !covered(tk)) continue;
        sp.classList.add('tick-left');
        if (!wasOut && covered(tk)) sp.classList.remove('tick-left'); // covered on both sides: as it was
      }
    },

    drawFaces() {
      $('.v-faces', this.media)?.remove();
      $('#vApproveAll')?.remove();
      $('#vFaces').setAttribute('aria-pressed', this.showFaces);
      this.el.classList.toggle('faces-on', this.showFaces);
      const d = this.detail;
      if (!this.showFaces || !this.it || (this.it.k !== 1 && this.it.k !== 2)) return;
      let faces = this.visibleFaces();
      const checking = this.faceChecks.has(this.it.id);
      if (d && !checking) this.drawApproveAll(d, faces);
      if (!faces.length) return;
      if (this.it.k === 2) { // a video: the faces of the frame it is paused at
        const v = $('video', this.media);
        if (!v || !v.paused) return;
        faces = faces.filter((f) => Math.abs((f.t || 0) - v.currentTime) < 0.25);
        if (!faces.length) return;
      }
      const ov = document.createElement('div');
      ov.className = 'v-faces';
      // a named face not approved yet gets a round tick beside its name to approve it at once; ticked,
      // it stays on this visit (to untick), and is gone once the photo is shown again
      const tick = (f) => checking || f.saving ? icon('clock') : (this.tickable(f)
        ? `<button type="button" class="v-tick${f.ok ? ' on' : ''}" data-tick="${f.idx}" title="${f.ok ? t('Bestätigung aufheben') : t('Bestätigen')}" aria-pressed="${!!f.ok}">${icon('check')}</button>` : '');
      ov.innerHTML = faces.map((f) => `<div class="v-face ${f.name ? '' : 'unknown'}" data-idx="${f.idx}"${f.saving ? ' aria-busy="true"' : ''} style="left:${f.X * 100}%;top:${f.Y * 100}%;width:${f.W * 100}%;height:${f.H * 100}%"><span>${esc(f.name || (f.person ? t('Unbenannt') : '?'))}${tick(f)}</span></div>`).join('');
      this.media.appendChild(ov);
      this.placeTicks(ov);
      // the picture got another size (the details opened, the window): placed anew
      this.tickRO ??= new ResizeObserver(() => { const o = $('.v-faces', this.media); if (o) this.placeTicks(o); });
      this.tickRO.observe(this.media);
      for (const b of $$('.v-face', ov)) {
        b.onclick = (e) => {
          e.stopPropagation();
          if (checking || b.hasAttribute('aria-busy')) return;
          const tk = e.target.closest('[data-tick]');
          const f = faces.find((x) => x.idx === +b.dataset.idx);
          if (tk) this.tickFace(f, tk);
          else this.namePop(b, f);
        };
      }
    },

    // a face of a video: pause at the second it was found at and show its box
    seekFace(f) {
      const v = $('video', this.media);
      if (!v) return;
      v.pause();
      this.showFaces = true;
      if (this.sheetMode.matches) this.setSheet(Math.min(this.sheetH(), innerHeight * 0.3)); // room for the picture
      if (Math.abs(v.currentTime - (f.t || 0)) < 0.01) this.drawFaces();
      else v.currentTime = f.t || 0; // 'seeked' draws the boxes
    },

    // a long press (a right click with a mouse) on a photo while its face boxes are shown:
    // a menu at that spot (above a finger, so it is not covered). False when there is none
    // (e.g. beside the picture).
    faceMenu(x, y, touch = false) {
      if (!this.showFaces || this.faceChecks.has(this.it?.id) || (this.it?.k !== 1 && this.it?.k !== 2) || this.mark || !Account.can('user')) return false;
      const r = this.media.getBoundingClientRect();
      if (x < r.left || x > r.right || y < r.top || y > r.bottom) return false;
      const at = { x: (x - r.left) / r.width, y: (y - r.top) / r.height };
      this.ctxMenu(x, y, touch, [['face-plus', t('Gesicht hinzufügen'), () => this.markFace(at)]]);
      return true;
    },

    // a small menu at a point, above a finger so it is not covered. entries: [icon, label, action]
    ctxMenu(x, y, touch, entries) {
      $('#pop')?.remove();
      const menu = document.createElement('div');
      menu.className = 'pop v-ctx';
      menu.id = 'pop';
      menu.innerHTML = entries.map(([ic, label], i) => `<button type="button" data-i="${i}">${icon(ic)}<span>${esc(label)}</span></button>`).join('');
      document.body.appendChild(menu);
      menu.style.left = `${clamp(x, 8, innerWidth - menu.offsetWidth - 8)}px`;
      menu.style.top = `${clamp(touch ? y - menu.offsetHeight - 24 : y, 8, innerHeight - menu.offsetHeight - 8)}px`;
      const off = (e) => { if (!menu.contains(e.target)) close(); };
      const close = () => { menu.remove(); removeEventListener('pointerdown', off, true); };
      layer(menu, close);
      addEventListener('pointerdown', off, true);
      menu.onclick = (e) => {
        const b = e.target.closest('[data-i]');
        if (!b) return;
        close();
        entries[+b.dataset.i][2]();
      };
      navigator.vibrate?.(12);
    },

    // the menu of a person in the details (long press, right click)
    faceInfoMenu(a, f, x, y, touch) {
      const user = Account.can('user'), video = this.it?.k === 2;
      this.ctxMenu(x, y, touch, [
        f.person && ['people', f.name ? t('Fotos von {name}', { name: f.name }) : t('Fotos dieser Person'), () => { this.close(true); location.hash = `#/person/${encodeURIComponent(f.person)}`; }],
        [video ? 'play' : 'face', video ? t('Im Video zeigen') : t('Im Bild zeigen'), () => this.showFace(f)],
        user && ['user', f.name ? t('Name ändern …') : t('Benennen …'), () => this.namePop(a, f)],
        user && ['eye-off', f.person ? t('Nicht diese Person') : t('Ausblenden'), () => this.saveFace(f, '')],
        user && namedPeople().length && ['user-q', t('Unbekannt'), () => this.noneNamed(f)],
        user && ['face-x', t('Kein Gesicht'), () => this.saveFace(f, '-')],
        user && !f.ok && ['check', t('Bestätigen'), () => this.approveFaces({ faces: [f.idx], ok: true })],
        user && f.mine && !f.manual && ['x', t('Bestätigung aufheben'), () => this.approveFaces({ faces: [f.idx], ok: false })],
      ].filter(Boolean));
    },

    // a face is none of the people named now (it is matched to none of them)
    async noneNamed(f) {
      const it = this.it;
      const res = await post(`/api/face/${it.id}/${f.idx}`, { noneNamed: true }).catch((e) => ({ error: e.message }));
      if (res.error) { toast(t('Fehler: {e}', { e: String(res.error).replace(/^\d{3} /, '') })); return; }
      toast(t('Unbekannt'), t('Rückgängig'), async () => { await post('/api/faces/labels', { labels: res.undo }); await this.refreshItem(it); });
      await this.refreshItem(it);
    },

    // approves faces of the photo (ok false: takes it back); all: every face and the photo as a whole
    async approveFaces(req) {
      const it = this.it;
      // the last faces not approved yet: the photo is approved as a whole ("Alle bestätigen" is
      // not needed any more); taking one back takes that back too
      if (req.ok && req.faces && !req.all && this.visibleFaces().every((x) => !x.saving && (x.ok || req.faces.includes(x.idx)))) req = { ...req, all: true };
      const res = await post(`/api/faces/${it.id}/approve`, req).catch((e) => ({ error: e.message }));
      if (res.error) { toast(t('Fehler: {e}', { e: String(res.error).replace(/^\d{3} /, '') })); return false; }
      const msg = req.ok ? (req.all && !req.faces ? t('Gesichter bestätigt') : t('Gesicht bestätigt')) : t('Bestätigung aufgehoben');
      if (res.undo) toast(msg, t('Rückgängig'), async () => { await post(`/api/faces/${it.id}/approve`, { undo: res.undo }); await this.refreshItem(it); });
      else toast(msg);
      await this.refreshItem(it).catch(() => { if (this.it === it) this.drawFaces(); });
      return res;
    },

    // sharing, the original and printing: one button, its menu. The link opens this photo in the
    // gallery (for whoever may see it there); "Teilen …" uses the device's own sharing
    // (WhatsApp, mail, …) where the browser has it.
    shareMenu(anchor) {
      const it = this.it, d = this.detail;
      if (!it) return;
      const url = `${location.origin}${location.pathname}#/fotos%7C${it.id}`; // "|" encoded: chat apps keep the whole link
      menu(anchor, [
        ...(navigator.share ? [{ icon: 'share', label: t('Teilen …'), run: () => navigator.share({ title: d?.name || document.title, url }).catch(() => {}) }] : []),
        { icon: 'chat', label: t('Per WhatsApp senden'), run: () => window.open(`https://wa.me/?text=${encodeURIComponent(url)}`, '_blank', 'noopener') },
        { icon: 'link', label: t('Link kopieren'), run: () => copyText(url, t('Link kopiert')) },
        { icon: 'download', label: t('Original herunterladen'), run: () => { location.href = `/o/${it.id}?dl=1`; } },
        ...(d?.mp4 ? [{ icon: 'download', label: t('Als MP4 herunterladen'), run: () => { location.href = `/v/${it.id}?h264=1&dl=1`; } }] : []),
        ...(it.k === 2 ? [] : [{ icon: 'print', label: t('Drucken'), run: () => printItem(it, d) }]),
      ]);
    },

    // shows a face's box in the picture for a moment (a video: at the second it was found at)
    showFace(f) {
      if (this.it?.k === 2) { this.seekFace(f); return; }
      this.resetZoom();
      this.showFaces = true;
      if (this.sheetMode.matches) this.setSheet(Math.min(this.sheetH(), innerHeight * 0.3)); // room for the picture
      this.drawFaces();
      const b = $(`.v-face[data-idx="${f.idx}"]`, this.media);
      if (!b) return;
      b.classList.remove('flash');
      void b.offsetWidth; // restarts the animation
      b.classList.add('flash');
    },

    // A GET started before a write finished can arrive after it. Never
    // replace a confirmed label with that older snapshot, even after swiping.
    faceRevision: 0,
    async readDetail(it, opts) {
      for (;;) {
        const revision = this.faceRevision;
        const d = await api(`/api/item/${it.id}`, opts);
        if (this.it !== it || !this.open_ || revision === this.faceRevision) return d;
      }
    },

    faceWrites: new Set(),
    nextFace: -1,
    visibleFaces() {
      const faces = [...(this.detail?.faces || [])];
      for (const edit of this.faceWrites) {
        if (edit.item !== this.it.id) continue;
        // A concurrent detail fetch can see an addition before its POST
        // returns the index. The server stores box coordinates as float32.
        const i = edit.idx >= 0 ? faces.findIndex((f) => f.idx === edit.idx)
          : faces.findIndex((f) => f.manual && f.idx >= edit.firstNew &&
            ['X', 'Y', 'W', 'H', 't'].every((k) => Math.fround(edit[k]) === Math.fround(f[k] || 0)));
        if (i >= 0) faces[i] = edit;
        else faces.push(edit);
      }
      return faces;
    },

    // The full people list is independent of the face boxes in the viewer.
    async refreshItem(it) {
      syncPending();
      scheduleReload();
      if (route.view === 'person' && this.open_ && store.get('person-approved', 'all') !== 'all') S.personStale = true;
      // A newer save starts its own refresh, so drop older replies
      // even if the viewer moved away and back to the same photo.
      const revision = ++this.faceRevision, current = this.it;
      if (!this.open_ || current?.id !== it.id) return;
      const d = await api(`/api/item/${it.id}`, { quiet: true });
      if (!this.open_ || this.it !== current || revision !== this.faceRevision) return;
      if (!this.detail) {
        this.detail = d;
        this.renderInfo();
      } else {
        for (const k of ['faces', 'facesOK', 'facesMine', 'faceRedo']) this.detail[k] = d[k];
        this.renderFaceInfo();
      }
      this.drawFaces();
    },

    // names a face: '' not this person (no person: hidden), '-' not a face (can be undone).
    // An added face (face.add) is saved with its box.
    async saveFace(face, name) {
      const it = this.it;
      if (name && name !== '-') {
        store.set('recent-names', [name, ...store.get('recent-names', []).filter((n) => n !== name)].slice(0, 12));
        // when each name was last given, for the order "recently used" (the 300 newest)
        const used = Object.entries({ ...store.get('names-used', {}), [name]: Date.now() }).sort((a, b) => b[1] - a[1]).slice(0, 300);
        store.set('names-used', Object.fromEntries(used));
      }
      // failed (the server busy or away): once more with a tap, as long as the photo is still shown
      const sameTarget = () => face.multi
        ? face.multi.chip.isConnected && !face.multi.chip.disabled
        : this.open_ && this.it?.id === it.id && (face.add || !this.visibleFaces().some((f) => f.idx === face.idx && f.saving));
      const failed = (e) => {
        const msg = t('Fehler: {e}', { e: String(e).replace(/^\d{3} /, '') });
        if (!sameTarget()) { toast(name && name !== '-' ? `${name} · ${msg}` : msg); return; }
        toast(msg, t('Erneut versuchen'), () => { if (sameTarget()) this.saveFace(face, name); }, 10000);
      };
      if (face.multi) { // a person in all photos of a selection
        const m = face.multi, chip = m.chip, seq = SelPeople.seq;
        const showName = (text, saving) => {
          if (!chip.isConnected || seq !== SelPeople.seq) return;
          const label = $('span', chip);
          label.textContent = text || t('Unbenannt');
          label.classList.toggle('unnamed', !text);
          chip.disabled = saving;
          if (saving) chip.setAttribute('aria-busy', 'true');
          else chip.removeAttribute('aria-busy');
        };
        const rename = name && name !== '-';
        if (rename) showName(name, true);
        const res = await post(`/api/items/people/${encodeURIComponent(m.person)}`, { ids: m.ids, name }).catch((e) => ({ error: e.message }));
        if (res.error) {
          if (rename) showName(face.name, false);
          failed(res.error);
          return;
        }
        pendingName(name);
        const faces = pl(res.n, '{n} Gesicht', '{n} Gesichter');
        const msg = name === '-' ? pl(res.n, '{n} Gesicht entfernt', '{n} Gesichter entfernt')
          : name ? t('{faces} als {name} gespeichert', { faces, name })
            : face.name ? t('{faces}: nicht {name}', { faces, name: face.name }) : t('{faces} ausgeblendet', { faces });
        const after = () => { SelPeople.load(); syncPending(); scheduleReload(); };
        toast(msg, t('Rückgängig'), async () => { await post('/api/faces/labels', { labels: res.undo }); after(); toast(t('Wiederhergestellt')); });
        after();
        return;
      }
      if (!it || !this.open_) return;
      if (!face.add && (!name || name === '-')) {
        const res = await post(`/api/face/${it.id}/${face.idx}`, { name }).catch((e) => ({ error: e.message }));
        if (res.error) { failed(res.error); return; }
        if (name === '-') toast(t('Kein Gesicht'), t('Rückgängig'), async () => { await post('/api/faces/labels', { labels: res.undo }); await this.refreshItem(it); });
        else toast(t('Entfernt'));
        await this.refreshItem(it);
        return;
      }

      // An addition has no server index yet. Negative indices and the
      // local crop belong only to the preview and never go to an API.
      const box = face.add && { X: face.box.x, Y: face.box.y, W: face.box.w, H: face.box.h, t: face.t || 0 };
      const preview = box ? {
        ...box, manual: true, idx: this.nextFace--, pic: face.pic,
        firstNew: 1 + Math.max(-1, ...(this.detail?.faces || []).map((f) => f.idx)),
      } : face;
      const person = name && S.people.find((p) => p.name === name)?.id;
      const edit = { ...preview, item: it.id, name, person, saving: true };
      this.faceWrites.add(edit);
      if (box) this.showFaces = true;
      this.renderFaceInfo();
      this.drawFaces();
      const res = await post(`/api/face/${it.id}/${box ? 'add' : face.idx}`, { ...box, name }, { quiet: true }).catch((e) => ({ error: e.message }));
      this.faceWrites.delete(edit);
      const here = this.open_ && this.it?.id === it.id;
      if (res.error) {
        if (here) { this.renderFaceInfo(); this.drawFaces(); }
        failed(res.error);
        return;
      }
      const idx = box ? res.idx : face.idx;
      if (here && this.detail) {
        // Keep the accepted change even if reloading the details fails.
        const faces = this.detail.faces ||= [];
        const row = { ...edit, saving: false, idx, ok: true };
        const i = faces.findIndex((f) => f.idx === idx);
        if (i < 0) faces.push(row); else faces[i] = row;
        this.renderFaceInfo();
        this.drawFaces();
      }
      pendingName(name, it.id, idx);
      if (here) toast(name ? t('Als {name} gespeichert', { name }) : t('Gesicht markiert'));
      await this.refreshItem(it).catch(() => {});
    },

    // draws a box around a face by hand (a paused video: on its frame). The box can then be
    // moved and resized before the name is asked for. at: a point of the picture (0..1) that
    // gets a box right away instead of drawing one.
    markFace(at) {
      if (!Account.need('user')) return;
      const it = this.it, m = this.media;
      this.mark?.end(); // first: it gives the video its controls back
      const v = it.k === 2 ? $('video', m) : null;
      v?.pause();
      // a video: its own controls (the big play button in the middle) go while marking; it
      // plays and pauses with a button of the bar, the box goes on the frame shown at "next"
      const hadControls = !!v?.controls;
      if (v) v.controls = false;
      const lv = $('.live-v', m); // a Live Photo: the box is drawn on the still photo
      if (lv) { lv.pause(); lv.classList.remove('on'); }
      getSelection()?.removeAllRanges(); // a long press may have started one
      // a zoomed picture stays zoomed (the zoom can still be changed); afterwards it is as before
      const zoom0 = { ...this.zoom };
      if (this.sheetMode.matches) this.setSheet(Math.min(this.sheetH(), innerHeight * 0.3)); // room for the picture
      $('#pop')?.remove();
      const ov = document.createElement('div');
      ov.className = 'v-mark';
      m.appendChild(ov);
      // the hint lies on the stage, not on the picture (which zooms); after a while only its
      // button stays, a tap on it shows the text again
      const hintBar = document.createElement('div');
      hintBar.className = 'v-mark-hint';
      hintBar.innerHTML = `<span></span><button type="button" data-cancel>${t('Abbrechen')}</button>`;
      this.stage.appendChild(hintBar);
      const hint = $('span', hintBar);
      let foldT = 0;
      const unfold = () => {
        hintBar.classList.remove('folded');
        clearTimeout(foldT);
        foldT = setTimeout(() => hintBar.classList.add('folded'), 5000);
      };
      const box = document.createElement('div');
      box.className = 'v-face mark';
      // on a touch screen a grip under the box moves it too (the finger does not cover the box)
      if (isTouch) box.innerHTML = `<i class="mark-grip" title="${t('Verschieben')}">${icon('drag')}</i>`;
      // zoom, size and confirm buttons next to the box; outside the picture, so they also fit
      // beside a small one
      const tools = document.createElement('div');
      tools.className = 'v-mark-tools';
      tools.innerHTML = `${v ? `<button type="button" data-k="play" title="${t('Abspielen')} / ${t('Pause')}">${icon('play')}</button><span class="sep"></span>` : ''}<button type="button" data-k="zo" title="${t('Verkleinern')}">${icon('zoom-out')}</button>
        <button type="button" data-k="zi" title="${t('Vergrößern')}">${icon('zoom-in')}</button>
        <span class="sep"></span>
        <button type="button" data-k="-" title="${t('Rahmen kleiner')} (−)">${icon('minus')}</button>
        <button type="button" data-k="+" title="${t('Rahmen größer')} (+)">${icon('plus')}</button>
        <button type="button" class="ok" data-k="ok" title="${t('Weiter')} (Enter)">${icon('check')}<span>${t('Weiter')}</span></button>`;
      this.el.classList.add('marking'); // bars out of the way
      let b = null, drag = null;
      // the bar has one place: the middle of the stage's bottom edge. Wherever the box goes and
      // however the picture zooms, its buttons stay under the finger and can be tapped again
      // and again.
      const placeTools = () => {
        if (!tools.isConnected) return;
        const s = this.stage.getBoundingClientRect(), tw = tools.offsetWidth, th = tools.offsetHeight;
        tools.style.left = `${clamp(s.left + s.width / 2 - tw / 2, 8, innerWidth - tw - 8)}px`;
        tools.style.top = `${clamp(Math.min(s.bottom, innerHeight) - th - 12, 8, innerHeight - th - 8)}px`;
      };
      const ro = new ResizeObserver(placeTools); // the stage changes size (sheet, rotation)
      ro.observe(this.stage);
      const playIcon = () => { const pb = $('[data-k="play"]', tools); if (pb) pb.innerHTML = icon(v.paused ? 'play' : 'pause'); };
      v?.addEventListener('play', playIcon);
      v?.addEventListener('pause', playIcon);
      const done = () => {
        ov.remove();
        hintBar.remove();
        clearTimeout(foldT);
        tools.remove();
        ro.disconnect();
        if (v) {
          v.removeEventListener('play', playIcon);
          v.removeEventListener('pause', playIcon);
          v.controls = hadControls;
        }
        if (this.zoom.s !== zoom0.s || this.zoom.x !== zoom0.x || this.zoom.y !== zoom0.y) {
          this.zoom = zoom0;
          this.animateZoom();
          this.applyZoom();
        }
        $('#pop')?.remove();
        this.el.classList.remove('marking');
        if (this.mark === mark) this.mark = null;
      };
      // with a box: it can be moved and resized; without: one is drawn
      const adjusting = (on) => {
        const text = on ? t('Rahmen auf das Gesicht schieben, Größe mit − und +') : t('Rahmen um das Gesicht ziehen oder auf das Gesicht tippen');
        if (hint.textContent !== text) { hint.textContent = text; unfold(); }
        if (!on) { tools.remove(); return; }
        $('#pop')?.remove();
        document.body.appendChild(tools);
        placeTools();
      };
      // keepTools: the bar stays (resizing)
      const place = (nb, keepTools = false) => {
        const w = clamp(nb.w, 0, 1), h = clamp(nb.h, 0, 1);
        b = { x: clamp(nb.x, 0, 1 - w), y: clamp(nb.y, 0, 1 - h), w, h };
        if (!box.isConnected) ov.appendChild(box);
        Object.assign(box.style, { left: `${b.x * 100}%`, top: `${b.y * 100}%`, width: `${w * 100}%`, height: `${h * 100}%` });
        box.classList.toggle('grip-up', b.y + h > 0.8); // no room under it: the grip above
        if (!keepTools) placeTools();
      };
      // a square box around a point: given size (fractions), or a fifth of the shorter side of
      // what is seen of the picture (zoomed in: of the stage)
      const around = (p, size) => {
        const r = ov.getBoundingClientRect(), st = this.stage.getBoundingClientRect();
        const side = Math.min(r.width, r.height, st.width, st.height) * 0.2;
        const w = size?.w ?? side / r.width, h = size?.h ?? side / r.height;
        place({ x: p.x - w / 2, y: p.y - h / 2, w, h });
      };
      // grows or shrinks the box around its middle, at most to the whole picture
      const resize = (f) => {
        if (!b) return;
        const r = ov.getBoundingClientRect();
        f = Math.min(f, 1 / b.w, 1 / b.h);
        if (f < 1 && Math.min(b.w * r.width, b.h * r.height) * f < 16) return;
        const w = b.w * f, h = b.h * f;
        place({ x: b.x - (w - b.w) / 2, y: b.y - (h - b.h) / 2, w, h }, true);
      };
      // zooms the picture in or out, the box in the middle of the stage (as far as the picture
      // reaches); the bar follows once the picture is there
      const zoomBox = (f) => {
        const st = this.stage.getBoundingClientRect(), r = (b ? box : ov).getBoundingClientRect();
        this.animateZoom();
        const ns = this.zoom.s * f;
        if (ns < 1.05) this.resetZoom(); // back to the whole picture (not a hair above it)
        else this.zoomAt(r.left + r.width / 2, r.top + r.height / 2, ns, st.left + st.width / 2, st.top + st.height / 2);
        setTimeout(placeTools, 260);
      };
      // the face as a small picture for the question, cut from what is shown (the face's own
      // picture is made only when it is saved)
      const preview = () => {
        try {
          const src = v || $$('img', m).filter((i) => i.complete && i.naturalWidth).sort((x, y) => y.naturalWidth - x.naturalWidth)[0];
          const W = v ? v.videoWidth : src?.naturalWidth, H = v ? v.videoHeight : src?.naturalHeight;
          if (!W || !H) return '';
          const side = Math.max(b.w * W, b.h * H) * 1.15, cx = (b.x + b.w / 2) * W, cy = (b.y + b.h / 2) * H;
          const c = document.createElement('canvas');
          c.width = c.height = 96;
          c.getContext('2d').drawImage(src, cx - side / 2, cy - side / 2, side, side, 0, 0, 96, 96);
          return c.toDataURL('image/jpeg', 0.85);
        } catch {
          return '';
        }
      };
      const ok = () => {
        if (!b) return;
        v?.pause();
        tools.remove();
        this.namePop(box, { add: true, box: b, t: v ? v.currentTime : 0, pic: preview(), back: () => adjusting(true) }, done);
      };
      const mark = (this.mark = {
        end: done,
        // keys while marking: true when used
        key: (e) => {
          if ($('#pop')) { // the name: Escape goes back to the box
            if (e.key !== 'Escape') return false;
            adjusting(true);
            return true;
          }
          const step = e.shiftKey ? 0.05 : 0.01;
          switch (e.key) {
            case 'Escape': done(); break;
            case 'Enter': ok(); break;
            case '+': case '=': resize(1.2); break;
            case '-': resize(1 / 1.2); break;
            case 'ArrowLeft': if (b) place({ ...b, x: b.x - step }); break;
            case 'ArrowRight': if (b) place({ ...b, x: b.x + step }); break;
            case 'ArrowUp': if (b) place({ ...b, y: b.y - step }); break;
            case 'ArrowDown': if (b) place({ ...b, y: b.y + step }); break;
            default: return false;
          }
          return true;
        },
      });
      hintBar.onclick = (e) => {
        e.stopPropagation();
        if (e.target.closest('[data-cancel]')) done();
        else unfold();
      };
      for (const ev of ['pointerdown', 'dblclick', 'touchstart']) hintBar.addEventListener(ev, (e) => e.stopPropagation());
      tools.onclick = (e) => {
        const k = e.target.closest('[data-k]')?.dataset.k;
        if (k === '+') resize(1.2);
        if (k === '-') resize(1 / 1.2);
        if (k === 'zi') zoomBox(1.6);
        if (k === 'zo') zoomBox(1 / 1.6);
        if (k === 'play') v.paused ? v.play().catch(() => {}) : v.pause();
        if (k === 'ok') ok();
      };
      const pos = (e) => {
        const r = ov.getBoundingClientRect();
        return { x: clamp((e.clientX - r.left) / r.width, 0, 1), y: clamp((e.clientY - r.top) / r.height, 0, 1) };
      };
      // on the box, or a few pixels around it (a finger covers more than the edge)
      const onBox = (e) => {
        if (!b) return false;
        const r = ov.getBoundingClientRect(), p = pos(e), sx = 12 / r.width, sy = 12 / r.height;
        return p.x >= b.x - sx && p.x <= b.x + b.w + sx && p.y >= b.y - sy && p.y <= b.y + b.h + sy;
      };
      const draw = (a, c) => place({ x: Math.min(a.x, c.x), y: Math.min(a.y, c.y), w: Math.abs(a.x - c.x), h: Math.abs(a.y - c.y) });
      // moving the box by finger is fine-grained: it goes half as far as the finger, starts only
      // after a few pixels (no jump when touching it), and the twitch of a finger lifting off
      // is taken back
      ov.onpointerdown = (e) => {
        e.preventDefault(); e.stopPropagation();
        getSelection()?.removeAllRanges();
        ov.setPointerCapture(e.pointerId);
        const p = pos(e);
        if (e.target.closest('.mark-grip') || onBox(e)) {
          drag = { x: e.clientX, y: e.clientY, b0: b, move: true, live: false, k: e.pointerType === 'mouse' ? 1 : 0.5, hist: [] };
          adjusting(true);
          return;
        }
        drag = { p, prev: b };
        $('#pop')?.remove();
        draw(p, p);
      };
      ov.onpointermove = (e) => {
        if (!drag) {
          if (e.pointerType === 'mouse') ov.style.cursor = onBox(e) ? 'move' : '';
          return;
        }
        e.stopPropagation();
        if (!drag.move) { draw(drag.p, pos(e)); return; }
        if (!drag.live) {
          if (Math.hypot(e.clientX - drag.x, e.clientY - drag.y) < 5) return;
          Object.assign(drag, { live: true, x: e.clientX, y: e.clientY }); // from here, without the dead pixels
          return;
        }
        const r = ov.getBoundingClientRect();
        place({ ...drag.b0, x: drag.b0.x + ((e.clientX - drag.x) * drag.k) / r.width, y: drag.b0.y + ((e.clientY - drag.y) * drag.k) / r.height });
        drag.hist.push({ t: e.timeStamp, b });
        if (drag.hist.length > 30) drag.hist.shift();
      };
      ov.onpointerup = ov.onpointercancel = (e) => {
        if (!drag) return;
        e.stopPropagation();
        const d = drag;
        drag = null;
        if (d.move && d.hist.length) {
          // where the box was a moment before letting go, when it moved only a little since
          const was = [...d.hist].reverse().find((h) => e.timeStamp - h.t >= 90);
          const r = ov.getBoundingClientRect();
          if (was && Math.hypot((b.x - was.b.x) * r.width, (b.y - was.b.y) * r.height) < 10) place(was.b);
        }
        // a tap: the box goes there, keeping its size; the first one gets a size of its own
        if (!d.move && (b.w < 0.02 || b.h < 0.02)) around(d.p, d.prev);
        adjusting(true);
      };
      ov.addEventListener('wheel', (e) => {
        e.preventDefault(); e.stopPropagation();
        if (!b) return;
        if (!tools.isConnected) adjusting(true);
        resize(Math.exp(-e.deltaY * 0.0022));
      }, { passive: false });
      for (const ev of ['click', 'dblclick', 'touchstart']) ov.addEventListener(ev, (e) => e.stopPropagation());
      if (at) around(at);
      adjusting(!!at);
    },

    // asks who a face is. A tap on a person saves; a new name is typed only after "Neue
    // Person" (so on a phone the keyboard comes up only then; there is no search there, the
    // list scrolls instead). On a narrow screen a bottom sheet like the details: its grip sets
    // the height (the picture stays whole above it), a flick down closes it. face.add: a box
    // marked by hand (face.box, face.t, face.back: back to adjusting the box); onClose: called
    // when the question goes away.
    namePop(anchor, face, onClose) {
      if (!Account.need('user')) return;
      $('#pop')?.remove();
      // one entry per name; the group with the most photos gives the picture, all of them the count
      const people = new Map(), total = new Map();
      for (const p of namedPeople()) {
        total.set(p.name, (total.get(p.name) || 0) + (p.count || 0));
        if (!(people.get(p.name)?.count >= p.count)) people.set(p.name, p);
      }
      const recent = store.get('recent-names', []).filter((n) => people.has(n)).slice(0, 12);
      const img = (n) => { const c = people.get(n).cover; return c ? `<img src="${faceURL(c.item, c.idx)}" alt="" loading="lazy">` : '<i></i>'; };
      // suggestions: the named people the face looks like (asked of the server below), on top
      // of the list; their picture glows from behind, the more alike the brighter (--g 0..1:
      // the level, and within it the score among the suggestions)
      let sugg = [];
      const SUG = { high: t('Sehr ähnlich'), mid: t('Ähnlich'), low: t('Vielleicht') };
      const glow = (sg) => {
        const lo = Math.min(...sugg.map((x) => x.score)), hi = Math.max(...sugg.map((x) => x.score));
        const rel = hi > lo ? (sg.score - lo) / (hi - lo) : 1;
        return clamp(({ high: 0.7, mid: 0.4, low: 0.12 }[sg.level] ?? 0.12) + 0.3 * rel, 0, 1).toFixed(2);
      };
      const person = (n) => {
        const sg = sugg.find((x) => x.name === n), last = sg && sugg[sugg.length - 1] === sg;
        const cls = [n === face.name && 'cur', sg && `sug sug-${sg.level}`, last && 'sug-last'].filter(Boolean).join(' ');
        const extra = sg ? ` style="--g:${glow(sg)}" title="${esc(SUG[sg.level] || '')} · ${t('Ähnlichkeit {p} %', { p: Math.round(Math.max(sg.score, 0) * 100) })}"` : '';
        return `<button type="button" data-name="${esc(n)}"${cls ? ` class="${cls}"` : ''}${extra}>${img(n)}<span>${esc(n)}</span>${n === face.name ? icon('check') : ''}</button>`;
      };
      // the list in an order of one's choice (kept): first name, last name, most photos, recently used
      const SORTS = [['first', t('Vorname')], ['last', t('Nachname')], ['count', t('Meiste Fotos')], ['recent', t('Zuletzt benutzt')]];
      let sort = SORTS.some(([k]) => k === store.get('name-sort')) ? store.get('name-sort') : 'first';
      const words = (n) => n.trim().split(/\s+/);
      const lastKey = (n) => { const w = words(n); return [w[w.length - 1], ...w.slice(0, -1)].join(' '); };
      const sorted = () => {
        // names given before this was kept: in the order of the recent ones
        const used = store.get('names-used', {}), abc = (a, b) => a.localeCompare(b);
        const when = (x) => used[x] || (recent.includes(x) ? recent.length - recent.indexOf(x) : 0);
        const by = {
          first: abc,
          last: (a, b) => lastKey(a).localeCompare(lastKey(b)) || abc(a, b),
          count: (a, b) => (total.get(b) || 0) - (total.get(a) || 0) || abc(a, b),
          recent: (a, b) => when(b) - when(a) || abc(a, b),
        }[sort];
        const top = sugg.map((x) => x.name);
        return [...top, ...[...people.keys()].filter((n) => !top.includes(n)).sort(by)];
      };
      const names = sorted();
      // the recent ones as chips with their first names (more of them fit); the same first
      // name twice: with the initial of the last name
      const firsts = recent.map((n) => words(n)[0]);
      const chip = (n, i) => {
        const w = words(n), short = w.length > 1 && firsts.filter((f) => f === firsts[i]).length > 1 ? `${w[0]} ${w[w.length - 1][0]}.` : w[0];
        return `<button type="button" data-name="${esc(n)}" title="${esc(n)}">${img(n)}<span>${esc(short)}</span></button>`;
      };
      const sortLabel = () => SORTS.find(([k]) => k === sort)[1];
      const sheet = this.sheetMode.matches;
      const pop = document.createElement('div');
      pop.className = `pop name-pop${isTouch ? ' touch' : ''}${sheet ? ' sheet' : ''}${face.multi ? ' themed' : ''}`; // themed: over the page, not the viewer
      pop.id = 'pop';
      // the face asked about; a person in a selection: its picture, and in how many photos
      const m = face.multi;
      const pic = m ? faceURL(m.cover.item, m.cover.idx) : face.add ? face.pic || '' : faceURL(this.it.id, face.idx);
      pop.innerHTML = `<div class="np-head"${sheet ? ` title="${t('Ziehen: Höhe ändern')}"` : ''}>${pic ? `<img src="${pic}" alt="">` : ''}<div><b>${face.name ? t('Ist das {name}?', { name: esc(face.name) }) : t('Wer ist das?')}</b>${m ? `<small>${pl(m.items, 'in {n} Foto', 'in {n} Fotos')}</small>` : ''}<small class="np-sugstate" hidden></small></div>${names.length > 1 ? `<button type="button" class="np-sort" data-a="sort" title="${t('Sortieren')}" aria-haspopup="menu">${icon('sort')}<span>${esc(sortLabel())}</span></button>` : ''}${sheet ? '' : `<button type="button" class="btn ghost icon np-x" data-a="cancel" title="${t('Schließen')}">${icon('x')}</button>`}</div>
        ${recent.length ? `<div class="np-recent">${recent.map(chip).join('')}</div>` : ''}
        ${names.length && !isTouch ? `<input type="search" class="np-search" placeholder="${t('Person suchen')}" autocomplete="off" enterkeyhint="done">` : ''}
        ${names.length ? `<div class="np-list">${names.map(person).join('')}<button type="button" class="np-typed" data-a="typed" hidden>${icon('plus')}<span></span></button></div>` : ''}
        <button type="button" class="np-add" data-a="new">${icon('plus')}<span>${t('Neue Person …')}</span></button>
        <form class="np-form" hidden><input class="np-name" placeholder="${t('Name der neuen Person')}" autocomplete="off" enterkeyhint="done">
          <div class="row"><button class="primary">${t('Speichern')}</button><button type="button" data-a="back">${t('Zurück')}</button></div></form>
        ${face.add ? `<div class="row np-acts np-mark"><button type="button" data-a="adjust" aria-label="${t('Zurück')}" title="${t('Zurück')}">${icon('left')}</button><button type="button" data-a="noname">${t('Ohne Namen speichern')}</button><button type="button" data-a="cancel">${t('Abbrechen')}</button></div>`
          : `<div class="row np-acts">${m || face.idx === undefined ? '' : face.mine ? `<button type="button" data-a="unok" title="${t('Bestätigung aufheben')}">${icon('x')}<span>${t('Bestätigung aufheben')}</span></button>`
              : !face.ok ? `<button type="button" data-a="ok" title="${t('Das Gesicht stimmt: es bleibt so, wenn neu gesucht wird')}">${icon('check')}<span>${t('Bestätigen')}</span></button>` : ''}<button type="button" data-a="not">${face.person ? t('Nicht diese Person') : t('Ausblenden')}</button>
            ${namedPeople().length && !m ? `<button type="button" data-a="nonenamed" title="${t('Keine der Personen mit Namen: wird keiner von ihnen zugeordnet')}">${icon('user-q')}<span>${t('Unbekannt')}</span></button>` : ''}
            <button type="button" data-a="noface" title="${t('Falsch erkannt: kein Gesicht. Wird nicht mehr gezeigt, andere Gesichter bleiben.')}">${icon('face-x')}<span>${t('Kein Gesicht')}</span></button></div>`}`;
      // a sheet in the viewer shares it with the picture; one for a selection lies over the page
      (sheet && !m ? this.el : document.body).appendChild(pop);
      const search = $('.np-search', pop), list = $('.np-list', pop), typed = $('.np-typed', pop), recentEl = $('.np-recent', pop);
      const form = $('.np-form', pop), nameIn = $('.np-name', pop);
      const adding = () => pop.classList.contains('adding');
      // the sheet's height, remembered per device class like the details'
      const sheetKey = `name-sheet-${devClass()}`;
      let sheetH = innerHeight * clamp(+store.get(sheetKey, 0.55) || 0.55, 0.2, 0.92);
      // below the face; no room: above it, else beside it; above the keyboard while it is up.
      // On a touch screen as tall as the larger room above or below the face allows, the list
      // scrolling inside (too little room: the whole screen). The sheet: its height, above the
      // keyboard; the picture gets the room above it.
      const position = () => {
        if (!pop.isConnected) return;
        const vv = window.visualViewport;
        if (sheet) {
          const kb = vv ? Math.max(0, innerHeight - vv.height - vv.offsetTop) : 0;
          const h = Math.round(clamp(sheetH, 0, innerHeight - kb - 56));
          pop.style.height = `${h}px`;
          pop.style.bottom = `${kb}px`;
          this.el.style.setProperty('--nsheet', `${h + kb}px`);
          return;
        }
        // the face with its name label under it: the question does not cover the name
        const r0 = anchor.getBoundingClientRect(), lab = anchor.matches?.('.v-face') ? $(':scope > span', anchor)?.getBoundingClientRect() : null;
        const r = lab ? { left: r0.left, right: Math.max(r0.right, lab.right), top: r0.top, bottom: Math.max(r0.bottom, lab.bottom), width: r0.width } : r0;
        const top0 = vv ? vv.offsetTop : 0, h = vv ? vv.height : innerHeight, pw = pop.offsetWidth;
        const below = top0 + h - 8 - (r.bottom + 8), above = r.top - 8 - (top0 + 8);
        if (isTouch) {
          const room = Math.max(below, above);
          pop.style.maxHeight = `${room >= 260 ? room : h - 16}px`;
        }
        const ph = pop.offsetHeight;
        let top = r.bottom + 8, left = r.left + r.width / 2 - pw / 2;
        if (ph > below) {
          if (ph <= above) top = r.top - 8 - ph;
          else if (r.right + 8 + pw <= innerWidth - 8) [left, top] = [r.right + 8, r.top];
          else if (r.left - 8 - pw >= 8) [left, top] = [r.left - 8 - pw, r.top];
        }
        pop.style.left = `${clamp(left, 8, innerWidth - pw - 8)}px`;
        pop.style.top = `${clamp(top, top0 + 8, top0 + h - ph - 8)}px`;
      };
      pop.position = position;
      position();
      if (sheet) {
        gripDrag($('.np-head', pop), () => pop.offsetHeight, (h) => { sheetH = h; position(); }, (now, h, v) => {
          if (sheetGone(now, h, v)) { dismiss(); return; }
          sheetH = Math.max(now, 200); // a lower one would hide the list
          position();
          store.set(sheetKey, Math.round((sheetH / innerHeight) * 1000) / 1000);
        });
      }
      // the people of the list whose name contains q. While a new name is typed: only those,
      // as a hint (none: no list); in the search: also the typed name as a new person.
      const filter = (q) => {
        const ql = q.toLowerCase();
        let any = false, exact = false;
        for (const b of list ? $$('[data-name]', list) : []) {
          const n = b.dataset.name.toLowerCase();
          b.hidden = !n.includes(ql);
          any ||= !b.hidden;
          exact ||= n === ql;
        }
        // the person Enter in the search takes, marked so the choice is never a surprise:
        // the exact name, else the first match
        const shown = list ? $$('[data-name]', list).filter((b) => !b.hidden) : [];
        const hit = q && search && !adding() ? shown.find((b) => b.dataset.name.toLowerCase() === ql) || shown[0] : null;
        for (const b of shown) b.classList.toggle('hit', b === hit);
        hit?.scrollIntoView({ block: 'nearest' });
        if (typed) {
          typed.hidden = !q || exact || adding();
          $('span', typed).textContent = t('„{name}“ als neue Person', { name: q });
        }
        if (list) list.hidden = adding() && (!q || !any);
        if (recentEl) recentEl.hidden = !!q;
        if (adding()) position();
      };
      const setAdding = (on) => {
        pop.classList.toggle('adding', on);
        form.hidden = !on;
        if (on) {
          nameIn.value = search?.value.trim() || '';
          nameIn.focus();
        }
        filter(on ? nameIn.value.trim() : search?.value.trim() || '');
        position();
        if (!on && search && !isTouch) search.focus();
      };
      // the keys go to it (Escape, arrows), also without a search field
      pop.tabIndex = -1;
      if (search && !isTouch) search.focus();
      else pop.focus({ preventScroll: true });
      const close = () => { pop.remove(); onClose?.(); };
      // swiped away: a box marked by hand can still be adjusted
      const dismiss = () => { if (face.back) { pop.remove(); face.back(); } else close(); };
      layer(pop, () => { removeEventListener('pointerdown', off, true); dismiss(); });
      // a press beside it puts it away (a box marked by hand: back to the box)
      const off = (e) => {
        if (pop.isConnected && (pop.contains(e.target) || e.target.closest('.sp, .adm-menu'))) return;
        removeEventListener('pointerdown', off, true);
        if (pop.isConnected) dismiss();
      };
      addEventListener('pointerdown', off, true);
      const save = (name) => { close(); this.saveFace(face, name); };
      // the people shown and the new-person entry, for the arrow keys
      const choices = () => $$('[data-name], .np-typed', pop).filter((b) => !b.hidden && !b.closest('[hidden]'));
      if (search) {
        search.oninput = () => filter(search.value.trim());
        search.onkeydown = (e) => {
          e.stopPropagation();
          if (e.key === 'Escape') close();
          if (e.key === 'ArrowDown') { e.preventDefault(); choices().find((b) => b.parentNode === list)?.focus(); }
          if (e.key === 'Enter') {
            const q = search.value.trim(), hit = $('[data-name].hit:not([hidden])', list);
            if (q) save(hit ? hit.dataset.name : q);
          }
        };
      }
      nameIn.oninput = () => filter(nameIn.value.trim());
      nameIn.onkeydown = (e) => {
        e.stopPropagation();
        if (e.key === 'Escape') setAdding(false);
      };
      form.onsubmit = (e) => {
        e.preventDefault();
        const name = nameIn.value.trim();
        if (name) save(name);
        else nameIn.focus();
      };
      pop.onkeydown = (e) => {
        if (e.key === 'Escape' && !adding()) { e.stopPropagation(); dismiss(); return; }
        if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
        const bs = choices(), i = bs.indexOf(document.activeElement);
        if (i < 0) return;
        e.preventDefault();
        e.stopPropagation();
        if (i === 0 && e.key === 'ArrowUp' && search) search.focus();
        else bs[clamp(i + (e.key === 'ArrowDown' ? 1 : -1), 0, bs.length - 1)].focus();
      };
      let suggest = null; // asks for the suggestions (again)
      pop.onclick = (e) => {
        const n = e.target.closest('[data-name]')?.dataset.name;
        if (n) { save(n); return; }
        const a = e.target.closest('[data-a]')?.dataset.a;
        if (a === 'new') setAdding(true);
        if (a === 'back') setAdding(false);
        if (a === 'adjust') dismiss();
        if (a === 'typed') save(search.value.trim());
        if (a === 'noname' || a === 'not') save('');
        if (a === 'cancel') close();
        if (a === 'retry') suggest?.();
        if (a === 'noface') save('-');
        if (a === 'nonenamed') { close(); this.noneNamed(face); }
        if (a === 'ok' || a === 'unok') { close(); this.approveFaces({ faces: [face.idx], ok: a === 'ok' }); }
        if (a === 'sort') {
          const btn = e.target.closest('[data-a]');
          menu(btn, SORTS.map(([k, l]) => ({ icon: k === sort ? 'check' : 'none', label: l, run: () => resort(k) })));
        }
      };
      // a new order: the list drawn again, the search or the typed name still applies
      const resort = (k) => {
        sort = k;
        store.set('name-sort', k);
        $('.np-sort span', pop).textContent = sortLabel();
        if (list) {
          list.innerHTML = `${sorted().map(person).join('')}`;
          list.appendChild(typed);
          list.scrollTop = 0;
        }
        filter(adding() ? nameIn.value.trim() : search?.value.trim() || '');
        // the keys go to the question again (the menu took them)
        if (search && !isTouch) search.focus();
        else $('.np-sort', pop).focus({ preventScroll: true });
      };
      // the suggestions: a face marked by hand is looked at by the face service first (a moment),
      // a found face has its features already. Meanwhile the list is there as always.
      const it = this.it, state = $('.np-sugstate', pop);
      const ask = () => (m || !list || !it ? null
        : face.add ? post(`/api/face/${it.id}/suggest`, { X: face.box.x, Y: face.box.y, W: face.box.w, H: face.box.h, t: face.t || 0 }, { quiet: true })
          : face.idx != null ? api(`/api/face/${it.id}/${face.idx}/suggest`, { quiet: true }) : null);
      // the face service away: saving works all the same (the features come later in the
      // background), only the suggestions are missing; asked again with a tap
      const showState = (text, retry = false) => {
        state.innerHTML = `${esc(text)}${retry ? ` <button type="button" class="link np-retry" data-a="retry">${icon('refresh')}<span>${t('Erneut versuchen')}</span></button>` : ''}`;
        state.hidden = !text;
      };
      suggest = () => {
        const req = ask();
        if (!req) return;
        const slow = setTimeout(() => pop.isConnected && showState(t('Suche ähnliche Personen …')), 300);
        req.then((res) => {
          clearTimeout(slow);
          if (!pop.isConnected) return;
          sugg = (res.suggestions || []).filter((x) => people.has(x.name));
          showState(res.recognition === false ? '' : sugg.length ? pl(sugg.length, '{n} Vorschlag', '{n} Vorschläge') : res.error ? t('Gesichtserkennung gerade nicht erreichbar') : face.add ? t('Keine ähnliche Person gefunden') : '', !sugg.length && !!res.error);
          if (!sugg.length) return;
          const had = document.activeElement;
          list.innerHTML = `${sorted().map(person).join('')}`;
          list.appendChild(typed);
          list.scrollTop = 0;
          filter(adding() ? nameIn.value.trim() : search?.value.trim() || '');
          if (had && !had.isConnected) { // a person had the focus: the same one, drawn anew, gets it back
            const again = had.dataset?.name && $$('[data-name]', list).find((b) => b.dataset.name === had.dataset.name);
            (again || pop).focus({ preventScroll: true });
          }
          position();
        }).catch(() => { clearTimeout(slow); if (pop.isConnected) showState(t('Gesichtserkennung gerade nicht erreichbar'), true); });
      };
      suggest();
    },

    // --- zoom & gestures (transform-origin 0 0: screen = layout box + translate + scale)
    resetZoom(animate = false) {
      this.zoom = { s: 1, x: 0, y: 0 };
      if (animate) this.animateZoom();
      this.applyZoom();
    },
    // the next transform change glides instead of jumping
    animateZoom() {
      const m = this.media;
      m.style.transition = 'transform .22s cubic-bezier(.2, .8, .2, 1), opacity .22s';
      clearTimeout(this.animT);
      this.animT = setTimeout(() => { m.style.transition = ''; }, 260);
    },
    // stage and untransformed media box in screen pixels (offsets ignore transforms)
    geom() {
      const st = this.stage.getBoundingClientRect(), m = this.media;
      return { sx: st.left, sy: st.top, sw: st.width, sh: st.height, bx: st.left + m.offsetLeft, by: st.top + m.offsetTop, w: m.offsetWidth, h: m.offsetHeight };
    },
    // keeps the picture on the stage: centred while smaller, no empty margin where it could fill the stage
    clampZoom() {
      const z = this.zoom, g = this.geom();
      const fit = (pos, base, size, s0, ss) => {
        const sz = size * z.s;
        return sz <= ss ? s0 + (ss - sz) / 2 - base : clamp(pos, s0 + ss - sz - base, s0 - base);
      };
      z.x = fit(z.x, g.bx, g.w, g.sx, g.sw);
      z.y = fit(z.y, g.by, g.h, g.sy, g.sh);
    },
    // the live photo button: on the picture's top right corner (below the top bar), not while zoomed
    placeLive() {
      const b = $('#vLive');
      if (b.hidden) return;
      const m = this.media, st = this.stage;
      const right = st.offsetLeft + m.offsetLeft + m.offsetWidth, top = st.offsetTop + m.offsetTop;
      b.style.left = `${Math.round(right - b.offsetWidth - 10)}px`;
      b.style.top = `${Math.round(Math.max(top + 10, $('.v-top', this.el).offsetHeight + 4))}px`;
      b.classList.toggle('zoomed', this.zoom.s !== 1);
    },
    applyZoom() {
      const z = this.zoom;
      if (z.s === 1) z.x = z.y = 0;
      else this.clampZoom();
      this.media.style.transform = z.s === 1 ? '' : `translate(${z.x}px, ${z.y}px) scale(${z.s})`;
      this.media.style.setProperty('--zs', z.s); // what keeps its size while zooming divides by it
      const v = this.videoEl();
      if (v) v.controls = z.s === 1;
      this.stage.style.cursor = z.s > 1 ? 'grab' : '';
      this.placeLive();
    },
    // scales by ns around the screen point (cx, cy) and moves that point to (tx, ty); pinches may dip below 1 and snap back
    zoomAt(cx, cy, ns, tx = cx, ty = cy, min = 1) {
      const z = this.zoom, g = this.geom();
      const px = (cx - g.bx - z.x) / z.s, py = (cy - g.by - z.y) / z.s;
      ns = clamp(ns, min, 8);
      if (ns === 1 && min === 1) { this.resetZoom(); return; }
      z.x = tx - g.bx - px * ns;
      z.y = ty - g.by - py * ns;
      z.s = ns;
      this.applyZoom();
    },

    async toggleFav() {
      if (!Account.need('user')) return;
      const it = this.it;
      it.f = !it.f;
      await post('/api/fav', { ids: [it.id], on: it.f });
      $('#vFav').classList.toggle('on', it.f);
      $('#vFav').innerHTML = icon('heart', it.f ? 'fill' : '');
      toast(it.f ? t('Zu Favoriten hinzugefügt') : t('Aus Favoriten entfernt'));
      updateCounts();
      scheduleRerender();
    },

    startSlides() {
      this.stopSlides();
      $('#vPlay use').setAttribute('href', '#i-pause');
      $('#vPlay').setAttribute('aria-pressed', true);
      if (this.showInfo) $('#vInfo').click();
      this.slideT = setInterval(() => {
        if (this.i >= this.list.length - 1) { this.stopSlides(); return; }
        this.media.style.transition = 'opacity .5s';
        this.media.style.opacity = 0;
        setTimeout(() => { this.step(1); this.media.style.opacity = 1; setTimeout(() => (this.media.style.transition = ''), 500); }, 450);
      }, 4500);
    },
    stopSlides() {
      clearInterval(this.slideT);
      this.slideT = 0;
      $('#vPlay use').setAttribute('href', '#i-play');
      $('#vPlay').setAttribute('aria-pressed', false);
    },
  };

  {
    const V = Viewer;
    $('#vClose').onclick = () => V.close();
    $('#vPrev').onclick = () => V.step(-1);
    $('#vNext').onclick = () => V.step(1);
    $('#vInfo').onclick = () => { V.showInfo = !V.showInfo; store.set('info', V.showInfo); V.renderInfo(); };
    $('#vFaces').onclick = () => { V.showFaces = !V.showFaces; V.drawFaces(); };
    $('#vFav').onclick = () => V.toggleFav();
    $('#vPlay').onclick = () => (V.slideT ? V.stopSlides() : V.startSlides());
    $('#vLoop').onclick = () => V.toggleLoop();
    $('#vShare').onclick = (e) => V.shareMenu(e.currentTarget);
    $('#vStrip').onclick = (e) => { const b = e.target.closest('[data-j]'); if (b) { V.i = +b.dataset.j; V.step(0); } };
    const live = $('#vLive');
    live.onpointerenter = () => V.playLive(false);
    live.onclick = () => V.playLive(false);

    // the picture fits the stage: its size follows the stage (details panel, sheet height, rotation)
    new ResizeObserver(() => {
      const r = V.stage.getBoundingClientRect();
      if (!r.width || !r.height) return;
      V.el.style.setProperty('--sw', `${Math.round(r.width)}px`);
      V.el.style.setProperty('--sh', `${Math.round(r.height)}px`);
      if (V.zoom.s !== 1) V.applyZoom();
      V.placeLive();
      V.placeStrip();
    }).observe(V.stage);
    new ResizeObserver(() => { V.placeLive(); V.placeStrip(); }).observe(V.media);
    V.sheetMode.addEventListener('change', () => { if (V.sheetMode.matches && V.showInfo) V.restoreSheet(); });
    addEventListener('resize', () => { if (V.sheetMode.matches && V.showInfo) V.setSheet(V.sheetH()); });

    // sheet grip: drag to any height; a short sheet or a quick flick down closes the details
    gripDrag($('#vGrip'), () => V.sheetH(), (h) => V.setSheet(h), (now, h, v) => {
      if (sheetGone(now, h, v)) {
        // closed: the next opening starts at the last kept height
        V.setSheet(h);
        V.showInfo = false;
        store.set('info', false);
        V.renderInfo();
        return;
      }
      store.set(`sheet-${devClass()}`, Math.round((now / innerHeight) * 1000) / 1000);
    });

    // idle: the mouse shows the controls. They stay while it is on the picture or on them, and
    // fade 2.6 s after it left (beside the picture, out of the window); on touch a tap toggles them.
    const onContent = (x, y) => {
      const r = V.media.getBoundingClientRect();
      return (x >= r.left && x <= r.right && y >= r.top && y <= r.bottom) || !!V.el.querySelector('.v-top:hover, .v-strip:hover, .v-nav:hover');
    };
    const fadeLater = () => {
      clearTimeout(V.idleT);
      V.idleT = setTimeout(() => V.el.classList.add('idle'), 2600);
    };
    V.el.addEventListener('focusin', (e) => {
      if (e.target.matches(':focus-visible')) {
        clearTimeout(V.idleT);
        V.el.classList.remove('idle');
      }
    });
    V.el.addEventListener('pointermove', (e) => {
      if (e.pointerType !== 'mouse') return;
      V.el.classList.remove('idle');
      if (V.it?.k === 2 && !e.buttons) {
        const r = $('#vStrip').getBoundingClientRect();
        V.revealStrip(e.clientX >= r.left && e.clientX < r.right && e.clientY >= r.top - 12);
      }
      if (onContent(e.clientX, e.clientY)) clearTimeout(V.idleT);
      else fadeLater();
    });
    V.el.addEventListener('pointerleave', (e) => {
      if (e.pointerType === 'mouse') { V.revealStrip(false); fadeLater(); }
    });
    V.el.addEventListener('pointerdown', (e) => {
      if (e.pointerType === 'mouse') return;
      clearTimeout(V.idleT);
      V.revealStrip(false);
      if (e.target.closest('video[controls]')) V.el.classList.remove('idle');
    });

    // wheel zoom
    V.stage.addEventListener('wheel', (e) => {
      if (V.it?.k !== 1 && V.it?.k !== 2) return;
      e.preventDefault();
      V.zoomAt(e.clientX, e.clientY, V.zoom.s * Math.exp(-e.deltaY * 0.0022));
    }, { passive: false });

    // pointer gestures: pan (zoomed), pinch, swipe (fitted), taps
    const pts = new Map();
    let start = null, pinch = null, moved = false, multi = false, held = false, menued = false, lastTap = null, tapT = 0, longT = 0, lastType = 'mouse';
    V.stage.addEventListener('dblclick', (e) => {
      if (lastType !== 'mouse' || e.target.closest('.v-approve-all')) return; // touch double taps are handled in end()
      if (V.it?.k !== 1 && !(V.it?.k === 2 && V.zoom.s > 1)) return; // a fitted video: the browser's own double click
      V.animateZoom();
      V.zoom.s > 1 ? V.resetZoom() : V.zoomAt(e.clientX, e.clientY, 2.5);
    });
    V.stage.addEventListener('pointerdown', (e) => {
      lastType = e.pointerType;
      if (e.target.closest('video[controls]') || e.target.closest('.v-face, .v-approve-all')) return; // their own clicks
      V.stage.setPointerCapture(e.pointerId);
      pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
      V.media.style.transition = '';
      if (pts.size === 1) {
        moved = multi = held = menued = false;
        start = { x: e.clientX, y: e.clientY, zx: V.zoom.x, zy: V.zoom.y };
        // a long press: the face menu while the face boxes are shown, else a Live Photo plays
        const x = e.clientX, y = e.clientY;
        if (e.button === 0) {
          longT = setTimeout(() => {
            if (V.faceMenu(x, y, lastType !== 'mouse')) held = menued = true;
            else if (V.it?.lv) { held = true; V.playLive(false); }
          }, 450);
        }
      } else if (pts.size === 2) {
        const [a, b] = [...pts.values()];
        multi = moved = true;
        clearTimeout(longT);
        clearTimeout(tapT);
        lastTap = null;
        if (V.zoom.s === 1) { V.media.style.transform = ''; V.media.style.opacity = ''; } // drop a started swipe
        pinch = V.it?.k === 1 || V.it?.k === 2 ? { d: Math.hypot(a.x - b.x, a.y - b.y) || 1, cx: (a.x + b.x) / 2, cy: (a.y + b.y) / 2 } : null;
      }
    });
    V.stage.addEventListener('pointermove', (e) => {
      if (!pts.has(e.pointerId)) return;
      pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
      if (pts.size >= 2) {
        if (!pinch) return;
        const [a, b] = [...pts.values()];
        const d = Math.hypot(a.x - b.x, a.y - b.y) || 1, cx = (a.x + b.x) / 2, cy = (a.y + b.y) / 2;
        // the point between the fingers stays between the fingers
        V.zoomAt(pinch.cx, pinch.cy, V.zoom.s * d / pinch.d, cx, cy, 0.8);
        pinch = { d, cx, cy };
        return;
      }
      if (!start || menued) return; // the menu is open: the finger lifting off must not swipe
      const dx = e.clientX - start.x, dy = e.clientY - start.y;
      if (!moved && Math.abs(dx) + Math.abs(dy) > 8) { moved = true; clearTimeout(longT); }
      if (!moved) return;
      if (V.zoom.s > 1) {
        V.zoom.x = start.zx + dx;
        V.zoom.y = start.zy + dy;
        V.applyZoom();
      } else if (!multi && V.zoom.s === 1) {
        // fitted picture: it is not panned, only previews the swipe (sideways: neighbours, down: close)
        const side = Math.abs(dx) >= Math.abs(dy);
        V.media.style.transform = side ? `translateX(${dx}px)` : `translateY(${Math.max(0, dy) * 0.6}px)`;
        V.media.style.opacity = side ? '' : String(1 - Math.min(0.6, Math.max(0, dy) / 600));
      }
    });
    const end = (e) => {
      if (!pts.delete(e.pointerId)) return;
      clearTimeout(longT);
      if (pts.size === 1) {
        // one finger of a pinch lifted: go on panning from where the other finger is
        const [p] = [...pts.values()];
        start = { x: p.x, y: p.y, zx: V.zoom.x, zy: V.zoom.y };
        pinch = null;
        return;
      }
      if (pts.size) return;
      pinch = null;
      if (V.zoom.s !== 1 && V.zoom.s < 1.1) V.resetZoom(true); // nearly fitted: snap back
      if (V.zoom.s === 1 && start && moved) {
        const dx = e.clientX - start.x, dy = e.clientY - start.y;
        const swipe = !multi && e.type !== 'pointercancel';
        if (swipe && dy > 120 && dy > Math.abs(dx)) { V.media.style.transform = ''; V.media.style.opacity = ''; V.close(); }
        else if (swipe && Math.abs(dx) > 70 && Math.abs(dx) > Math.abs(dy)) { V.media.style.transform = ''; V.media.style.opacity = ''; V.step(dx < 0 ? 1 : -1); }
        else { V.animateZoom(); V.media.style.transform = ''; V.media.style.opacity = ''; }
      }
      const zv = V.zoom.s > 1 && V.videoEl();
      if (zv && start && !moved && !multi && !held && e.type !== 'pointercancel' && e.pointerType === 'mouse') zv.paused ? zv.play().catch(() => {}) : zv.pause();
      if (start && !moved && !multi && !held && e.type !== 'pointercancel' && e.pointerType !== 'mouse') {
        // touch: one tap toggles the controls (a little later, so a double tap does not), two taps zoom
        const now = Date.now(), x = e.clientX, y = e.clientY;
        clearTimeout(tapT);
        if (lastTap && now - lastTap.t < 320 && Math.hypot(x - lastTap.x, y - lastTap.y) < 40) {
          lastTap = null;
          if (V.it?.k === 1 || zv) { V.animateZoom(); V.zoom.s > 1 ? V.resetZoom() : V.zoomAt(x, y, 2.5); }
        } else {
          lastTap = { t: now, x, y };
          tapT = setTimeout(() => {
            lastTap = null;
            if (zv) zv.paused ? zv.play().catch(() => {}) : zv.pause();
            else V.el.classList.toggle('idle');
          }, 280);
        }
      }
      start = null;
    };
    V.stage.addEventListener('pointerup', end);
    V.stage.addEventListener('pointercancel', end);
    // a right click opens the face menu; on touch the long press above does, the browser's menu stays away
    V.stage.addEventListener('contextmenu', (e) => {
      if (!V.showFaces || (V.it?.k !== 1 && V.it?.k !== 2) || !Account.can('user')) return;
      e.preventDefault();
      if (lastType === 'mouse') V.faceMenu(e.clientX, e.clientY);
    });

    // Videos keep their own controls (tap to play, seek bar). A sideways swipe on the
    // picture still goes to the neighbours and a swipe down closes, also while playing;
    // touches on the control bar at the bottom are left alone. Two fingers zoom like on a
    // photo; zoomed, the video loses its controls and the gestures above take over.
    let vs = null, vlong = 0, vpinch = null;
    const vpts = new Map();
    const vreset = (animate) => {
      if (animate) V.animateZoom();
      V.media.style.transform = '';
      V.media.style.opacity = '';
    };
    V.stage.addEventListener('pointerdown', (e) => {
      const v = e.target.closest('video[controls]');
      if (!v || e.pointerType === 'mouse') return;
      if (vpts.size === 1 && !vpinch) {
        // a second finger: a pinch, not a swipe
        clearTimeout(vlong);
        vpts.set(e.pointerId, { x: e.clientX, y: e.clientY });
        if (vs?.dir) vreset();
        vs = null;
        const [a, b] = [...vpts.values()];
        vpinch = { d: Math.hypot(a.x - b.x, a.y - b.y) || 1, cx: (a.x + b.x) / 2, cy: (a.y + b.y) / 2 };
        V.media.style.transition = '';
        return;
      }
      vs = null;
      vpinch = null;
      vpts.clear();
      clearTimeout(vlong);
      vpts.set(e.pointerId, { x: e.clientX, y: e.clientY });
      if (e.clientY > v.getBoundingClientRect().bottom - 72) return;
      vs = { id: e.pointerId, x: e.clientX, y: e.clientY, dir: '' };
      // a long press while the faces are shown: add one, like on a photo
      const x = e.clientX, y = e.clientY;
      vlong = setTimeout(() => { if (V.faceMenu(x, y, true)) { vs = null; v.pause(); } }, 450);
    });
    V.stage.addEventListener('pointermove', (e) => {
      if (vpts.has(e.pointerId)) vpts.set(e.pointerId, { x: e.clientX, y: e.clientY });
      if (vpinch && vpts.size === 2) {
        const [a, b] = [...vpts.values()];
        const d = Math.hypot(a.x - b.x, a.y - b.y) || 1, cx = (a.x + b.x) / 2, cy = (a.y + b.y) / 2;
        V.zoomAt(vpinch.cx, vpinch.cy, V.zoom.s * d / vpinch.d, cx, cy, 0.8);
        vpinch = { d, cx, cy };
        return;
      }
      if (vpinch && vpts.size === 1 && V.zoom.s > 1 && vpts.has(e.pointerId)) {
        // one finger of the pinch lifted: it moves the zoomed video
        const p = vpinch.pan;
        if (p) { V.zoom.x += e.clientX - p.x; V.zoom.y += e.clientY - p.y; V.applyZoom(); }
        vpinch.pan = { x: e.clientX, y: e.clientY };
        return;
      }
      if (!vs || e.pointerId !== vs.id) return;
      const dx = e.clientX - vs.x, dy = e.clientY - vs.y;
      if (Math.abs(dx) + Math.abs(dy) > 8) clearTimeout(vlong);
      if (!vs.dir && Math.abs(dx) > 12 && Math.abs(dx) > 1.5 * Math.abs(dy)) vs.dir = 'x';
      else if (!vs.dir && dy > 16 && dy > 1.5 * Math.abs(dx)) vs.dir = 'y';
      if (vs.dir === 'x') V.media.style.transform = `translateX(${dx}px)`;
      else if (vs.dir === 'y') {
        V.media.style.transform = `translateY(${Math.max(0, dy) * 0.6}px)`;
        V.media.style.opacity = String(1 - Math.min(0.6, Math.max(0, dy) / 600));
      }
    });
    const vend = (e) => {
      clearTimeout(vlong);
      if (vpts.delete(e.pointerId) && vpinch) {
        if (vpts.size) { vpinch.pan = null; return; }
        vpinch = null;
        if (V.zoom.s !== 1 && V.zoom.s < 1.1) V.resetZoom(true); // nearly fitted: snap back
        return;
      }
      if (!vs || e.pointerId !== vs.id) return;
      const g = vs;
      vs = null;
      if (!g.dir) return;
      const dx = e.clientX - g.x, dy = e.clientY - g.y;
      if (e.type === 'pointerup' && g.dir === 'x' && Math.abs(dx) > 70) { vreset(); V.step(dx < 0 ? 1 : -1); }
      else if (e.type === 'pointerup' && g.dir === 'y' && dy > 120) { vreset(); V.close(); }
      else vreset(true);
    };
    V.stage.addEventListener('pointerup', vend);
    V.stage.addEventListener('pointercancel', vend);
  }

  // printing: the picture alone in a hidden frame, as large as the page
  // allows, landscape pictures on landscape pages. The server sends a JPEG
  // turned like in the viewer (browsers print neither HEIC nor RAW).
  function printItem(it, d) {
    if (!it || it.k === 2) return;
    $('#printFrame')?.remove();
    toast(t('Druck wird vorbereitet …'));
    const f = document.createElement('iframe');
    f.id = 'printFrame';
    f.setAttribute('aria-hidden', 'true');
    f.tabIndex = -1;
    f.style.cssText = 'position:fixed;right:0;bottom:0;width:0;height:0;border:0';
    f.srcdoc = `<!doctype html><meta charset="utf-8"><title>${esc(d?.name || 'Schuhkarton')}</title>
<style>@page{margin:8mm}html,body{margin:0;height:100%;overflow:hidden}img{display:block;width:100%;height:100%;object-fit:contain}</style>
<img src="/print/${encodeURIComponent(it.id)}?v=${encodeURIComponent(it.v)}" alt="">`;
    f.onload = () => {
      const w = f.contentWindow, doc = f.contentDocument, img = doc?.querySelector('img');
      if (!img?.naturalWidth) { toast(t('Drucken fehlgeschlagen')); f.remove(); return; }
      if (img.naturalWidth > img.naturalHeight) doc.head.insertAdjacentHTML('beforeend', '<style>@page{size:landscape}</style>');
      w.addEventListener('afterprint', () => setTimeout(() => f.remove(), 100));
      w.focus();
      w.print();
    };
    document.body.appendChild(f);
  }

  // ---------------------------------------------------------------------------
  // keyboard
  // ---------------------------------------------------------------------------
  addEventListener('keydown', (e) => {
    const typing = isTyping(e.target);
    if (Viewer.open_) {
      if (typing || (e.key === ' ' && e.target.id === 'vSettings')) return;
      const V = Viewer;
      if (V.mark?.key(e)) { e.preventDefault(); return; }
      switch (e.key) {
        case 'Escape': $('#pop') ? $('#pop').remove() : V.close(); break;
        case 'ArrowRight': V.step(1); break;
        case 'ArrowLeft': V.step(-1); break;
        case 'i': case 'I': $('#vInfo').click(); break;
        case 'f': case 'F': V.toggleFav(); break;
        case 'g': case 'G': $('#vFaces').click(); break;
        case 'd': case 'D': location.href = `/o/${V.it.id}?dl=1`; break;
        case 'p': case 'P': if (V.it.k === 2) return; printItem(V.it, V.detail); break; // Ctrl+P too: the picture, not the page
        case ' ': e.preventDefault(); V.slideT ? V.stopSlides() : V.startSlides(); break;
        case '+': case '=': V.zoomAt(innerWidth / 2, innerHeight / 2, V.zoom.s * 1.4); break;
        case '-': V.zoomAt(innerWidth / 2, innerHeight / 2, V.zoom.s / 1.4); break;
        case '0': V.resetZoom(); break;
        case 'v': case 'V': FS.toggle(); break;
        case 'l': case 'L': if (V.it.k !== 2) return; V.toggleLoop(); break;
        default: return;
      }
      e.preventDefault();
      return;
    }
    if (typing) return;
    if (e.key === '/') { e.preventDefault(); $('#q').focus(); $('#q').select(); }
    if ((e.key === 'v' || e.key === 'V') && !e.ctrlKey && !e.metaKey && !e.altKey) FS.toggle();
    if (e.key === 'Escape' && $('#pop')) { $('#pop').remove(); return; } // a popup first, the selection stays
    if (e.key === 'Escape') { ViewMenu.close(); if (Filter.open_) Filter.close(); if (S.sel.size || S.selecting) endSelection(); $('#side').classList.remove('open'); }
  });

  // ---------------------------------------------------------------------------
  // search box with suggestions
  // ---------------------------------------------------------------------------
  function memoryLabel(o) {
    const ts = S.byId.get(o.cover)?.t;
    return `<span class="memory-label">${esc(o.label)}${ts ? `<small>${fmtDay(ts)}</small>` : ''}</span>`;
  }

  {
    const q = $('#q'), box = $('#suggest');
    let opts = [], on = -1;
    const TYPES = { ereignis: 'Erinnerung', ort: 'Ort', person: 'Person', kategorie: 'Kategorie', kamera: 'Kamera', jahr: 'Jahr', monat: 'Monat', wochentag: 'Wochentag', jahreszeit: 'Jahreszeit', tageszeit: 'Tageszeit', tag: 'Stichwort' };
    const SYNTAX = EN ? ['place:', 'person:', 'year:2019', 'month:june', 'type:video', 'type:selfie', 'text:', '-word'] : ['ort:', 'person:', 'jahr:2019', 'monat:juni', 'typ:video', 'typ:selfie', 'text:', '-wort'];
    const draw = () => {
      if (!q.value.trim()) {
        box.innerHTML = `<div class="hint">${t('Suche in Orten, Personen, Erinnerungen, Datum, Ordnern, Kamera und im {b}.', { b: `<b>${t('Text in Bildern')}</b>` })}<br>
          ${t('Filter')}: ${SYNTAX.map((x) => `<code>${x}</code>`).join(' ')}</div>`;
      } else {
        box.innerHTML = opts.map((o, i) => `<button data-i="${i}" class="${i === on ? 'on' : ''}"><span class="t">${esc(TYPES[o.type] ? t(TYPES[o.type]) : o.type)}</span>${o.event ? memoryLabel(o) : esc(o.label)}<span class="n">${o.count ? num(o.count) : ''}</span></button>`).join('')
          + `<button data-i="-1" class="${on === opts.length ? 'on' : ''}"><span class="t">${t('Suche')}</span>${t('„{q}“ überall', { q: esc(q.value) })}</button>`;
      }
      box.hidden = false;
    };
    const fetchS = debounce(async () => {
      const v = q.value.trim();
      if (!v) return;
      const results = await api(`/api/suggest?q=${encodeURIComponent(v)}&lang=${LANG}`, { quiet: true }).catch(() => []);
      if (q.value.trim() !== v || document.activeElement !== q) return;
      opts = results || [];
      on = -1;
      draw();
    }, 120);
    const go = (query) => {
      box.hidden = true;
      q.blur();
      if (query.trim()) location.hash = `#/suche/${encodeURIComponent(query.trim())}`;
    };
    const pick = (i) => {
      if (i < 0 || i >= opts.length) { go(q.value); return; }
      if (opts[i].event) {
        box.hidden = true;
        q.blur();
        location.hash = `#/ereignis/${encodeURIComponent(opts[i].event)}`;
        return;
      }
      const words = q.value.trim().split(/\s+/);
      words.pop();
      words.push(opts[i].query);
      q.value = words.join(' ');
      go(q.value);
    };
    const update = () => { opts = []; on = -1; draw(); fetchS(); };
    q.addEventListener('input', update);
    q.addEventListener('focus', update);
    q.addEventListener('blur', () => setTimeout(() => { if (document.activeElement !== q) box.hidden = true; }, 150));
    q.addEventListener('keydown', (e) => {
      if (e.key === 'ArrowDown') { on = Math.min(on + 1, opts.length); draw(); e.preventDefault(); }
      else if (e.key === 'ArrowUp') { on = Math.max(on - 1, -1); draw(); e.preventDefault(); }
      else if (e.key === 'Enter') { pick(on); e.preventDefault(); }
      else if (e.key === 'Escape') { box.hidden = true; q.blur(); }
    });
    box.addEventListener('mousedown', (e) => {
      const b = e.target.closest('[data-i]');
      if (b) { e.preventDefault(); pick(+b.dataset.i); }
    });
  }

  // ---------------------------------------------------------------------------
  // routing
  // ---------------------------------------------------------------------------
  let route = { view: 'fotos', arg: '' };
  // pages below a sidebar entry: that entry is marked (cleanup.js adds its pages)
  const NAV_PARENT = { ereignis: 'erinnerungen', ort: 'orte', person: 'personen', ausgeblendet: 'personen' };
  let cleanup = [];
  const extraGalleries = [];

  function parseHash() {
    const h = decodeURIComponent(location.hash.slice(1) || '/fotos');
    const [path, item] = h.split('|');
    const parts = path.replace(/^\/+/, '').split('/');
    return { view: parts[0] || 'fotos', arg: parts.slice(1).join('/'), item, path };
  }
  function routeBase() {
    const h = location.hash.slice(1) || '/fotos';
    return h.split(/\||%7C/i)[0]; // a shared link has the "|" encoded
  }
  function currentQuery() { return route.view === 'suche' ? route.arg : ''; }

  function onRoute() {
    const r = parseHash();
    // Closing a wizard's viewer removes only the item hash. Preserve the
    // updated review grid instead of replacing it with a loading screen.
    const same = r.view === route.view && r.arg === route.arg && (S.gallery || (!r.item && $('.quiz, .dp-cmp')));
    route = r;
    if (!r.item && Viewer.open_) Viewer.close(true);
    if (!same) render();
    // the viewer open while the page behind changes ("All photos", Back or Forward from there): it
    // takes that page's list; an entry that is not the viewer's own layer loses the photo on closing
    if (r.item && Viewer.open_ && (Viewer.toCtx === r.item || !same)) {
      Viewer.toPage = r.item;
      Viewer.followPage(r.item, !history.state?.layer);
    }
    if (r.item && !Viewer.open_) {
      const list = S.gallery?.items || S.items;
      const i = list.findIndex((it) => it.id === r.item);
      if (i >= 0) Viewer.open(list, i, false);
      else if (S.byId.has(r.item)) Viewer.open([S.byId.get(r.item)], 0, false);
      if (Viewer.open_ && history.state?.ctx) Viewer.inCtx = true; // an "All photos" entry, reloaded
      // the page's list not there yet (a search still asking): taken once it is
      if (Viewer.open_ && !(S.gallery?.el.isConnected && S.gallery.items.some((x) => x.id === r.item))) Viewer.toPage = r.item;
    }
  }
  addEventListener('hashchange', () => { Back.stamp(); onRoute(); });

  function teardown() {
    if (pageSel) pageSelection(null);
    for (const fn of cleanup) fn();
    cleanup = [];
    S.gallery?.destroy();
    S.gallery = null;
    for (const g of extraGalleries.splice(0)) g.destroy();
    Scrub.detach();
  }

  function render() {
    teardown();
    const v = route.view;
    for (const a of $$('[data-v]')) a.classList.toggle('on', a.dataset.v === v || NAV_PARENT[v] === a.dataset.v);
    $('#side').classList.remove('open');
    if (v !== 'suche') $('#q').value = '';
    const view = $('#view');
    view.innerHTML = '';
    scrollTo({ top: 0 });
    const fn = VIEWS[v] || VIEWS.fotos;
    fn(view, route.arg);
  }
  function rerender() {
    const y = scrollY;
    render();
    scrollTo({ top: y });
  }
  // the items of the page's galleries taken anew from S.items: what is gone leaves, what changed
  // shows as it is now, the place on the page stays. New items come with the next page drawn.
  // false when the page has no gallery to do so (then it is drawn anew)
  // whether the page shown is made by galleryView (an empty one too)
  const galleryPage = () => !!$('#view [data-g]');
  function refreshGallery() {
    const g = S.gallery;
    if (!g || !g.el.isConnected) return false;
    // a page with more galleries (memories, the list beside the map) keeps no single place: drawn anew
    const same = (x) => x.items.every((it) => S.byId.get(it.id) === it);
    if (extraGalleries.some((x) => x.el.isConnected && !same(x))) return false;
    // a page that knows its items takes them anew (new ones come in); else the items on it are kept
    const src = g.opts.fresh ? g.opts.fresh() : g.opts.source?.().map((it) => S.byId.get(it.id)).filter(Boolean);
    const list = g.opts.fresh ? (g.opts.kinds ? byKind(src) : src) : g.items.map((it) => S.byId.get(it.id)).filter(Boolean);
    if (!list.length) return false; // the empty page is drawn anew
    // the page's own list too: a kind switched on later must not bring gone items back
    if (src) g.opts.setSource?.(src);
    const changed = list.length !== g.items.length || list.some((it, i) => it !== g.items[i]);
    if (changed) {
      const a = g.anchor();
      g.setItems(list);
      g.keepAt(a);
    }
    return true;
  }
  const scheduleRerender = debounce(() => { if (!Viewer.open_) rerender(); }, 400);

  // ---------------------------------------------------------------------------
  // filters: clickable for everyone, typed syntax for power users
  // ---------------------------------------------------------------------------
  // filter keys are kept in German inside; queries use the syntax of the page language
  const FKEYS = { person: 'Person', ort: 'Ort', jahr: 'Jahr', monat: 'Monat', jahreszeit: 'Jahreszeit', wochentag: 'Wochentag', tag: 'Tag',
    tageszeit: 'Tageszeit', typ: 'Art', kamera: 'Kamera', kategorie: 'Kategorie', album: 'Ordner', text: 'Text im Bild', datum: 'Datum', datei: 'Datei',
    importiert: 'Importiert' };
  const KEY_ALIAS = { wer: 'person', who: 'person', ordner: 'album', folder: 'album', place: 'ort', year: 'jahr', month: 'monat', season: 'jahreszeit',
    weekday: 'wochentag', day: 'tag', time: 'tageszeit', zeit: 'tageszeit', type: 'typ', kind: 'typ', camera: 'kamera', category: 'kategorie', date: 'datum', file: 'datei',
    import: 'importiert', imported: 'importiert', added: 'importiert', hinzugefügt: 'importiert', hinzugefugt: 'importiert' };
  const KEY_EN = { ort: 'place', jahr: 'year', monat: 'month', jahreszeit: 'season', wochentag: 'weekday', tag: 'day', tageszeit: 'time', typ: 'type',
    kamera: 'camera', kategorie: 'category', album: 'folder', datum: 'date', datei: 'file', importiert: 'imported' };
  const KIND_LABEL = { foto: 'Fotos', video: 'Videos', live: 'Live Photos', selfie: 'Selfies', screenshot: 'Screenshots', panorama: 'Panoramen', text: 'Mit Text im Bild', notiz: 'Mit Notiz', gps: 'Mit Ortsangabe', favorit: 'Favoriten' };
  // words of the date and kind filters: German (canonical) → English
  const WORD_EN = {
    ...Object.fromEntries(MONTHS_DE.map((m, i) => [m.toLowerCase(), ['january', 'february', 'march', 'april', 'may', 'june', 'july', 'august', 'september', 'october', 'november', 'december'][i]])),
    ...Object.fromEntries(DAYS_DE.map((d, i) => [d.toLowerCase(), ['sunday', 'monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday'][i]])),
    frühling: 'spring', sommer: 'summer', herbst: 'autumn', winter: 'winter', wochenende: 'weekend', werktag: 'workday',
    morgens: 'morning', mittags: 'noon', nachmittags: 'afternoon', abends: 'evening', nachts: 'night',
    foto: 'photo', video: 'video', live: 'live', selfie: 'selfie', screenshot: 'screenshot', panorama: 'panorama', text: 'text', notiz: 'note', gps: 'gps', favorit: 'favorite',
    heute: 'today', gestern: 'yesterday', woche: 'week', letzter: 'latest',
  };
  const WORD_DE = Object.fromEntries(Object.entries(WORD_EN).map(([de, en]) => [en, de]));
  Object.assign(WORD_DE, { fall: 'herbst', weekday: 'werktag', midday: 'mittags', photos: 'foto', favourite: 'favorit', favorites: 'favorit', fruhling: 'frühling', marz: 'märz' });
  const WORD_KEYS = new Set(['monat', 'jahreszeit', 'wochentag', 'tag', 'tageszeit', 'typ', 'importiert']);
  const WORD_LABEL = { frühling: 'Frühling', sommer: 'Sommer', herbst: 'Herbst', winter: 'Winter', wochenende: 'Wochenende', werktag: 'Werktag',
    morgens: 'Morgens', mittags: 'Mittags', nachmittags: 'Nachmittags', abends: 'Abends', nachts: 'Nachts' };
  // values of importiert: besides days (2026-12-06); monat there is the last 30 days ('month')
  const ADDED_LABEL = { heute: 'Heute', gestern: 'Gestern', woche: 'Letzte 7 Tage', monat: 'Letzte 30 Tage', letzter: 'Letzter Import' };
  const addedCanon = (l) => ({ month: 'monat', '30days': 'monat', '30tage': 'monat', '7days': 'woche', '7tage': 'woche', last: 'letzter', letzte: 'letzter', neueste: 'letzter' })[l] || WORD_DE[l] || l;
  // a day of importiert: 2026-12-06 → 6. Dez. 2026 / 6 Dec 2026
  const addedDay = (v) => {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v);
    return m ? new Date(+m[1], m[2] - 1, +m[3]).toLocaleDateString(window.skLocale, { day: 'numeric', month: 'short', year: 'numeric' }) : v;
  };
  const addedLabel = (cv, val) => (ADDED_LABEL[cv] ? t(ADDED_LABEL[cv]) : addedDay(val));
  const cap = (s) => s.charAt(0).toUpperCase() + s.slice(1);
  // canonical (German, lower case) value of a filter word: "June" → "juni"
  const canonVal = (key, v) => { const l = v.toLowerCase(); if (key === 'importiert') return addedCanon(l); return WORD_KEYS.has(key) ? WORD_DE[l] || l : l; };
  const wordLabel = (cv) => {
    const mi = MONTHS_DE.findIndex((m) => m.toLowerCase() === cv);
    if (mi >= 0) return MONTHS[mi];
    const di = DAYS_DE.findIndex((d) => d.toLowerCase() === cv);
    if (di >= 0) return DAYS[di];
    return WORD_LABEL[cv] ? t(WORD_LABEL[cv]) : cap(cv);
  };

  function tokenizeQ(q) {
    const out = [];
    let cur = '', inQ = false;
    for (const ch of q) {
      if (ch === '"') inQ = !inQ;
      else if (/\s/.test(ch) && !inQ) { if (cur) { out.push(cur); cur = ''; } }
      else cur += ch;
    }
    if (cur) out.push(cur);
    return out;
  }
  function parseQ(q) {
    const filters = [], words = [];
    for (let tok of tokenizeQ(q || '')) {
      let neg = false;
      if (tok.startsWith('-') && tok.length > 1) { neg = true; tok = tok.slice(1); }
      const i = tok.indexOf(':');
      const raw = i > 0 ? tok.slice(0, i).toLowerCase() : '';
      const key = FKEYS[raw] ? raw : KEY_ALIAS[raw] || '';
      const val = tok.slice(i + 1);
      if (key && val) filters.push({ key, val, cv: canonVal(key, val), neg });
      else words.push((neg ? '-' : '') + tok);
    }
    return { filters, words };
  }
  const quote = (v) => (/\s/.test(v) ? `"${v}"` : v);
  // a filter in the syntax of the page language: {key: 'monat', cv: 'juni'} → month:june
  function filterQ(f) {
    const key = EN ? KEY_EN[f.key] || f.key : f.key;
    const known = WORD_KEYS.has(f.key) && (f.key === 'importiert' ? ADDED_LABEL[f.cv] : WORD_EN[f.cv]);
    const en = f.key === 'importiert' && f.cv === 'monat' ? 'month' : WORD_EN[f.cv];
    const val = known ? (EN ? en : f.cv) : f.val;
    return `${f.neg ? '-' : ''}${key}:${quote(val)}`;
  }
  function buildQ({ filters, words }) {
    return [...words, ...filters.map(filterQ)].join(' ').trim();
  }
  function filterLabel(f) {
    if (f.key === 'importiert') return `${t('Importiert')}: ${addedLabel(f.cv, f.val)}`;
    if (f.key === 'typ') return KIND_LABEL[f.cv] ? t(KIND_LABEL[f.cv]) : cap(f.val);
    if (f.key === 'person') return f.val;
    if (['ort', 'kamera', 'kategorie'].includes(f.key)) return f.val;
    if (WORD_KEYS.has(f.key)) return wordLabel(f.cv);
    return `${t(FKEYS[f.key])}: ${f.val}`;
  }
  function runQuery(q) {
    const target = q ? `#/suche/${encodeURIComponent(q)}` : '#/fotos';
    // the filter panel open: no entry of its own, back closes the panel and keeps the filters
    if (route.view === 'suche' || Filter.open_) history.replaceState(null, '', target), onRoute();
    else location.hash = target;
  }

  const Filter = {
    el: $('#fpanel'), facets: null, open_: false, n: null, queries: {}, expanded: new Set(),
    async open() {
      this.open_ = true;
      this.el.hidden = false;
      // a phone: a bottom sheet with a grip (any height, flick down: closed)
      $('.sheet-grip', this.el)?.remove();
      this.el.style.height = '';
      sheetGrip(this.el, { key: 'filter', onClose: () => this.close(), min: 160 });
      if (!$('.fp-body', this.el)) this.el.insertAdjacentHTML('beforeend', '<div class="fp-body"></div>');
      this.mark(true);
      this.place();
      // Local sort choices are available immediately, even on a cold index.
      this.draw();
      const pending = [];
      if (!this.facets) pending.push(api(`/api/facets?lang=${LANG}`, { quiet: true }).then((f) => { this.facets = f; }));
      if (!('people' in S.peopleInfo)) pending.push(loadPeople());
      if (pending.length) {
        await Promise.allSettled(pending);
        const active = this.el.contains(document.activeElement) && document.activeElement;
        this.draw();
        if (active?.dataset?.ps) {
          const field = $(`[data-ps="${active.dataset.ps}"]`, this.el);
          field?.focus({ preventScroll: true });
          field?.setSelectionRange(active.selectionStart, active.selectionEnd);
        }
      }
    },
    close() { this.open_ = false; this.observer?.disconnect(); this.el.hidden = true; this.mark(false); },
    // the filter button folds the panel up again while it is open
    mark(on) {
      $('#search').classList.toggle('fopen', on);
      const b = $('#filterBtn');
      b.classList.toggle('open', on);
      b.innerHTML = on && !phoneMQ.matches ? icon('down', 'flip') : icon('sliders');
      b.title = on ? t('Filter schließen') : t('Filter');
    },
    // the lower part of the search field, one box with it (a phone: a sheet from the bottom,
    // placed by the style sheet, its height from the grip)
    place() {
      if (!this.open_) return;
      const f = $('#search .field').getBoundingClientRect(), s = this.el.style;
      if (phoneMQ.matches) {
        Object.assign(s, { left: '', width: '', top: '' });
        if (!s.height) s.maxHeight = '';
        return;
      }
      Object.assign(s, { left: `${Math.round(f.left)}px`, width: `${Math.round(f.width)}px`, top: `${Math.round(f.bottom - 1)}px`, height: '' });
      s.maxHeight = `${Math.round(innerHeight - parseFloat(s.top) - 16)}px`;
    },
    count(n) { this.n = n; const c = $('.count', this.el); if (c) c.textContent = pl(n, '{n} Treffer', '{n} Treffer'); },
    current() { return route.view === 'suche' ? parseQ(route.arg) : { filters: [], words: [] }; },
    has(p, key, val) { return p.filters.some((f) => f.key === key && f.cv === val.toLowerCase() && !f.neg); },
    toggle(key, val) {
      const p = this.current();
      const i = p.filters.findIndex((f) => f.key === key && f.cv === val.toLowerCase());
      if (i >= 0) p.filters.splice(i, 1);
      else p.filters.push({ key, val, cv: val.toLowerCase(), neg: false });
      runQuery(buildQ(p));
      setTimeout(() => this.draw(), 0);
    },
    sections() {
      const f = this.facets || {};
      const named = S.people.filter((p) => p.name);
      const word = (key, cv) => ({ key, val: cv, label: wordLabel(cv) });
      const weekOrder = [1, 2, 3, 4, 5, 6, 0].map((i) => DAYS_DE[i].toLowerCase());
      return [
        named.length && { title: t('Personen'), search: 'person', items: named.map((p) => ({ key: 'person', val: p.name, label: p.name, img: faceURL(p.cover.item, p.cover.idx), n: p.count })) },
        f.places?.length && { title: t('Orte'), search: 'place', items: f.places.map((x) => ({ key: 'ort', val: x.label, label: x.label, n: x.count })) },
        f.years?.length && { title: t('Jahr'), items: f.years.map((x) => ({ key: 'jahr', val: x.label, label: x.label, n: x.count })) },
        { title: t('Monat'), items: MONTHS_DE.map((m) => word('monat', m.toLowerCase())) },
        { title: t('Jahreszeit'), items: ['frühling', 'sommer', 'herbst', 'winter'].map((x) => word('jahreszeit', x)) },
        { title: t('Wochentag'), items: [...weekOrder.map((d) => word('wochentag', d)), word('tag', 'wochenende'), word('tag', 'werktag')] },
        { title: t('Tageszeit'), items: ['morgens', 'mittags', 'nachmittags', 'abends', 'nachts'].map((x) => word('tageszeit', x)) },
        { title: t('Art'), items: Object.entries(KIND_LABEL).map(([v, l]) => ({ key: 'typ', val: v, label: t(l) })) },
        f.cameras?.length && { title: t('Kamera'), items: f.cameras.map((x) => ({ key: 'kamera', val: x.label, label: x.label, n: x.count })) },
        f.categories?.length && { title: t('Kategorie'), items: f.categories.map((x) => ({ key: 'kategorie', val: x.label, label: x.label, n: x.count })) },
        f.imports?.length && { title: t('Importiert'), items: [
          ...['heute', 'gestern', 'woche', 'monat', 'letzter'].map((v) => ({ key: 'importiert', val: v, label: addedLabel(v, v) })),
          ...f.imports.map((x) => ({ key: 'importiert', val: x.label, label: addedDay(x.label), n: x.count })),
        ] },
      ].filter(Boolean);
    },
    draw() {
      if (!this.open_) return;
      const p = this.current();
      const sections = this.sections();
      const chip = (it) => `<button class="chip ${this.has(p, it.key, it.val) ? 'on' : ''}" data-k="${esc(it.key)}" data-v="${esc(it.val)}"
        ${it.n ? `title="${num(it.n)}"` : ''}>${it.img ? `<img src="${it.img}" loading="lazy" alt="">` : ''}${esc(it.label)}</button>`;
      const cards = $('[data-card-kind]'), kind = cards?.dataset.cardKind;
      const search = route.view === 'suche';
      const sorts = search ? [['rel', 'Relevanz'], ['date', 'Datum']] : CARD_SORTS[kind];
      const sortKey = search ? 'searchSort' : `sort-${kind}`;
      const sort = sorts && store.get(sortKey, sorts[0][0]);
      // no title and no close button: the filter button (a phone: the grip) closes it; a line
      // with the hits and "reset" only while filters are on
      $('.fp-body', this.el).innerHTML = `${p.filters.length ? `<div class="fp-bar"><span class="count">${this.n !== null && route.view === 'suche' ? pl(this.n, '{n} Treffer', '{n} Treffer') : ''}</span>
        <button class="btn ghost" data-reset>${t('Zurücksetzen')}</button></div>` : ''}
        ${sorts ? `<h4>${t('Sortieren')}</h4><div class="chips">${sorts.map(([k, l]) =>
          `<button class="chip ${k === sort ? 'on' : ''}" aria-pressed="${k === sort}" data-order="${k}">${t(l)}</button>`).join('')}</div>` : ''}
        ${sections.map((sec) => {
          if (!sec.search) return `<h4>${sec.title}</h4><div class="chips">${sec.items.slice(0, 200).map(chip).join('')}</div>`;
          const label = t(sec.search === 'person' ? 'Person suchen …' : 'Ort suchen …');
          return `<h4>${sec.title}</h4><input type="search" class="filt" data-ps="${sec.search}" placeholder="${label}" aria-label="${label}" value="${esc(this.queries[sec.search] || '')}">
            <div class="chips limited"></div><button type="button" class="facet-more" hidden></button>`;
        }).join('')}
        <p class="hint">${t('Mehrere Werte einer Art bedeuten „oder“, verschiedene Arten „und“. Tippen geht auch:')}
          ${(EN ? ['summer 2019 dresden', 'place:Dresden', 'person:Anna', 'day:weekend', 'type:video', '-type:screenshot'] : ['sommer 2019 lübbecke', 'ort:Dresden', 'person:Anna', 'tag:wochenende', 'typ:video', '-typ:screenshot']).map((x) => `<code>${x}</code>`).join(', ')}.</p>`;
      for (const b of $$('[data-k]', this.el)) b.onclick = () => this.toggle(b.dataset.k, b.dataset.v);
      $('[data-reset]', this.el)?.addEventListener('click', () => { const q = this.current(); q.filters = []; runQuery(buildQ(q)); setTimeout(() => this.draw(), 0); });
      for (const b of $$('[data-order]', this.el)) b.onclick = () => {
        store.set(sortKey, b.dataset.order);
        if (search) rerender();
        else cards.dispatchEvent(new Event('sortchange'));
        this.close();
      };
      this.observer?.disconnect();
      this.observer = new ResizeObserver((entries) => entries.forEach(({ target }) => target.measureRows()));
      for (const input of $$('[data-ps]', this.el)) {
        const key = input.dataset.ps, list = input.nextElementSibling, more = list.nextElementSibling;
        const { items } = sections.find((s) => s.search === key);
        list.measureRows = () => {
          more.hidden = list.scrollHeight <= 222;
          const cutoff = (list.firstElementChild?.offsetTop || 0) + 222;
          const visible = [...list.children].map((b) => b.offsetTop < cutoff);
          [...list.children].forEach((b, i) => { b.inert = !visible[i] && list.classList.contains('limited'); });
        };
        const expand = () => {
          const all = this.expanded.has(key);
          list.classList.toggle('limited', !all);
          more.innerHTML = `${icon('down')}${esc(t(all ? 'Weniger anzeigen' : 'Mehr anzeigen'))}`;
          more.setAttribute('aria-expanded', all);
        };
        const update = () => {
          const q = input.value.trim().toLowerCase();
          list.innerHTML = items.filter((x) => x.label.toLowerCase().includes(q)).map(chip).join('');
          for (const b of $$('[data-k]', list)) b.onclick = () => this.toggle(b.dataset.k, b.dataset.v);
          expand();
          list.measureRows();
        };
        more.onclick = () => { if (!this.expanded.delete(key)) this.expanded.add(key); expand(); list.measureRows(); };
        input.oninput = () => { this.queries[key] = input.value; this.expanded.delete(key); update(); };
        this.observer.observe(list);
        update();
      }
    },
  };
  $('#filterBtn').onclick = (e) => { e.preventDefault(); e.stopPropagation(); Filter.open_ ? Filter.close() : Filter.open(); };
  addEventListener('resize', () => Filter.place());
  document.addEventListener('pointerdown', (e) => {
    if (Filter.open_ && !e.target.closest('#fpanel') && !e.target.closest('#filterBtn') && !e.target.closest('[data-addf]')) Filter.close();
  });

  // shared toolbar for gallery views
  function galleryTools(opts = {}) {
    const lay = (k, title) => `<button data-lay="${k}" class="${S.layout === k ? 'on' : ''}" title="${t(title)}">${icon(k)}</button>`;
    return `
      ${opts.kinds ? `<div class="kindset" data-kinds role="group" aria-label="${t('Anzeigen')}">${[['photo', 'Fotos', 'photos'], ['video', 'Videos', 'video'], ['doc', 'Dokumente', 'file']].map(([k, l, ic]) =>
        `<button data-kind="${k}" class="${S.kinds.has(k) ? 'on' : ''}" aria-pressed="${S.kinds.has(k)}" title="${t('{x} zeigen oder ausblenden', { x: t(l) })}">${icon(ic)}<span>${t(l)}</span></button>`).join('')}</div>` : ''}
      ${opts.group !== false ? `<select class="sel" data-group title="${t('Gruppieren')}">
        ${[['year', 'Jahre'], ['month', 'Monate'], ['day', 'Tage']].map(([k, l]) => `<option value="${k}" ${S.group === k ? 'selected' : ''}>${t(l)}</option>`).join('')}</select>` : ''}
      <div class="seg lay-seg">${lay('rows', 'Reihen')}${lay('grid', 'Raster')}${lay('masonry', 'Mosaik')}</div>
      <label class="zoom" title="${t('Größe')}">${icon('photos')}<input type="range" min="70" max="420" step="10" value="${S.size}" data-size></label>
      <button class="btn icon ${S.animate ? 'on' : ''}" data-anim title="${t('Videos und Live Photos animiert zeigen')}">${icon('play')}</button>
      <button class="btn view-btn" data-vmenu title="${t('Ansicht')}" aria-haspopup="dialog">${icon(S.layout)}${icon('down')}</button>`;
  }
  // one change of layout, grouping, size or animation, mirrored in the toolbar and the view menu
  function setView(g, what, v) {
    if (what === 'layout') { S.layout = v; store.set('layout', v); }
    else if (what === 'group') { S.group = v; store.set('group', v); g.opts.group = v; }
    else if (what === 'size') { S.size = v; saveSize(); }
    else if (what === 'animate') { S.animate = v; store.set('animate', v); }
    for (const b of $$('[data-lay]')) b.classList.toggle('on', b.dataset.lay === S.layout);
    for (const b of $$('[data-grp]')) b.classList.toggle('on', b.dataset.grp === S.group);
    for (const s of $$('[data-group]')) s.value = S.group;
    for (const r of $$('[data-size]')) if (r.value !== String(S.size)) r.value = S.size;
    for (const b of $$('[data-anim]')) b.classList.toggle('on', S.animate);
    for (const b of $$('[data-vmenu]')) b.innerHTML = icon(S.layout) + icon('down');
    // Every gallery of the page. A gallery with a scrubber renews it in onLayout.
    g?.relayout();
    for (const x of extraGalleries) if (x !== g) x.relayout();
  }
  function bindTools(root, g, onKind) {
    for (const b of $$('[data-lay]', root)) b.onclick = () => setView(g, 'layout', b.dataset.lay);
    for (const b of $$('[data-grp]', root)) b.onclick = () => setView(g, 'group', b.dataset.grp);
    for (const r of $$('[data-size]', root)) r.oninput = () => setView(g, 'size', +r.value);
    const gr = $('[data-group]', root);
    if (gr) gr.onchange = () => setView(g, 'group', gr.value);
    for (const b of $$('[data-anim]', root)) b.onclick = () => setView(g, 'animate', !S.animate);
    for (const b of $$('[data-kind]', root)) b.onclick = () => {
      const k = b.dataset.kind;
      if (S.kinds.has(k)) {
        if (S.kinds.size === 1) { toast(t('Mindestens eine Art bleibt sichtbar')); return; }
        S.kinds.delete(k);
      } else S.kinds.add(k);
      store.set('kinds', [...S.kinds]);
      for (const x of $$('[data-kind]', root)) { const on = S.kinds.has(x.dataset.kind); x.classList.toggle('on', on); x.setAttribute('aria-pressed', on); }
      updateCounts();
      onKind?.();
    };
    const vm = $('[data-vmenu]', root);
    if (vm) vm.onclick = (e) => { e.stopPropagation(); ViewMenu.el ? ViewMenu.close() : ViewMenu.open(g, !!gr); };
  }
  // phones: layout, grouping, size and animation in one sheet instead of a toolbar wider than the screen
  const ViewMenu = {
    el: null,
    open(g, group) {
      this.close();
      const lay = (k, l) => `<button data-lay="${k}" class="${S.layout === k ? 'on' : ''}">${icon(k)}<span>${t(l)}</span></button>`;
      const m = document.createElement('div');
      m.className = 'vmenu';
      m.setAttribute('role', 'dialog');
      m.innerHTML = `<header><b>${t('Ansicht')}</b><button class="btn vslides" data-slides title="${t('Diashow starten')}">${icon('slides')}<span>${t('Diashow')}</span></button><button class="btn ghost icon" data-close title="${t('Schließen')}">${icon('x')}</button></header>
        <h4>${t('Anordnung')}</h4><div class="seg wide">${lay('rows', 'Reihen')}${lay('grid', 'Raster')}${lay('masonry', 'Mosaik')}</div>
        ${group ? `<h4>${t('Gruppieren nach')}</h4><div class="seg wide">${[['year', 'Jahren'], ['month', 'Monaten'], ['day', 'Tagen']].map(([k, l]) => `<button data-grp="${k}" class="${S.group === k ? 'on' : ''}">${t(l)}</button>`).join('')}</div>` : ''}
        <h4>${t('Größe')}</h4><input type="range" min="70" max="420" step="10" value="${S.size}" data-size aria-label="${t('Größe')}">
        <button class="btn vrow ${S.animate ? 'on' : ''}" data-anim>${icon('play')}<span>${t('Videos und Live Photos animiert zeigen')}</span></button>`;
      document.body.appendChild(m);
      this.el = m;
      layer(m, () => this.close());
      sheetGrip(m, { key: 'view', onClose: () => this.close() });
      bindTools(m, g);
      $('[data-close]', m).onclick = () => this.close();
      $('[data-slides]', m).onclick = () => { this.close(); slideshow(g); };
      this.off = (e) => { if (!m.contains(e.target) && !e.target.closest('[data-vmenu]')) this.close(); };
      document.addEventListener('pointerdown', this.off, true);
      cleanup.push(() => this.close());
    },
    close() {
      if (!this.el) return;
      this.el.remove();
      this.el = null;
      document.removeEventListener('pointerdown', this.off, true);
    },
  };
  const byKind = (items) => items.filter(shown);

  // ---------------------------------------------------------------------------
  // back and forward: the viewer, every dialog, menu and popup, the filter panel, the side
  // menu on a phone and the selection are entries in the browser history. Back (the button,
  // the back gesture on a phone) closes the topmost; closing one on the page goes back past
  // its entry, so the next back goes where the user expects. Each entry knows its place (n),
  // a layer's entry its layer (layer). The entry of a layer closed while it was not on top
  // (or before a reload) is passed over.
  // ---------------------------------------------------------------------------
  const Back = (() => {
    const H = history, push0 = H.pushState.bind(H), replace0 = H.replaceState.bind(H);
    let n = H.state?.n ?? 0;
    if (H.state?.n == null) replace0({ ...H.state, n }, '');
    let url = location.href, seq = Date.now(), moving = false, movingT = 0, carry = false;
    let stack = []; // open layers, lowest first: { key, id, n, close, url (the viewer: it has an address) }
    // every entry gets its place, also the ones the page adds or replaces itself
    H.pushState = (st, title, u) => { push0({ ...st, n: ++n }, title, u); url = location.href; };
    H.replaceState = (st, title, u) => { replace0({ ...st, n, layer: H.state?.layer, lv: H.state?.lv, ctx: st?.ctx ?? H.state?.ctx }, title, u); url = location.href; };
    const fixed = [
      { key: 'viewer', url: true, open: () => Viewer.open_, close: () => Viewer.close(true) },
      { key: 'side', open: () => $('#side').classList.contains('open'), close: () => $('#side').classList.remove('open') },
      { key: 'filter', open: () => Filter.open_, close: () => Filter.close() },
      { key: 'sel', open: () => S.selecting || S.sel.size > 0, close: () => endSelection() },
    ];
    const go = (d) => {
      moving = true;
      clearTimeout(movingT);
      movingT = setTimeout(() => { moving = false; check(); }, 1500); // the browser never answered
      H.go(d);
    };
    // a new entry the page made with a link or location.hash: the next place
    const stamp = () => {
      if (H.state?.n != null) return;
      replace0({ ...H.state, n: ++n }, '');
      url = location.href;
    };
    function check() {
      if (moving) return; // once the browser went back
      const now = new Map();
      for (const f of fixed) if (f.open()) now.set(f.key, f);
      for (const el of $$('[data-layer]')) now.set(el, { key: el, close: () => el.skClose() });
      // closed on the page: the ones on top go back past their entries in one step
      let k = stack.length;
      while (k && !now.has(stack[k - 1].key)) k--;
      const top = stack[stack.length - 1], run = stack.slice(k);
      stack = stack.filter((l) => now.has(l.key));
      if (run.length && H.state?.layer === top.id) { // not when the page went somewhere else meanwhile
        const to = run[0].n - 1;
        if (to >= 0 && to < n) {
          carry = !run.some((l) => l.url); // a dialog keeps the address (filters changed while it was open)
          go(to - n);
          return;
        }
        // the viewer opened by a link: there is nothing before it here
        replace0({ n }, '', `#${routeBase()}`);
        url = location.href;
      }
      for (const [key, d] of now) {
        if (stack.some((l) => l.key === key)) continue;
        if (d.url && H.state?.ctx) continue; // "All photos": an entry of the page, closing the viewer stays on it
        const id = ++seq;
        if (d.url) replace0({ ...H.state, n, layer: id, lv: 1 }, ''); // the viewer has its entry already (its address)
        else push0({ n: ++n, layer: id }, '');
        stack.push({ key, id, n, close: d.close, url: !!d.url });
      }
    }
    new MutationObserver(check).observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['hidden', 'class'] });
    addEventListener('popstate', () => {
      const st = H.state;
      if (st?.n == null) { stamp(); check(); return; } // a link
      const was = n, to = st.n;
      n = to;
      const closing = stack.filter((l) => l.n > to).reverse();
      stack = stack.filter((l) => l.n <= to);
      if ((carry || (closing.length && !closing.some((l) => l.url))) && url !== location.href) replace0(st, '', url);
      carry = false;
      moving = false;
      clearTimeout(movingT);
      for (const l of closing) l.close();
      url = location.href;
      // the entry of a layer that is not open any more: passed over (the viewer opens again by its address)
      if (st.layer && !st.lv && !stack.some((l) => l.id === st.layer) && to !== was) {
        if (to < was) go(-1);
        else H.go(1); // at the end nothing happens: it stays here
        return;
      }
      check();
    });
    return { stamp, check };
  })();

  // the photos of a gallery (the page's, else everything) as a slideshow, full screen
  function slideshow(g) {
    const list = (g?.items || S.gallery?.items || S.items).filter((it) => it.k === 1);
    if (!list.length) { toast(t('Keine Fotos gefunden.')); return; }
    if (FS.ok && !FS.on) { FS.enter(); FS.auto = true; }
    Viewer.open(list, 0);
    Viewer.startSlides();
  }

  // fresh, when given, returns the page's items anew from S.items: background work that adds
  // items to the page (a photo filed as document) then shows them without drawing the page anew
  function galleryView(view, { title, sub = '', items, fresh = null, group = S.group, kinds = false, before = '', snips = null, autoplay = false, scrub = true, emptyText = t('Keine Fotos gefunden.'), tools = {} }) {
    // sub may be a function of the shown items, so it follows the kind switches
    const subOf = (list) => (typeof sub === 'function' ? sub(list) : sub);
    view.innerHTML = `<div class="head"><div><h1>${title}</h1><div class="sub">${subOf(kinds ? byKind(items) : items)}</div></div><div class="tools">${galleryTools({ kinds, ...tools })}</div></div>${before}<div data-g></div>`;
    const host = $('[data-g]', view);
    let src = items; // the page's items before the kind switches; refreshGallery takes them anew
    const make = () => {
      const list = kinds ? byKind(src) : src;
      if (typeof sub === 'function') $('.head .sub', view).innerHTML = subOf(list);
      if (!list.length) { host.innerHTML = `<div class="empty">${icon('photos')}<h2>${t('Nichts hier')}</h2><p>${emptyText}</p></div>`; return; }
      host.innerHTML = '';
      S.gallery?.destroy();
      const g = new Gallery(host, { group, snips, autoplay, onLayout: (gg) => scrub && group !== 'none' && Scrub.attach(gg),
        kinds, fresh, source: () => src, setSource: (l) => {
          src = l;
          if (typeof sub === 'function') $('.head .sub', view).innerHTML = subOf(kinds ? byKind(src) : src);
        } });
      S.gallery = g;
      g.setItems(list);
      if (Viewer.open_ && Viewer.toPage && Viewer.it) Viewer.followPage(Viewer.it.id, Viewer.inCtx); // the page's list came later, at the photo shown now
      bindTools(view, g, make);
    };
    make();
  }

  // ---------------------------------------------------------------------------
  // views
  // ---------------------------------------------------------------------------
  function eventCaption(items) {
    if (!items.length) return '';
    const first = items.at(-1), last = items[0];
    const end = fmtDay(first.t) === fmtDay(last.t) ? '' : ` – ${fmtDay(last.t)}`;
    return `${fmtDay(first.t)}${end} · ${pl(items.length, '{n} Element', '{n} Elemente')}`;
  }

  async function showEvents(host, input, count) {
    const res = await api('/api/events').catch(() => null);
    if (!host.isConnected) return;
    if (!res?.ready) {
      host.textContent = t(res ? 'Ereignisse werden im Hintergrund zusammengestellt.' : 'Ereignisse konnten nicht geladen werden.');
      const timer = setTimeout(() => { if (host.isConnected) showEvents(host, input, count); }, 20000);
      cleanup.push(() => clearTimeout(timer));
      return;
    }
    const editable = Account.can('user');
    const entry = ({ id, title, items }) => {
      const photos = items.map((key) => S.byId.get(key)).filter(Boolean);
      if (!photos.length) return null;
      const cover = photos[0], caption = eventCaption(photos);
      return { id, title, items, caption, cover, search: `${title} ${caption} ${cover.p || ''}`.toLowerCase() };
    };
    let events = res.events.map(entry).filter(Boolean);
    const cardHTML = (g) => `<a class="card" data-event="${esc(g.id)}" href="#/ereignis/${encodeURIComponent(g.id)}">
      <div class="cv"><img loading="lazy" decoding="async" src="${thumbURL(g.cover)}" alt="">
        ${editable ? `<span class="check" title="${t('Auswählen')}">${icon('check')}</span>` : ''}</div>
      <b>${esc(g.title)}</b><small>${g.caption}</small></a>`;
    host.innerHTML = `<div class="cards">${events.map(cardHTML).join('')}</div>
      <p data-empty hidden>${esc(t('Keine Treffer'))}</p>`;
    const empty = $('[data-empty]', host);
    $$('.card', host).forEach((card, i) => { events[i].card = card; });
    const filter = () => {
      const q = input.value.toLowerCase().trim();
      let found = false;
      for (const g of events) {
        const hide = !g.search.includes(q);
        if (!hide) found = true;
        if (g.card.hidden !== hide) g.card.hidden = hide;
      }
      empty.hidden = found;
    };
    const update = () => {
      count.textContent = pl(events.length, '{n} Ereignis', '{n} Ereignisse');
      filter();
    };
    update();
    input.oninput = filter;
    if (!editable) return;
    const byId = new Map(events.map((g) => [g.id, g]));
    const merge = (ids) => {
      if (ids.length < 2) return;
      mergeEvents(ids.map((id) => byId.get(id)), (result) => {
        if (!host.isConnected) return;
        const merged = entry(result);
        if (!merged) { rerender(); return; }
        endSelection();
        // Keep the newest card's position and leave unrelated covers mounted.
        const sources = new Set(ids);
        const first = events.find((g) => sources.has(g.id));
        first.card.insertAdjacentHTML('beforebegin', cardHTML(merged));
        merged.card = first.card.previousElementSibling;
        for (const id of ids) {
          byId.get(id).card.remove();
          byId.delete(id);
        }
        byId.set(merged.id, merged);
        events = events.filter((g) => g === first || !sources.has(g.id));
        events[events.indexOf(first)] = merged;
        update();
        if (!merged.card.hidden) merged.card.scrollIntoView({ block: 'nearest' });
      });
    };
    bindEventSelection(host, byId, merge);
  }

  function bindEventSelection(host, byId, merge) {
    const trigger = $('#memMenu'), panel = $('#memPanel');
    let last = null, marked = new Set();
    const ps = {
      actions: [{ icon: 'merge', label: t('Zusammenführen'), run: merge }],
      sync() {
        const active = S.selecting || S.sel.size > 0;
        host.classList.toggle('picking', active);
        if (trigger) trigger.disabled = active;
        const action = $('#selbar .pg');
        action.disabled = S.sel.size < 2;
        action.classList.add('primary');
        for (const id of marked) if (!S.sel.has(id)) byId.get(id)?.card.classList.remove('sel');
        for (const id of S.sel) byId.get(id)?.card.classList.add('sel');
        marked = new Set(S.sel);
        if (!active) last = null;
      },
    };
    // Highlights still use normal photo actions. Don't mix their IDs with events.
    host.selectEvents = () => {
      if (pageSel !== ps) pageSelection(ps);
    };
    if (panel.hidden) host.selectEvents();
    const pick = (card, range) => {
      if (pageSel !== ps && (S.selecting || S.sel.size)) return;
      panel.hidden = true;
      host.selectEvents();
      S.selecting = true;
      const id = card.dataset.event;
      if (range && last && !last.hidden) {
        const cards = [...card.parentNode.children];
        const a = cards.indexOf(last), b = cards.indexOf(card);
        for (const c of cards.slice(Math.min(a, b), Math.max(a, b) + 1)) if (!c.hidden) S.sel.add(c.dataset.event);
      } else if (!S.sel.delete(id)) S.sel.add(id);
      last = card;
      selectionChanged();
    };
    let press, held;
    const cancel = () => { clearTimeout(press?.timer); press = null; };
    host.onpointerdown = (e) => {
      cancel();
      held = null;
      const card = e.target.closest('[data-event]');
      if (!card || !e.isPrimary || e.pointerType !== 'touch') return;
      press = { x: e.clientX, y: e.clientY, timer: setTimeout(() => {
        held = card;
        pick(card, false);
        navigator.vibrate?.(12);
      }, 550) };
    };
    host.onpointermove = (e) => {
      if (press && Math.hypot(e.clientX - press.x, e.clientY - press.y) > 10) cancel();
    };
    host.onpointerup = host.onpointercancel = cancel;
    cleanup.push(cancel);
    host.oncontextmenu = (e) => { if (press || held) e.preventDefault(); };
    host.onclick = (e) => {
      const card = e.target.closest('[data-event]');
      if (!card) return;
      if (held === card) { held = null; e.preventDefault(); return; }
      const check = e.pointerType !== 'touch' && e.target.closest('.check');
      if ((pageSel === ps && (S.selecting || S.sel.size)) || check || e.ctrlKey || e.metaKey || e.shiftKey) {
        e.preventDefault();
        pick(card, e.shiftKey);
      }
    };
  }

  function mergeEvents(events, done) {
    const n = new Set(events.flatMap((g) => g.items)).size;
    const dlg = window.SK.ui.dialog(t('Ereignisse zusammenführen'), `<div class="event-form">
      <label>${t('Titel')}<input class="filter-in" maxlength="120" required value="${esc(events[0].title)}"></label>
      <div>${t('Titel auswählen oder oben anpassen. Die bisherigen Ereignisse werden für alle durch ein gemeinsames ersetzt.')}</div>
      <div class="merge-list">${events.map((g) => `<button type="button"><img loading="lazy" src="${thumbURL(g.cover)}" alt=""><span>${esc(g.title)}<small>${g.caption}</small></span></button>`).join('')}</div>
      <b>${pl(n, '{n} Element', '{n} Elemente')}</b></div>`);
    const input = $('input', dlg.body);
    const titles = $$('.merge-list button', dlg.body);
    dlg.foot.innerHTML = `<button class="btn" data-x>${t('Abbrechen')}</button><span class="grow"></span>
      <button class="btn primary" data-merge>${t('Zusammenführen')}</button>`;
    const submit = $('[data-merge]', dlg.foot);
    input.oninput = () => { submit.disabled = !input.value.trim(); };
    titles.forEach((b, i) => {
      b.onclick = () => { input.value = events[i].title; input.oninput(); };
    });
    submit.onclick = async () => {
      const controls = [input, submit, ...titles];
      for (const control of controls) control.disabled = true;
      let result;
      try {
        result = await post('/api/events/merge', { ids: events.map((g) => g.id), title: input.value.trim() });
      } catch (e) {
        for (const control of controls) control.disabled = false;
        toast(t('Nicht gespeichert: {e}', { e: e.message }));
        return;
      }
      if (dlg.el.isConnected) dlg.close();
      done(result);
      toast(t('Ereignisse zusammengeführt'), t('Öffnen'), () => { location.hash = '#/ereignis/' + encodeURIComponent(result.id); });
    };
  }

  function bindEventTitle(view, event, items) {
    const input = $('.event-title', view);
    let saved = event.title, pending = Promise.resolve();
    input.onkeydown = (e) => {
      if (e.isComposing || !['Enter', 'Escape'].includes(e.key)) return;
      e.preventDefault();
      if (e.key === 'Escape') input.value = event.title;
      input.blur();
    };
    input.onblur = () => {
      const title = input.value.trim().replace(/\s+/g, ' ');
      input.value = title || event.title;
      if (!title || title === event.title) return;
      // Show the new title immediately, but write consecutive edits in order.
      event.title = title;
      const write = pending.then(async () => {
        try {
          await post(`/api/events/${encodeURIComponent(event.id)}`, { title });
          saved = title;
          if (pending === write && input.isConnected) toast(t('Gespeichert: {name}', { name: title }));
        } catch (e) {
          if (pending !== write) return;
          event.title = saved;
          if (input.value === title) input.value = saved;
          toast(t('Nicht gespeichert: {e}', { e: e.message }));
        }
      });
      pending = write;
    };
    $('[data-edit-event]', view).onclick = () => editEvent(event, items, pending);
  }

  function editEvent(event, items, pendingTitle) {
    const dlg = window.SK.ui.dialog(t('Ereignis bearbeiten'), `<div class="event-form">
      <label>${t('Titel')}<input class="filter-in" required maxlength="120" data-title value="${esc(event.title)}"></label>
      <div class="chips"><button class="chip on" data-members>${t('Auswahl')}</button><button class="chip" data-library>${icon('plus')}${t('Fotos und Videos hinzufügen')}</button></div>
      <input class="filter-in" type="search" data-find placeholder="${t('Suche oder Datum ({format})', { format: t('TT.MM.JJJJ') })}" hidden>
      <div class="event-grid"></div><button data-more class="btn">${t('Mehr anzeigen')}</button></div>`, { wide: true });
    dlg.foot.innerHTML = `<button class="btn danger" data-delete>${t('Ereignis löschen')}</button><span class="grow"></span><button class="btn primary" data-save></button>`;
    const el = dlg.body, grid = $('.event-grid', el), search = $('[data-find]', el), save = $('[data-save]', dlg.foot);
    const selected = new Set(items.map((it) => it.id)), initial = new Set(selected);
    let adding = false, limit = 60, hits = null, timer, request = 0;
    const state = () => {
      save.textContent = `${t('Speichern')} (${num(selected.size)})`;
      save.disabled = !selected.size || !$('[data-title]', el).value.trim();
    };
    const nearby = S.items.filter((it) => it.k === 1 || it.k === 2);
    const anchor = items[0]?.t || 0;
    nearby.sort((a, b) => Math.abs(a.t - anchor) - Math.abs(b.t - anchor));
    const draw = () => {
      const list = adding ? hits || nearby : [...new Set([...initial, ...selected])].map((id) => S.byId.get(id)).filter(Boolean);
      grid.innerHTML = list.slice(0, limit).map((it) => `<button data-id="${it.id}" aria-pressed="${selected.has(it.id)}" title="${esc(fmtDay(it.t))} ${fmtTime(it.t)}">
        <img loading="lazy" src="${thumbURL(it)}" alt="${esc(fmtDay(it.t))}">${it.k === 2 ? icon('video') : ''}${icon('check')}</button>`).join('') || esc(t('Keine Treffer'));
      $('[data-more]', el).hidden = list.length <= limit;
      state();
    };
    const mode = (on) => {
      adding = on;
      $('[data-members]', el).classList.toggle('on', !on);
      $('[data-library]', el).classList.toggle('on', on);
      search.hidden = !on;
      limit = 60;
      draw();
    };
    $('[data-title]', el).oninput = state;
    $('[data-members]', el).onclick = () => mode(false);
    $('[data-library]', el).onclick = () => mode(true);
    $('[data-more]', el).onclick = () => { limit += 60; draw(); };
    grid.onclick = (e) => {
      const b = e.target.closest('[data-id]');
      if (!b) return;
      if (!selected.delete(b.dataset.id)) selected.add(b.dataset.id);
      b.setAttribute('aria-pressed', selected.has(b.dataset.id));
      state();
    };
    search.oninput = () => {
      clearTimeout(timer);
      const q = window.skDates.parseDate(search.value) || search.value.trim(), turn = ++request;
      limit = 60;
      if (!q || /^\d{4}(-\d{0,2}){0,2}$/.test(q)) {
        hits = q ? nearby.filter((it) => dt(it.t).toISOString().startsWith(q)) : null;
        draw();
        return;
      }
      timer = setTimeout(async () => {
        if (!el.isConnected) return;
        const res = await api(`/api/search?q=${encodeURIComponent(q)}&lang=${LANG}`).catch(() => null);
        if (!res || turn !== request) return;
        hits = res.hits.map((h) => S.byId.get(h.id)).filter((it) => it && (it.k === 1 || it.k === 2));
        draw();
      }, 300);
    };
    const submit = async (change) => {
      save.disabled = true;
      try {
        await pendingTitle;
        if (change.title === event.title) delete change.title;
        await post(`/api/events/${encodeURIComponent(event.id)}`, change);
        dlg.close();
        if (route.view !== 'ereignis' || route.arg !== event.id) return;
        if (change.delete) location.replace('#/erinnerungen');
        else rerender();
      } catch (e) { toast(e.message); state(); }
    };
    save.onclick = () => {
      const title = $('[data-title]', el).value.trim();
      submit({ title,
        add: [...selected].filter((id) => !initial.has(id)), remove: [...initial].filter((id) => !selected.has(id)) });
    };
    $('[data-delete]', dlg.foot).onclick = async () => {
      if (await window.SK.ui.confirmDlg(t('Ereignis löschen?'), t('Nur die Gruppierung wird für alle entfernt. Fotos und Videos bleiben erhalten.'), t('Löschen'), true)) submit({ delete: true });
    };
    draw();
  }

  function memoriesFor(day) {
    const m = day.getMonth(), d = day.getDate(), y = day.getFullYear();
    const by = new Map();
    for (const it of S.items) {
      if (!shown(it)) continue;
      const dd = dt(it.t);
      if (dd.getUTCMonth() === m && dd.getUTCDate() === d && dd.getUTCFullYear() < y) {
        const k = dd.getUTCFullYear();
        if (!by.has(k)) by.set(k, []);
        by.get(k).push(it);
      }
    }
    return [...by.entries()].sort((a, b) => b[0] - a[0]).map(([yr, items]) => ({ yr, items, ago: y - yr }));
  }

  function bestCover(items) {
    // prefer photos with people, then any photo
    return items.find((it) => it.k === 1 && it.pp?.length) || items.find((it) => it.k === 1) || items[0];
  }

  // what is known about a named person besides the name: a nickname and what they are (the
  // descriptions use both); the kind is guessed by the description model until somebody sets it
  const PKINDS = [['male', 'männlich'], ['female', 'weiblich'], ['dog', 'Hund'], ['cat', 'Katze'], ['horse', 'Pferd'], ['bird', 'Vogel'], ['animal', 'anderes Tier']];
  const infoOf = (name) => S.peopleInfo?.info?.[name] || {};
  function personInfoRow(name) {
    const inf = infoOf(name);
    // labels in one column, the fields in the next: both start at the same place
    return `<div class="pinfo"><label for="pnick" title="${t('Spitzname: so nennen ihn die Beschreibungen')}">${t('Spitzname')}</label>
        <span class="pi-field"><input id="pnick" value="${esc(inf.nick || '')}" maxlength="60" placeholder="${t('keiner')}" autocomplete="off" enterkeyhint="done"></span>
      <label for="pkind" title="${t('Geschlecht oder Tierart: für die Grammatik der Beschreibungen')}">${t('Art')}</label>
        <span class="pi-field"><select id="pkind"><option value="">${t('unbekannt')}</option>${PKINDS.map(([k, l]) => `<option value="${k}"${inf.kind === k ? ' selected' : ''}>${t(l)}</option>`).join('')}</select>
        ${inf.kind && inf.auto ? `<em class="pi-auto" title="${t('Von der KI vermutet, bis jemand es festlegt')}">${t('vermutet')}</em>` : ''}</span></div>`;
  }
  function bindPersonInfo(view, name) {
    const nick = $('#pnick', view), kind = $('#pkind', view);
    if (!nick || !kind) return;
    const send = async (body, msg) => {
      const res = await post('/api/people/info', { name, ...body }).catch((e) => ({ error: e.message }));
      if (!res.ok) { toast(t('Fehler: {e}', { e: t(String(res.error || '').replace(/^\d{3} /, '')) })); return; }
      S.peopleInfo.info = { ...(S.peopleInfo.info || {}), [name]: res.info };
      $('.pi-auto', view)?.remove();
      toast(msg, t('Rückgängig'), async () => {
        const u = await post('/api/people/info', { name, was: res.was }).catch(() => null);
        if (!u?.ok) return;
        S.peopleInfo.info = { ...(S.peopleInfo.info || {}), [name]: u.info };
        if (route.view === 'person') rerender();
        toast(t('Wiederhergestellt'));
      });
    };
    nick.onkeydown = (e) => { if (e.key === 'Enter') nick.blur(); };
    nick.onchange = () => {
      const v = nick.value.trim();
      send({ nick: v }, v ? t('Spitzname: {n}', { n: v }) : t('Spitzname entfernt'));
    };
    kind.onchange = () => send({ kind: kind.value }, kind.value ? t('Art: {k}', { k: t(PKINDS.find(([k]) => k === kind.value)[1]) }) : t('Art entfernt'));
  }

  const VIEWS = {
    fotos(view) {
      const mem = memoriesFor(new Date());
      const strip = mem.length ? `<div class="memories">${mem.map((m) => {
        const c = bestCover(m.items);
        return `<a class="memory" href="#/erinnerungen" data-yr="${m.yr}"><img src="${thumbURL(c)}" alt="" loading="lazy"><b>${pl(m.ago, 'Vor einem Jahr', 'Vor {n} Jahren')}</b><span>${pl(m.items.length, '{n} Foto', '{n} Fotos')} · ${m.yr}</span></a>`;
      }).join('')}</div>` : '';
      galleryView(view, {
        title: t('Fotos'), sub: (list) => (list.length ? `${pl(list.length, '{n} Element', '{n} Elemente')} · ${years(list[list.length - 1].t, list[0].t)}` : S.items.length ? '' : t('Wird eingelesen …')),
        items: S.items, fresh: () => S.items, kinds: true, before: strip, emptyText: t('Die Ordner werden noch eingelesen.'),
      });
      for (const a of $$('.memory', view)) a.onclick = (e) => { e.preventDefault(); const m = mem.find((x) => x.yr === +a.dataset.yr); const list = m.items.map((it) => S.byId.get(it.id)).filter(Boolean); if (list.length) Viewer.open(list, 0); };
      Quick.into(view);
    },

    // the damaged videos (cleanup page): kept apart to be looked at, saved elsewhere or deleted
    beschaedigt(view) {
      const fresh = () => S.items.filter((it) => it.bad);
      galleryView(view, { title: t('Beschädigte Videos'), sub: (list) => `${pl(list.length, '{n} Video', '{n} Videos')} · ${t('kein Player kann sie zeigen')}`, items: fresh(), fresh,
        emptyText: t('Keine beschädigten Videos gefunden.') });
    },

    // the documents (files in the documents folders) on a page of their own; Fotos shows them
    // too with the kind switch. Admins have the photos searched for documents anew.
    dokumente(view) {
      const fresh = () => S.items.filter((it) => it.dc);
      galleryView(view, { title: t('Dokumente'), sub: (list) => pl(list.length, '{n} Dokument', '{n} Dokumente'), items: fresh(), fresh,
        emptyText: S.config.docs ? t('Noch keine Dokumente. Fotos werden in der Ansicht mit „Als Dokument ablegen“ zu Dokumenten.') : t('Keine Ordner für Dokumente eingestellt.') });
      if (Account.can('admin') && S.config.docs) {
        $('.head .tools', view).insertAdjacentHTML('afterbegin', `<a class="btn icon" href="#/dokumentepruefen" title="${t('Vorschläge: Dokumente zwischen den Fotos, zu den Dokumenten verschieben')}" aria-label="${t('Vorschläge')}">${icon('file')}</a>`);
      }
      if (Account.can('admin') && S.config.docs && S.config.check) {
        $('.head .tools', view).insertAdjacentHTML('afterbegin', `<button class="btn icon" data-recheck title="${t('Neu nach Dokumenten suchen: die Bildprüfung sieht sich alle Fotos noch einmal an und schlägt Dokumente unter Aufräumen vor')}" aria-label="${t('Neu nach Dokumenten suchen')}">${icon('refresh')}</button>`);
        $('[data-recheck]', view).onclick = () => SK.recheckDocs?.();
      }
    },

    videos(view) {
      const fresh = () => S.items.filter((it) => it.k === 2);
      galleryView(view, { title: t('Videos'), sub: (list) => `${pl(list.length, '{n} Video', '{n} Videos')} · ${t('Vorschau beim Darüberfahren')}`, items: fresh(), fresh, autoplay: true });
    },

    favoriten(view) {
      if (!Account.can('user')) {
        view.innerHTML = `<div class="empty"><h2>${t('Favoriten')}</h2><p>${t('Favoriten gehören zu einem Konto.')}</p><p><a class="btn primary" href="${esc(Account.loginURL())}">${t('Anmelden')}</a></p></div>`;
        return;
      }
      const items = S.items.filter((it) => it.f);
      galleryView(view, { title: t('Favoriten'), sub: (list) => pl(list.length, '{n} Favorit', '{n} Favoriten'), items, kinds: true, emptyText: t('Mit dem Herz in der Ansicht markieren.') });
    },

    async ereignis(view, id) {
      const event = await api(`/api/events/${encodeURIComponent(id)}`).catch(() => null);
      if (route.view !== 'ereignis' || route.arg !== id) return;
      if (!event) {
        view.innerHTML = `<a class="link" href="#/erinnerungen">${t('Erinnerungen')}</a><p>${t('Ereignis nicht gefunden')}</p>`;
        return;
      }
      const items = event.items.map((key) => S.byId.get(key)).filter(Boolean);
      const editable = Account.can('user');
      const title = editable ? `<input class="name-in event-title" aria-label="${t('Titel')}" maxlength="120" enterkeyhint="done" value="${esc(event.title)}">` : esc(event.title);
      galleryView(view, { title, items, sub: eventCaption(items),
        before: `<div class="event-actions"><a class="link" href="#/erinnerungen">${icon('left')}${t('Erinnerungen')}</a>${editable ? `<button class="btn" data-edit-event>${t('Ereignis bearbeiten')}</button>` : ''}</div>` });
      if (editable) bindEventTitle(view, event, items);
    },

    erinnerungen(view) {
      const today = new Date();
      const days = new Map();
      for (let k = -3; k <= 3; k++) {
        const d = new Date(today); d.setDate(d.getDate() + k);
        days.set(d.getMonth() * 32 + d.getDate(), { year: d.getFullYear(), today: k === 0 });
      }
      const day = [], week = [], photos = [];
      for (const it of S.items) {
        if (it.k === 1) photos.push(it);
        if (!shown(it)) continue;
        const d = dt(it.t), match = days.get(d.getUTCMonth() * 32 + d.getUTCDate());
        if (match && d.getUTCFullYear() < match.year) (match.today ? day : week).push(it);
      }
      // Draw only the sample we need, without sorting the whole library.
      const randomPhotos = () => {
        const n = Math.min(40, photos.length);
        for (let i = 0; i < n; i++) {
          const j = i + Math.floor(Math.random() * (photos.length - i));
          [photos[i], photos[j]] = [photos[j], photos[i]];
        }
        return photos.slice(0, n).sort((a, b) => b.t - a.t);
      };
      const choices = [
        { label: t('Heute in früheren Jahren'), icon: 'cal', items: day, group: 'year' },
        { label: t('Diese Woche in früheren Jahren'), icon: 'cal', items: week, group: 'day' },
        { label: t('Zufällige Momente'), icon: 'shuffle', items: randomPhotos(), group: 'none' },
      ].filter((c) => c.items.length);
      view.innerHTML = `<div class="head mem-head"><div>
          <h1>${choices.length ? `<button id="memMenu" aria-haspopup="menu">${t('Erinnerungen')}${icon('down')}</button>` : t('Erinnerungen')}</h1>
          <div class="sub">${t('Ereignisse')}</div></div>
        <input id="eventFilter" type="search" class="filter-in" aria-label="${t('Ereignisse filtern …')}" placeholder="${t('Filtern …')}">
        <div class="tools">${galleryTools({ group: false })}</div></div>
        <section id="memPanel" hidden><div class="mem-bar"><h2></h2>
          <button class="btn" id="shuffle">${icon('shuffle')}${t('Neu mischen')}</button>
          <button class="btn ghost icon" data-close aria-label="${t('Schließen')}">${icon('x')}</button></div></section>
        <section id="eventList"></section>`;
      const input = $('#eventFilter', view);
      const list = $('#eventList', view);
      showEvents(list, input, $('.mem-head .sub', view));
      const panel = $('#memPanel', view), trigger = $('#memMenu', view), shuffle = $('#shuffle', view);
      const g = new Gallery(panel, { group: 'none' });
      S.gallery = g;
      bindTools(view, g);
      if (!trigger) return;
      // The slideshow also works before the first panel is expanded.
      g.setItems(choices[0].items, { group: choices[0].group });
      const show = (choice) => {
        if (pageSel) pageSelection(null);
        $('h2', panel).textContent = choice.label;
        shuffle.hidden = choice.group !== 'none';
        shuffle.onclick = () => {
          choice.items = randomPhotos();
          g.setItems(choice.items);
        };
        panel.hidden = false;
        g.setItems(choice.items, { group: choice.group });
      };
      trigger.onclick = () => menu(trigger, [
        { head: fmtLong(Date.UTC(today.getFullYear(), today.getMonth(), today.getDate()) / 1000) },
        ...(panel.hidden && pageSel ? [{ icon: 'select', label: t('Auswählen'), run: () => $('#selectBtn').click() }] : []),
        ...choices.map((c) => ({ icon: c.icon, label: c.label, run: () => show(c) })),
      ]);
      const collapse = () => {
        if (panel.hidden || S.sel.size || S.selecting) return;
        panel.hidden = true;
        list.selectEvents?.();
      };
      $('[data-close]', panel).onclick = () => { collapse(); trigger.focus(); };
      input.onfocus = collapse;
    },

    suche(view, q) {
      $('#q').value = q;
      view.innerHTML = `<div class="head compact"><div><h1>${t('Suche')}</h1><div class="sub">${t('„{q}“ …', { q: esc(q) })}</div></div></div>`;
      api(`/api/search?q=${encodeURIComponent(q)}&lang=${LANG}`).then((res) => {
        if (route.view !== 'suche' || route.arg !== q) return;
        const snips = new Map();
        let items = [];
        for (const h of res.hits || []) {
          const it = S.byId.get(h.id);
          if (!it) continue;
          items.push(it);
          if (h.snip) snips.set(h.id, h.snip);
        }
        Filter.count(items.length);
        const sort = store.get('searchSort', 'rel');
        if (sort === 'date') items.sort((a, b) => b.t - a.t);
        const parsed = parseQ(q);
        const text = parsed.words.join(' ').toLowerCase();
        const people = text ? S.people.filter((p) => p.name && p.name.toLowerCase().includes(text)).slice(0, 6) : [];
        const places = text ? [...new Set(items.flatMap(placeNames).filter((p) => p.toLowerCase().includes(text)))].slice(0, 6) : [];
        const memories = (res.events || []).map((o) => {
          const cover = S.byId.get(o.cover);
          return `<a href="#/ereignis/${encodeURIComponent(o.event)}">${cover ? `<img loading="lazy" src="${thumbURL(cover)}" alt="">` : icon('spark')}${memoryLabel(o)}</a>`;
        }).join('');
        const jump = [...people.map((p) => `<a class="chip" href="#/person/${encodeURIComponent(p.id)}"><img src="${faceURL(p.cover.item, p.cover.idx)}" alt="">${esc(p.name)}</a>`),
          ...places.map((p) => `<a class="chip" href="#/ort/${encodeURIComponent(p)}">${icon('pin')}${esc(p)}</a>`)].join('');
        const active = parsed.filters.map((f, i) => `<button class="chip" data-rmf="${i}" title="${t('Filter entfernen')}">${f.neg ? `${t('ohne')} ` : ''}${esc(filterLabel(f))}${icon('x')}</button>`)
          .concat(parsed.words.length ? [`<button class="chip" data-rmw title="${t('Suchwörter entfernen')}">${t('„{q}“', { q: esc(parsed.words.join(' ')) })}${icon('x')}</button>`] : []).join('');
        // asking for documents shows them; otherwise the kind switches apply, with a hint
        const docQuery = /(^|\s)(typ|type):(dokument|document)|(^|\s)(kategorie|category):|(^|\s)(album|ordner|folder):\S*(dokument|document|scan|beleg)/i.test(q);
        const hiddenDocs = !docQuery && !S.kinds.has('doc') ? items.filter((it) => it.dc).length : 0;
        galleryView(view, {
          title: t('Suche'), sub: (list) => `${pl(list.length, '{n} Treffer', '{n} Treffer')}${snips.size ? ` · ${t('{n} mit Text im Bild', { n: num(list.filter((it) => snips.has(it.id)).length) })}` : ''}<span class="hide-m"> · ${res.ms ?? 0} ms</span>`,
          items, kinds: !docQuery, group: sort === 'date' ? S.group : 'none', snips, scrub: sort === 'date',
          before: `<div class="active-filters">${active}${hiddenDocs ? `<button class="chip docs-hint" data-showdocs>${icon('file')}${pl(hiddenDocs, '{n} Dokument ausgeblendet', '{n} Dokumente ausgeblendet')} · ${t('zeigen')}</button>` : ''}<button class="chip" data-addf>${icon('sliders')}<span class="hide-m">${parsed.filters.length ? t('Filter ändern') : t('Filter hinzufügen')}</span><span class="only-m">${t('Filter')}</span></button>
            ${parsed.filters.length + parsed.words.length > 1 ? `<button class="chip" data-clear>${t('Alle entfernen')}</button>` : ''}</div>
            ${jump ? `<div class="chips" style="margin-bottom:14px">${jump}</div>` : ''}
            ${memories ? `<section class="memory-results"><h2>${t('Erinnerungen')} · ${num(res.events.length)}</h2><div>${memories}</div></section>` : ''}`,
          emptyText: t('Andere Schreibweise, weniger Wörter oder weniger Filter probieren.'), tools: { group: false },
        });
        $('.head', view).classList.add('compact');
        for (const b of $$('[data-rmf]', view)) b.onclick = () => { parsed.filters.splice(+b.dataset.rmf, 1); runQuery(buildQ(parsed)); };
        $('[data-rmw]', view)?.addEventListener('click', () => { parsed.words = []; runQuery(buildQ(parsed)); });
        $('[data-clear]', view)?.addEventListener('click', () => runQuery(''));
        $('[data-addf]', view).onclick = () => Filter.open();
        $('[data-showdocs]', view)?.addEventListener('click', () => { S.kinds.add('doc'); store.set('kinds', [...S.kinds]); updateCounts(); rerender(); });
        if (route.item) onRoute();
      }).catch((e) => { view.innerHTML = `<div class="empty"><h2>${t('Suche fehlgeschlagen')}</h2><p>${esc(e.message)}</p></div>`; });
    },

    orte(view) {
      let places;
      const refresh = () => {
        const m = new Map();
        for (const it of S.items) for (const name of placeNames(it)) {
          let p = m.get(name);
          if (!p) m.set(name, (p = { name, items: [], virtual: it.vp?.includes(name) }));
          p.items.push(it);
        }
        places = [...m.values()];
        $('.head .sub', view).textContent = pl(places.length, '{n} Ort', '{n} Orte');
        draw();
      };
      const order = { count: (a, b) => b.items.length - a.items.length, name: (a, b) => a.name.localeCompare(b.name), new: (a, b) => b.items[0].t - a.items[0].t };
      view.innerHTML = `<div class="head"><div><h1>${t('Orte')}</h1><div class="sub"></div></div>
        <div class="tools grow"><input class="filter-in" id="pf" placeholder="${t('Ort filtern …')}" type="search">${cardTools('places', [['count', 'Meiste Fotos'], ['new', 'Neueste'], ['name', 'Name']])}</div></div><div class="cards" id="pc"></div>`;
      const draw = (f = $('#pf', view).value) => {
        const fl = f.toLowerCase();
        places.sort(order[store.get('sort-places', 'count')] || order.count);
        const former = new Set([...(S.placeAliases || [])].filter(([key]) => key.includes(fl)).map(([, name]) => name));
        $('#pc', view).innerHTML = places.filter((p) => !fl || p.name.toLowerCase().includes(fl) || former.has(p.name)).map((p) => {
          const c = bestCover(p.items);
          return `<a class="card" href="#/ort/${encodeURIComponent(p.name)}"><div class="cv"><img src="${thumbURL(c)}" alt="" loading="lazy"><span class="n">${num(p.items.length)}</span></div>
            <b>${esc(p.name)}</b><span>${p.virtual ? t('Virtueller Ort') + ' · ' : ''}${years(p.items[p.items.length - 1].t, p.items[0].t)}</span></a>`;
        }).join('') || `<div class="empty">${t('Keine Orte.')}</div>`;
      };
      bindCardTools($('.head', view), $('#pc', view), 'places', () => draw());
      // A background edit can settle while the user is typing in the filter.
      $('#pc', view).skRefresh = refresh;
      refresh();
      $('#pf', view).oninput = (e) => draw(e.target.value);
    },

    ort(view, name) {
      name = canonicalPlace(name);
      const key = name.toLowerCase();
      const items = S.items.filter((it) => {
        const { p, vp } = S.placePreviews.get(it.id) || it;
        return p === name || vp?.some((s) => s.toLowerCase() === key);
      });
      const gps = items.filter((it) => it.la !== undefined);
      galleryView(view, {
        title: `<a href="#/orte" class="muted" style="color:var(--muted)">${t('Orte')}</a> / ${esc(name)}`,
        sub: `${pl(items.length, '{n} Element', '{n} Elemente')} · ${items.length ? years(items[items.length - 1].t, items[0].t) : ''}`,
        items, kinds: true, before: gps.length ? '<div class="minimap" id="placeMap" style="height:200px;margin-bottom:16px"></div>' : '',
      });
      if (gps.length && window.L) {
        const mm = L.map($('#placeMap', view), { scrollWheelZoom: false, attributionControl: false });
        tileLayer().addTo(mm);
        const b = L.latLngBounds(gps.map((it) => [it.la, it.lo]));
        for (const it of gps.slice(0, 400)) L.circleMarker([it.la, it.lo], { radius: 4, weight: 1, color: '#fff', fillColor: '#f3b549', fillOpacity: 0.9 }).addTo(mm).on('click', () => Viewer.open(gps, gps.indexOf(it)));
        mm.fitBounds(b.pad(0.2), { maxZoom: 14 });
      }
    },

    async personen(view) {
      view.innerHTML = `<div class="head"><div><h1>${t('Personen')}</h1><div class="sub">${t('wird geladen …')}</div></div></div>${loading()}`;
      await loadPeople().catch(() => {});
      if (route.view !== 'personen') return;
      const info = S.peopleInfo;
      const named = S.people.filter((p) => p.name), unnamed = S.people.filter((p) => !p.name);
      let banner = '', progress = '';
      const settings = `<a class="link" href="/setup">${t('Einstellungen')}</a>`;
      if (S.config.faces === 'off') banner = `<div class="banner">${icon('info')}<div>${t('Gesichtserkennung ist ausgeschaltet. Sie läuft in einem eigenen Container; einschalten unter {link}.', { link: `<a class="link" href="/setup">${t('Einstellungen → Gesichter')}</a>` })}</div></div>`;
      else if (!info.detection) banner = `<div class="banner">${icon('info')}<div>${t('Die Gesichtserkennung antwortet nicht')}${info.error ? `: ${esc(info.error)}` : ''}. ${t('Läuft der Container?')} ${settings}</div></div>`;
      else if (!info.recognition) banner = `<div class="banner">${icon('info')}<div>${t('{n} Fotos auf Gesichter geprüft. Zum {b} fehlt der Gesichtserkennung das Modell {m}.', { n: num(info.faces), b: `<b>${t('Gruppieren nach Personen')}</b>`, m: '<code>face_recognition_sface_2021dec.onnx</code>' })}</div></div>`;
      else if (info.faceTodo > info.faces) progress = t('Gesichter werden noch gesucht ({a} von {b}). Die Gruppen werden laufend besser.', { a: num(info.faces), b: num(info.faceTodo) });
      const card = (p) => `<a class="person" href="#/person/${encodeURIComponent(p.id)}"><span class="face"><img src="${faceURL(p.cover.item, p.cover.idx)}" alt="" loading="lazy"></span>
        <b class="${p.name ? '' : 'unnamed'}">${esc(p.name || t('Name hinzufügen'))}</b><span>${pl(p.count, '{n} Foto', '{n} Fotos')}</span></a>`;
      // which groups show, switched like the kinds of a gallery: with names, without, hidden
      const user = Account.can('user');
      const kinds = [['named', 'Mit Namen', 'people'], ['unnamed', 'Ohne Namen', 'face'], ...(user ? [['hidden', 'Ausgeblendet', 'eye-off']] : [])];
      const show = new Set(store.get('people-show', ['named', 'unnamed']).filter((k) => kinds.some(([x]) => x === k)));
      if (!show.size) show.add('named');
      view.innerHTML = `<div class="head"><div><div class="people-title"><h1>${t('Personen')}</h1>
          ${progress ? `<button type="button" class="scan-info" aria-label="${esc(t('Fortschritt'))}" aria-expanded="false" aria-controls="scanProgress" aria-describedby="scanProgress">${icon('info')}</button>
            <div id="scanProgress" role="tooltip" hidden>${esc(progress)}</div>` : ''}</div>
          <div class="sub">${t('{a} mit Namen · {b} ohne Namen', { a: pl(named.length, '{n} Person', '{n} Personen'), b: pl(unnamed.length, '{n} Gruppe', '{n} Gruppen') })}</div></div>
        <div class="tools people-tools">${Quick.button()}<input type="search" class="filter-in" id="peopleFilter" placeholder="${t('Person filtern …')}" aria-label="${t('Person filtern …')}">${cardTools('people', [['count', 'Meiste Fotos'], ['name', 'Name']])}<div class="kindset" role="group" aria-label="${t('Anzeigen')}">${kinds.map(([k, l, ic]) =>
          `<button data-pshow="${k}" class="${show.has(k) ? 'on' : ''}" aria-pressed="${show.has(k)}" title="${t('{x} zeigen oder ausblenden', { x: t(l) })}">${icon(ic)}<span>${t(l)}</span></button>`).join('')}</div></div></div>
        ${banner}<div data-psec></div>
        ${!S.people.length && info.recognition ? `<div class="empty">${icon('people')}<h2>${t('Noch keine Personen')}</h2><p>${t('Die Gesichtssuche läuft im Hintergrund.')}</p></div>` : ''}`;
      const sec = $('[data-psec]', view), filter = $('#peopleFilter', view);
      const infoButton = $('.scan-info', view);
      if (infoButton) {
        const tip = $('#scanProgress', view);
        let pinned = false;
        const showTip = (open) => {
          tip.hidden = !open;
          infoButton.setAttribute('aria-expanded', String(open));
        };
        const dismiss = () => { pinned = false; showTip(false); };
        infoButton.onpointerenter = (e) => { if (e.pointerType === 'mouse') showTip(true); };
        infoButton.onpointerleave = () => { if (!pinned) showTip(false); };
        infoButton.onfocus = () => { if (infoButton.matches(':focus-visible')) showTip(true); };
        infoButton.onblur = dismiss;
        infoButton.onclick = () => {
          infoButton.focus({ preventScroll: true });
          pinned = !pinned;
          showTip(pinned);
        };
        infoButton.onkeydown = (e) => { if (e.key === 'Escape') { e.stopPropagation(); dismiss(); } };
      }
      filter.oninput = () => draw();
      let hidden = null; // loaded when first shown
      const draw = async () => {
        const part = (title, sub, html) => `<div class="head"><div><h1 style="font-size:20px">${title}</h1>${sub ? `<div class="sub">${sub}</div>` : ''}</div></div>${html}`;
        const parts = () => {
          const q = filter.value.trim().toLowerCase();
          const matches = (p) => !q || [p.name, infoOf(p.name).nick].some((s) => s?.toLowerCase().includes(q));
          const found = named.filter(matches);
          return [
            show.has('named') && found.length && `<div class="people">${(store.get('sort-people', 'count') === 'name' ? found.sort((a, b) => a.name.localeCompare(b.name)) : found).map(card).join('')}</div>`,
            !q && show.has('unnamed') && unnamed.length && part(t('Wer ist das?'), t('Namen vergeben, gleiche Namen werden zusammengeführt'), `<div class="people">${unnamed.map(card).join('')}</div>`),
            show.has('hidden') && part(t('Ausgeblendet'), hidden ? t('Die Gesichter bleiben erhalten und lassen sich wieder zeigen.') : t('wird geladen …'),
              hidden ? (hidden.length ? `<div class="hpeople">${hidden.filter(matches).map(hiddenCard).join('')}</div>` : `<div class="empty">${icon('eye')}<h2>${t('Nichts ausgeblendet')}</h2></div>`) : ''),
          ].filter(Boolean).join('');
        };
        sec.innerHTML = parts() || `<div class="empty">${t('Keine Treffer')}</div>`;
        if (show.has('hidden') && !hidden && !sec.loading) {
          sec.loading = true;
          hidden = await api('/api/people/hidden').then((r) => r.hidden || []).catch(() => []);
          if (route.view !== 'personen' || !sec.isConnected) return;
          sec.innerHTML = parts();
        }
        bindShowHidden(sec, rerender, true); // the group is back among the others
      };
      bindCardTools($('.head', view), sec, 'people', () => draw());
      Quick.bind(view);
      for (const b of $$('[data-pshow]', view)) {
        b.onclick = () => {
          const k = b.dataset.pshow;
          if (show.has(k)) {
            if (show.size === 1) { toast(t('Mindestens eine Art bleibt sichtbar')); return; }
            show.delete(k);
          } else show.add(k);
          store.set('people-show', [...show]);
          for (const x of $$('[data-pshow]', view)) { const on = show.has(x.dataset.pshow); x.classList.toggle('on', on); x.setAttribute('aria-pressed', on); }
          draw();
        };
      }
      draw();
    },

    async person(view, id) {
      if (!S.peopleById.has(id)) await loadPeople().catch(() => {});
      const p = S.peopleById.get(id);
      if (!p) {
        // a group that was named or merged since (an old link, the history): its faces are elsewhere now
        const m = /^c-([0-9a-f]+)-(\d+)$/.exec(id);
        if (m) {
          const it = await api(`/api/item/${m[1]}`).catch(() => null);
          const to = it?.faces?.find((f) => f.idx === +m[2])?.person;
          if (route.view !== 'person' || route.arg !== id) return;
          if (to && to !== id && S.peopleById.has(to)) { location.replace(`#/person/${encodeURIComponent(to)}`); return; }
        }
        // a name just given: its group is made in the background in a moment
        if (id.startsWith('n-') && (S.personWait?.id !== id || Date.now() - S.personWait.since < 120000)) {
          if (S.personWait?.id !== id) S.personWait = { id, since: Date.now() };
          view.innerHTML = `<div class="empty"><h2>${t('Wird gruppiert …')}</h2><p>${t('Die Person erscheint gleich.')}</p></div>`;
          setTimeout(async () => {
            if (route.view !== 'person' || route.arg !== id) return;
            await loadPeople().catch(() => {});
            if (S.peopleById.has(id)) await loadItems().catch(() => {}); // its photos come with it
            if (route.view === 'person' && route.arg === id) rerender();
          }, 3000);
          return;
        }
        view.innerHTML = `<div class="empty"><h2>${t('Person nicht gefunden')}</h2><p><a class="link" href="#/personen">${t('Zur Übersicht')}</a></p></div>`;
        return;
      }
      const all = S.items.filter((it) => it.pp?.includes(id));
      // approved or not: whether the person's faces in a photo are approved (po: the people with
      // a face not approved in it; all: no filter)
      const appr = ['ok', 'open'].includes(store.get('person-approved', 'all')) ? store.get('person-approved', 'all') : 'all';
      const items = appr === 'all' ? all : all.filter((it) => !!it.po?.includes(id) === (appr === 'open'));
      const names = [...new Set(S.people.filter((x) => x.name && x.id !== id).map((x) => x.name))].sort();
      galleryView(view, {
        title: '', items, kinds: true,
        before: '',
      });
      const head = $('.head', view);
      head.firstElementChild.outerHTML = `<div class="person-head"><span class="face"><img src="${faceURL(p.cover.item, p.cover.idx)}" alt=""></span><div class="ph-main">
        <input class="name-in" id="pname" value="${esc(p.name)}" placeholder="${Account.can('user') ? t('Name hinzufügen') : t('Unbenannt')}" list="pn2" ${Account.can('user') ? '' : 'readonly'}><datalist id="pn2">${names.map((n) => `<option value="${esc(n)}">`).join('')}</datalist>
        <div class="sub">${appr !== 'all' ? `${pl(items.length, '{n} Foto', '{n} Fotos')} ${t('von {n}', { n: num(all.length) })}` : pl(items.length, '{n} Foto', '{n} Fotos')}</div></div>
        ${p.name && Account.can('user') ? personInfoRow(p.name) : ''}</div>`;
      bindPersonInfo(view, p.name);
      if (Account.can('user')) {
        const portrait = $('.person-head .face', head);
        const label = t('Personenbild ändern');
        portrait.outerHTML = `<button type="button" class="face portrait-edit" title="${label}" aria-label="${label}">${portrait.innerHTML}${icon('camera')}</button>`;
        $('.portrait-edit', head).onclick = async () => {
          const url = `/api/people/${encodeURIComponent(id)}/portrait`;
          const { faces } = await api(url);
          if (!head.isConnected) return;
          const dlg = window.SK.ui.dialog(label, '<div class="portrait-grid"></div>');
          dlg.foot.innerHTML = `<button class="btn" data-auto>${t('Automatisch wählen')}</button>`;
          const grid = $('.portrait-grid', dlg.body);
          const savePortrait = async (face) => {
            await post(url, { face });
            dlg.close();
            await loadPeople();
            if (head.isConnected) rerender();
          };
          $('[data-auto]', dlg.foot).onclick = () => savePortrait(null);
          let offset = 0;
          const next = () => {
            $('[data-next]', dlg.body)?.remove();
            grid.insertAdjacentHTML('beforeend', faces.slice(offset, offset + 60).map((f, i) =>
              `<button data-index="${offset + i}" aria-pressed="${p.cover.item === f.item && p.cover.idx === f.idx}" aria-label="${t('Gesicht')} ${offset + i + 1}"><img loading="lazy" src="${faceURL(f.item, f.idx)}" alt=""></button>`).join(''));
            offset += 60;
            if (offset < faces.length) {
              grid.insertAdjacentHTML('afterend', `<button class="btn" data-next>${t('Mehr anzeigen')}</button>`);
              $('[data-next]', dlg.body).onclick = next;
            }
          };
          grid.onclick = (e) => {
            const b = e.target.closest('[data-index]');
            if (b) savePortrait(faces[+b.dataset.index]);
          };
          next();
        };
      }
      const apprSet = [['all', 'Alle', 'people'], ['ok', 'Bestätigt', 'check'], ['open', 'Offen', 'face']];
      $('.head .tools', view).insertAdjacentHTML('afterbegin', `<div class="kindset seg" role="group" aria-label="${t('Bestätigung')}">${apprSet.map(([k, l, ic]) =>
        `<button data-pappr="${k}" class="${appr === k ? 'on' : ''}" aria-pressed="${appr === k}" title="${t({ all: 'Alle Fotos der Person', ok: 'Fotos, in denen ihre Gesichter bestätigt sind', open: 'Fotos, in denen ein Gesicht von ihr nicht bestätigt ist' }[k])}">${icon(ic)}<span>${t(l)}</span></button>`).join('')}</div>`);
      for (const b of $$('[data-pappr]', view)) b.onclick = () => { store.set('person-approved', b.dataset.pappr); rerender(); };
      $('.head .tools', view).insertAdjacentHTML('afterbegin', `<button class="btn view-btn pact" id="pact" data-need="user" title="${t('Person')}: ${t('Neu zuordnen')}, ${t('Ausblenden')}, ${t('Kein Gesicht')}" aria-haspopup="menu">${icon('face')}${icon('down')}</button>`);
      const inp = $('#pname', view);
      const save = async () => {
        const name = inp.value.trim();
        if (name === p.name) return;
        const was = location.hash; // leaving the page saves the name too (the field loses focus)
        await post(`/api/people/${encodeURIComponent(id)}`, { name });
        toast(name ? t('Gespeichert: {name}', { name }) : t('Name entfernt'));
        await loadPeople();
        await loadItems();
        const np = S.people.find((x) => x.name === name);
        // the group has a new id now: replace the page in the history, so "back" does not lead to the old one
        replaceIfStill(was, np ? `#/person/${encodeURIComponent(np.id)}` : '#/personen');
      };
      inp.onkeydown = (e) => { if (e.key === 'Enter') inp.blur(); };
      inp.onchange = save;
      const noFace = async () => {
        const was = location.hash;
        const res = await post(`/api/people/${encodeURIComponent(id)}`, { name: '-' });
        await loadPeople();
        await loadItems();
        replaceIfStill(was, '#/personen');
        toast(pl(Object.keys(res.undo || {}).length, '{n} Gesicht entfernt', '{n} Gesichter entfernt'), t('Rückgängig'), async () => {
          await post('/api/faces/labels', { labels: res.undo });
          await loadPeople();
          await loadItems();
          toast(t('Wiederhergestellt'));
        });
      };
      const hide = async () => {
        const was = location.hash;
        const res = await post(`/api/people/${encodeURIComponent(id)}`, { name: '~' });
        await loadPeople();
        replaceIfStill(was, '#/personen'); // the hidden group is gone: "back" must not lead to it
        if (res.hidden) toast(t('Ausgeblendet'), t('Rückgängig'), () => showHidden(res.hidden, id));
        else toast(t('Ausgeblendet'));
      };
      // the names of the person's faces not approved (the photos "Offen") matched anew
      const open = all.filter((it) => it.po?.includes(id)).length;
      const rematch = async () => {
        const res = await post(`/api/people/${encodeURIComponent(id)}/rematch`, {}).catch((e) => ({ error: e.message }));
        if (res.error) { toast(t('Fehler: {e}', { e: String(res.error).replace(/^\d{3} /, '') })); return; }
        toast(t('{x} geprüft, {c} neu zugeordnet', { x: pl(res.n, '{n} Gesicht', '{n} Gesichter'), c: num(res.changed) }));
        if (!res.changed) return;
        await loadPeople().catch(() => {}); // grouped anew already
        await loadItems().catch(() => {});
        if (route.view === 'person') rerender();
      };
      $('#pact', view).onclick = (e) => menu(e.currentTarget, [
        { head: p.name || t('Unbenannt'), sub: pl(all.length, '{n} Foto', '{n} Fotos') },
        ...(open && p.name && Account.can('user') && faceRec() ? [{ icon: 'check', label: t('Schnell bestätigen ({n})', { n: num(open) }), run: () => Quiz.open('approve', { id, name: p.name }) }] : []),
        ...(open ? [{ icon: 'people', label: t('Offene neu zuordnen ({n})', { n: num(open) }), run: rematch }] : []),
        { icon: 'eye-off', label: t('Ausblenden'), run: hide },
        { icon: 'face-x', label: t('Kein Gesicht'), run: noFace },
      ]);
    },

    async ausgeblendet(view) {
      const head = (sub) => `<div class="head"><div><h1>${t('Ausgeblendete Personen')}</h1><div class="sub">${sub}</div></div>
        <div class="tools"><a class="btn" href="#/personen">${icon('people')}<span>${t('Personen')}</span></a></div></div>`;
      if (!Account.can('user')) {
        view.innerHTML = `<div class="empty"><h2>${t('Ausgeblendete Personen')}</h2><p>${t('Ausblenden und wieder zeigen geht mit einem Konto.')}</p><p><a class="btn primary" href="${esc(Account.loginURL())}">${t('Anmelden')}</a></p></div>`;
        return;
      }
      view.innerHTML = head(t('wird geladen …')) + loading();
      let list;
      try {
        list = (await api('/api/people/hidden')).hidden || [];
      } catch (e) {
        view.innerHTML = head(esc(String(e.message || e)));
        return;
      }
      if (route.view !== 'ausgeblendet') return;
      view.innerHTML = head(list.length ? t('{n} – die Gesichter bleiben erhalten und lassen sich wieder zeigen.', { n: pl(list.length, '{n} Gruppe', '{n} Gruppen') }) : '')
        + (list.length ? `<div class="hpeople">${list.map(hiddenCard).join('')}</div>`
          : `<div class="empty">${icon('eye')}<h2>${t('Nichts ausgeblendet')}</h2><p>${t('Ausgeblendete Personen erscheinen hier.')}</p></div>`);
      bindShowHidden(view, rerender);
    },

    alben(view, path) {
      // folder tree from the item list
      const root = { name: '', path: '', kids: new Map(), items: [], total: 0 };
      for (const it of S.items) {
        let n = root;
        n.total++;
        if (!n.cover) n.cover = it;
        for (const part of it.al.split('/')) {
          let k = n.kids.get(part);
          if (!k) n.kids.set(part, (k = { name: part, path: n.path ? `${n.path}/${part}` : part, kids: new Map(), items: [], total: 0 }));
          n = k;
          n.total++;
          if (!n.cover) n.cover = it;
          n.from = it.t;
          n.to ??= it.t;
        }
        n.items.push(it);
      }
      let node = root;
      if (path) for (const part of path.split('/')) node = node?.kids.get(part);
      if (!node) { view.innerHTML = `<div class="empty"><h2>${t('Ordner nicht gefunden')}</h2></div>`; return; }
      // single root: skip straight into it
      if (!path && root.kids.size === 1) { node = [...root.kids.values()][0]; }
      const crumbs = [`<a href="#/alben">${t('Alben')}</a>`];
      if (node.path) {
        let acc = '';
        for (const part of node.path.split('/')) {
          acc = acc ? `${acc}/${part}` : part;
          crumbs.push(`<span class="sep">/</span><a href="#/alben/${encodeURIComponent(acc)}">${esc(part)}</a>`);
        }
      }
      const kids = [...node.kids.values()].sort((a, b) => b.name.localeCompare(a.name, 'de', { numeric: true }));
      // a year folder named like its years shows its subfolders instead of "2025 / 2025"
      const albumMeta = (k) => { const y = k.from ? years(k.from, k.to) : ''; return y && y !== k.name ? y : k.kids.size ? pl(k.kids.size, '{n} Ordner', '{n} Ordner') : y; };
      const cards = kids.length ? `<div class="cards" style="margin-bottom:26px">${kids.map((k) => `<a class="card folder" href="#/alben/${encodeURIComponent(k.path)}">
        <div class="cv"><img src="${thumbURL(k.cover)}" alt="" loading="lazy"><span class="n">${num(k.total)}</span></div>
        <b>${esc(k.name)}</b><span>${albumMeta(k)}</span></a>`).join('')}</div>` : '';
      if (node.items.length) {
        galleryView(view, {
          title: esc(node.name || t('Alben')), sub: `<span class="crumbs">${crumbs.join('')}</span>`,
          items: node.items, before: cards, group: kids.length ? 'none' : S.group,
        });
      } else {
        view.innerHTML = `<div class="head"><div><h1>${esc(node.name || t('Alben'))}</h1><div class="sub crumbs">${crumbs.join('')}</div></div>
          <div class="tools"><span class="muted">${pl(kids.length, '{n} Ordner', '{n} Ordner')} · ${pl(node.total, '{n} Element', '{n} Elemente')}</span></div></div>${cards}`;
      }
    },

    karte(view) {
      const gps = S.items.filter((it) => it.la !== undefined && shown(it));
      view.innerHTML = `<div class="head"><div><h1>${t('Karte')}</h1><div class="sub">${t('{a} mit Ortsangabe', { a: pl(gps.length, '{n} Element', '{n} Elemente') })}</div></div>
        <div class="tools">${galleryTools({ kinds: true, group: false })}</div></div>
        <div class="mapwrap"><div class="map" id="map"></div><div class="map-side"><header id="mapHead"></header><div class="list" id="mapList"></div></div></div>`;
      if (!window.L) { $('#map', view).innerHTML = `<div class="empty">${t('Karte konnte nicht geladen werden (keine Internetverbindung?).')}</div>`; return; }
      const map = L.map($('#map', view), { worldCopyJump: true, preferCanvas: true });
      tileLayer().addTo(map);
      const cluster = L.markerClusterGroup({
        maxClusterRadius: 70, showCoverageOnHover: false, spiderfyOnMaxZoom: true, chunkedLoading: true,
        iconCreateFunction: (c) => {
          const ms = c.getAllChildMarkers();
          let best = ms[0].it;
          for (const m of ms) if (m.it.t > best.t) best = m.it;
          return L.divIcon({ html: `<div class="pin-wrap"><div class="pin"><img src="${thumbURL(best)}" alt=""></div><span class="n">${num(c.getChildCount())}</span></div>`, className: '', iconSize: [48, 48], iconAnchor: [24, 24] });
        },
      });
      const markers = gps.map((it) => {
        const m = L.marker([it.la, it.lo], { icon: L.divIcon({ html: `<div class="pin"><img src="${thumbURL(it)}" alt="" loading="lazy"></div>`, className: '', iconSize: [48, 48], iconAnchor: [24, 24] }) });
        m.it = it;
        m.on('click', () => Viewer.open(gps, gps.indexOf(it)));
        return m;
      });
      cluster.addLayers(markers);
      cluster.on('clusterclick', (e) => {
        if (map.getZoom() >= map.getMaxZoom() - 1) return;
      });
      map.addLayer(cluster);
      if (gps.length) map.fitBounds(L.latLngBounds(gps.map((it) => [it.la, it.lo])).pad(0.05));
      else map.setView([51, 10], 5);
      // the list beside the map follows the layout and size of the toolbar; the kinds filter the map
      const side = new Gallery($('#mapList', view), { group: 'none', scrollRoot: $('#mapList', view) });
      extraGalleries.push(side);
      bindTools(view, side, () => rerender());
      const upd = debounce(() => {
        const b = map.getBounds();
        const inb = gps.filter((it) => b.contains([it.la, it.lo]));
        $('#mapHead', view).innerHTML = `<b>${pl(inb.length, '{n} Element', '{n} Elemente')}</b> ${t('im Ausschnitt')}${inb.length > 600 ? ` · ${t('die neuesten 600')}` : ''}`;
        side.setItems(inb.slice(0, 600));
      }, 200);
      map.on('moveend', upd);
      upd();
      cleanup.push(() => map.remove());
    },
  };

  function tileLayer() {
    // OpenStreetMap tiles (or the configured ones); dark mode inverts them in CSS
    return L.tileLayer(S.config.mapTiles || 'https://tile.openstreetmap.org/{z}/{x}/{y}.png', { maxZoom: 19, attribution: esc(S.config.mapAttribution || '© OpenStreetMap') });
  }

  // ---------------------------------------------------------------------------
  // status, theme, menu
  // ---------------------------------------------------------------------------
  // how long something takes, roughly: "40 Min.", "5 Std.", "3 Tage"
  function roughly(hours) {
    const minutes = Math.max(1, Math.round(hours * 60));
    if (hours < 1) return pl(minutes, '{n} Minute', '{n} Minuten');
    if (hours < 48) return pl(Math.round(hours), '{n} Stunde', '{n} Stunden');
    return pl(Math.round(hours / 24), '{n} Tag', '{n} Tage');
  }

  // the line below a remote job's bar (descriptions: ai, text recognition: ocr):
  // paused until …, or speed and time left, and failures
  function jobNote(s, p) {
    const parts = [], paused = s[`${p}PausedUntil`], rate = s[`${p}Rate`], fail = s[`${p}Fail`];
    if (paused) {
      const until = new Date(paused * 1000).toLocaleTimeString(window.skLocale, { hour: '2-digit', minute: '2-digit' });
      parts.push(`<span title="${esc(t(s[`${p}Error`] || ''))}">${t('Dienst ausgelastet, weiter um {t}', { t: until })}</span>`);
    } else if (rate > 0) {
      const left = (s[`${p}Todo`] - s[`${p}Done`]) / rate;
      parts.push(`<span>${rate >= 60 ? t('{n} pro Minute', { n: num(Math.round(rate / 60)) }) : t('{n} pro Stunde', { n: num(Math.round(rate)) })} · ${t('noch etwa {d}', { d: roughly(left) })}</span>`);
    }
    if (fail) parts.push(`<span class="faint" title="${esc(t('Diese Dateien ließen sich nicht lesen; sie werden später noch einmal versucht.'))}">${pl(fail, '{n} fehlgeschlagen', '{n} fehlgeschlagen').replace(' ', '&nbsp;')}</span>`);
    return parts.join('');
  }

  // the kinds of background work, as the chips of the time windows in the setup call them
  const WORK = [['scan', 'Einlesen'], ['thumbs', 'Vorschaubilder'], ['video', 'Videos optimieren'], ['faces', 'Gesichter'],
    ['ai', 'Beschreibungen'], ['dates', 'Datumsschätzung'], ['ocr', 'Texterkennung'], ['speech', 'Spracherkennung'], ['metadata', 'Metadaten schreiben'],
    ['dupes', 'Duplikate'], ['backup', 'Sicherung'], ['cache', 'Cache auslagern'], ['import', 'Import'], ['geo', 'Ortsnamen']];
  const workLabel = (job) => t(WORK.find(([k]) => k === job)?.[1] || job);

  let statusT = 0;
  const stalled = {}; // progress label -> last count and since when
  const scheduleReload = debounce(async () => { await loadItems(true); if (!Viewer.open_) rerender(); }, 300);
  // the same for a change that only takes items away or changes them (deleting): the page stays
  const scheduleRefresh = debounce(async () => {
    await loadItems(true);
    // A later review may already have started. Keep its locally updated grid.
    if (!Viewer.open_ && !refreshGallery() && !$('.quiz, .dp-cmp')) rerender();
  }, 300);
  // the background work panel: folded to one line by default, open or not is kept per device
  let statusView = null; // what pollStatus found last: { rows, head, frac, bad }
  let statusOpen = store.get('statusOpen', false); // kept here too: storage may be unavailable
  function drawStatus() {
    const v = statusView;
    if (!v) return;
    const more = Account.can('admin') ? `<div class="row more"><a class="link" href="#/hintergrund">${esc(t('Details und Fehler'))}${icon('right')}</a></div>` : '';
    if (!v.head) { $('#status').innerHTML = v.rows.join('') + (v.fails ? more : ''); return; }
    const open = statusOpen;
    // drawn anew every few seconds: a focused toggle keeps the focus
    const focused = document.activeElement?.matches?.('[data-status-toggle]');
    $('#status').innerHTML = `<button class="status-head" data-status-toggle aria-expanded="${open}" title="${esc(t(open ? 'Einklappen' : 'Ausklappen'))}">
        ${!open && v.frac !== null ? ring(v.frac) : ''}<span class="txt">${v.head}</span>${v.bad ? `<span class="bad n" title="${esc(t('Probleme, Details beim Ausklappen'))}">${icon('warn')}</span>` : ''}${icon('down', 'chev')}</button>
      ${open ? `<div class="status-rows">${v.rows.join('')}${more}</div>` : ''}`;
    if (focused) $('[data-status-toggle]')?.focus();
  }
  $('#status').addEventListener('click', (e) => {
    if (!e.target.closest('[data-status-toggle]')) return;
    statusOpen = !statusOpen;
    store.set('statusOpen', statusOpen);
    drawStatus();
  });

  async function pollStatus() {
    clearTimeout(statusT);
    let busy = false;
    try {
      const res = await api('/api/status', { quiet: true });
      const { status: s, scanning } = res;
      S.status = s;
      window.SK.refreshDateProgress?.();
      S.backupStatus = res.backup || null;
      Quick.refresh();
      const rows = [];
      // files that cannot be read (broken videos …) count as done: from the server (…Fail), or when nothing moved for 90 s
      let missing = 0, noAI = 0, noOCR = 0, first = null; // first: share done of the first running job, for the ring in the narrow sidebar
      let jobs = 0, fracSum = 0; // running jobs and their shares done, for the folded panel
      // steady: a slow job (descriptions) that is never taken for unreadable files; note: a line below the bar
      // outside the background window nothing moves: no bar counts as stuck
      const waiting = !!s.windowNext;
      // a kind of work whose window is closed while others run (a window for some work only)
      const loc0 = window.skLocale;
      const jobWait = (job) => {
        if (!job || !s.windowWait || !(job in s.windowWait)) return '';
        const at = s.windowWait[job];
        if (!at) return t('wartet, kein Zeitfenster dafür');
        const when = new Date(at * 1000);
        return t('wartet bis {t}', { t: (when.toDateString() === new Date().toDateString() ? '' : when.toLocaleDateString(loc0, { weekday: 'short' }) + ' ') +
          when.toLocaleTimeString(loc0, { hour: '2-digit', minute: '2-digit' }) });
      };
      // the bars by the chip of the time windows they belong to: a ring for all of the chip's work and
      // the chip, its work below with the counts (one line when the chip says what the work is)
      const groups = new Map();
      const bar = (label, a, b, fail = 0, { steady = false, note = '', job = '' } = {}) => {
        if (!(b > 0)) return;
        if (a + fail >= b) { missing = Math.max(missing, fail); return; }
        const st = stalled[label], now = Date.now();
        const jw = jobWait(job);
        if (!st || st.a !== a || st.b !== b || waiting || jw) stalled[label] = { a, b, t: now };
        else if (!steady && !scanning && now - st.t > 90000) { missing = Math.max(missing, b - a); return; }
        if (!jw) busy = true; // a kind of work waiting for its window: nothing to watch closely
        first ??= a / b;
        jobs++;
        fracSum += a / b;
        const key = job || `-${label}`;
        let g = groups.get(key);
        if (!g) {
          g = { chip: job ? workLabel(job) : label, wait: jw, items: [] };
          groups.set(key, g);
          rows.push(g); // drawn once all bars are in
        }
        g.items.push({ label, a, b, note });
      };
      const sub = (html) => html ? `<span class="sub">${html}</span>` : '';
      const groupRow = (g) => {
        const frac = g.items.reduce((f, x) => f + x.a / x.b, 0) / g.items.length;
        const wait = g.wait ? `<span>${esc(g.wait).replace(/ /g, '&nbsp;')}</span>` : ''; // "wartet bis Mo 00:00" in one piece
        const cnt = (x) => `<span class="cnt">${num(x.a)} / ${num(x.b)}</span>`;
        const one = g.items.length === 1 && g.items[0].label === g.chip ? g.items[0] : null;
        return `<div class="row grp">${ring(frac)}<span class="wk">${esc(g.chip)}</span>${one ? cnt(one) + sub(wait + one.note) : sub(wait) +
          g.items.map((x) => `<span class="lbl">${x.label}</span>${cnt(x)}${sub(x.note)}`).join('')}</div>`;
      };
      if (scanning) {
        busy = true;
        if (s.metaTodo > 0) bar(t('Metadaten'), s.meta, s.metaTodo);
        else rows.push(`<div class="row"><span>${esc(t(s.phase || ''))} · ${num(s.scanned)}</span></div>`);
      }
      const liveVideos = Math.max(0, S.items.filter((it) => it.lv).length);
      bar(t('Vorschaubilder'), s.thumbs + s.posters, s.photos + s.videos + liveVideos, s.thumbFail || 0, { job: 'thumbs' });
      bar(t('H.264-Kopien'), s.preparedVideos || 0, s.prepareTotal, s.prepareFailed || 0, { steady: true, job: 'video' });
      if (S.config.videoPreviews) bar(t('Video-Vorschauen'), s.previews, s.videos + liveVideos, s.previewFail || 0, { job: 'video' });
      if (s.faceDetection && s.faceTodo) bar(t('Gesichter'), s.faces, s.faceTodo, 0, { job: 'faces' });
      // remote jobs: descriptions and text recognition; failures go into the summary once all is tried
      const remote = (p, label, stopped) => {
        if (s[`${p}Error`] && !s[`${p}PausedUntil`]) {
          if (Account.can('admin')) rows.push(`<div class="row"><span class="bad" title="${esc(t(s[`${p}Error`]))}">${stopped}: ${esc(t(s[`${p}Error`]))}</span></div>`);
          return 0;
        }
        const wasBusy = busy;
        bar(label, s[`${p}Done`], s[`${p}Todo`], 0, { steady: true, note: jobNote(s, p), job: { xmp: 'metadata', check: 'ai', date: 'dates' }[p] || p });
        if (s[`${p}PausedUntil`]) busy = wasBusy; // nothing moves until the pause ends
        return s[`${p}Done`] >= s[`${p}Todo`] && Account.can('admin') ? s[`${p}Fail`] || 0 : 0;
      };
      if (s.aiMode === 'on') noAI = remote('ai', t('Beschreibungen'), t('Beschreibungen angehalten'));
      if (s.ocrMode && s.ocrMode !== 'off') noOCR = remote('ocr', t('Texterkennung'), t('Texterkennung angehalten'));
      if (s.speechOn) remote('speech', t('Spracherkennung'), t('Spracherkennung angehalten'));
      if (s.geoOn && Account.can('admin')) remote('geo', t('Ortsnamen'), t('Ortsnamen angehalten'));
      if (s.dateOn && Account.can('admin')) remote('date', t('Datumsschätzung'), t('Datumsschätzung angehalten'));
      if (s.checkOn && Account.can('admin')) remote('check', t('Bilder prüfen'), t('Bildprüfung angehalten'));
      if (s.xmpOn && Account.can('admin')) remote('xmp', t('In Dateien schreiben'), t('Schreiben in Dateien angehalten'));
      if (s.dupeMode === 'on' && Account.can('admin')) bar(t('Duplikate prüfen'), s.dupeDone, s.dupeTodo, 0, { job: 'dupes' });
      if (s.rulesRunning && Account.can('admin')) { busy = true; bar(t('Einsortieren'), s.rulesDone, s.rulesTodo, s.rulesFail || 0); }
      // what accounts asked for (deleting, moving, rotating, editing): in the queue, also after a restart
      if (s.rotations) rows.push(`<div class="row"><span>${pl(s.rotations, '{n} Drehung zum Schreiben vorgemerkt', '{n} Drehungen zum Schreiben vorgemerkt')}</span></div>`);
      if (s.ops) { busy = true; rows.push(`<div class="row"><span>${pl(s.ops, '{n} Änderung wird ausgeführt', '{n} Änderungen werden ausgeführt')}</span></div>`); }
      if (s.offline?.length) rows.push(`<div class="row"><span class="bad" title="${esc(t('Der bisherige Stand bleibt, bis der Ordner wieder da ist.'))}">${t('Nicht erreichbar')}: ${esc(s.offline.join(', '))}</span></div>`);
      if (s.import && Account.can('admin')) {
        if (s.import.waiting) rows.push(`<div class="row"><span>${t('Import')}: ${pl(s.import.waiting, '{n} Datei wird noch geschrieben', '{n} Dateien werden noch geschrieben')}</span></div>`);
        if (s.import.error) rows.push(`<div class="row"><span class="bad" title="${esc(t(s.import.error))}">${t('Import')}: ${esc(t(s.import.error))}</span></div>`);
      }
      let head = jobs ? esc(t('Hintergrundarbeit')) : '';
      if (waiting && rows.length) {
        const when = new Date(s.windowNext * 1000), loc = window.skLocale;
        // the next window may be on another day (weekly windows)
        const at = (when.toDateString() === new Date().toDateString() ? '' : when.toLocaleDateString(loc, { weekday: 'short' }) + ' ') +
          when.toLocaleTimeString(loc, { hour: '2-digit', minute: '2-digit' });
        const ab = t('Hintergrundarbeit ab {t}', { t: at });
        const tip = esc(t('Zeitfenster für Hintergrundarbeit: {w}', { w: s.window }));
        if (jobs) head = `<span title="${tip}">${esc(ab)}</span>`; // the head says it
        else rows.unshift(`<div class="row"><span class="faint" title="${tip}">${ab}</span></div>`);
        busy = scanning; // nothing to watch closely until then
      }
      if (head) head += ` <em class="cnt">${num(jobs)}</em>`;
      const bk = res.backup;
      if (bk?.running) { busy = true; rows.push(`<div class="row"><span>${t('Sicherung')}: ${esc(t(bk.phase || ''))} · ${t('{n} kopiert', { n: num(bk.copied) })}</span></div>`); }
      if (!rows.length) rows.push(`<div class="row"><span>${pl(s.photos, '{n} Foto', '{n} Fotos')} · ${pl(s.videos, '{n} Video', '{n} Videos')}${s.people ? ` · ${pl(s.people, '{n} Person', '{n} Personen')}` : ''}</span>${missing ? `<span class="faint" title="${t('Diese Dateien lassen sich nicht lesen')}">${num(missing)} ${t('ohne Vorschau')}</span>` : ''}${noAI ? `<span class="faint" title="${esc(t('Diese Dateien ließen sich nicht lesen; sie werden später noch einmal versucht.'))}">${num(noAI)} ${t('ohne Beschreibung')}</span>` : ''}${noOCR ? `<span class="faint" title="${esc(t('Diese Dateien ließen sich nicht lesen; sie werden später noch einmal versucht.'))}">${num(noOCR)} ${t('ohne Texterkennung')}</span>` : ''}</div>`);
      const unread = (s.unreadable || []).filter((f) => !f.excluded);
      if (unread.length && Account.can('admin')) {
        // files the share hangs on: left out until they change or are tried again here (below the summary, which stays)
        const list = unread.map((f) => f.name + (f.aside ? '' : ` (${t('wird später noch einmal versucht')})`)).join('\n');
        rows.push(`<div class="row"><span class="bad" title="${esc(t('Das Netzlaufwerk hängt beim Lesen dieser Dateien. Sie werden ausgelassen, bis sie sich ändern.') + '\n\n' + list)}">${t('Nicht lesbar')}: ${pl(unread.length, '{n} Datei', '{n} Dateien')}</span></div>`);
      }
      for (let i = 0; i < rows.length; i++) if (typeof rows[i] !== 'string') rows[i] = groupRow(rows[i]);
      // folded while work runs (one line, a bar for all of it); idle, the summary shows as it is
      statusView = { rows, head, frac: jobs ? fracSum / jobs : null, bad: rows.filter((r) => r.includes('class="bad"')).length,
        // the link to the details: failures of any job, a job stopped, files the share hangs on
        fails: ['ai', 'ocr', 'speech', 'check', 'date', 'xmp'].reduce((n, p) => n + (s[`${p}Fail`] || 0) + (s[`${p}Error`] ? 1 : 0), 0) + (s.unreadable || []).filter((f) => !f.excluded).length };
      drawStatus();
      const mini = $('#statusMini');
      mini.hidden = first === null;
      mini.innerHTML = first === null ? '' : ring(first);
      const all = document.createElement('div');
      all.innerHTML = rows.join('');
      mini.title = first === null ? '' : $$('.row', all).map((r) => [...r.children].map((c) => c.textContent).filter(Boolean).join(' · ')).join('\n');
      if (!document.hidden && !document.querySelector('.quiz') && s.version !== S.version && !(Viewer.open_ && (Viewer.it?.k === 2 || Viewer.it?.lv))) {
        const age = Date.now() - S.loadedAt;
        if (!S.items.length || age > (busy ? 30000 : 3000)) {
          const first = !S.items.length;
          await loadItems();
          Quick.refreshFaces(); // deferred grouping can change both counts
          if (first || (!Viewer.open_ && !S.sel.size && ['fotos', 'videos', 'favoriten', 'orte', 'karte', 'alben'].includes(route.view) && scrollY < 200)) rerender();
          // a gallery page that cannot follow (it was empty, its last item went): drawn anew, unless
          // items are selected; other pages (settings, rules being edited) are left alone
          else if (!Viewer.open_ && !refreshGallery() && !S.sel.size && galleryPage()) rerender();
        }
      }
    } catch { busy = true; }
    statusT = setTimeout(pollStatus, busy ? 3000 : 20000);
  }

  // fullscreen for the whole app (header, menu on phones) and in the viewer; iPhones cannot, so no buttons there
  const FS = {
    ok: !!(document.fullscreenEnabled || document.webkitFullscreenEnabled),
    auto: false, // entered by the slideshow: left again when the viewer closes
    get on() { return !!(document.fullscreenElement || document.webkitFullscreenElement); },
    enter() {
      const el = document.documentElement, fn = el.requestFullscreen || el.webkitRequestFullscreen;
      try { fn?.call(el, { navigationUI: 'hide' })?.catch?.(() => {}); } catch { /* not allowed here */ }
    },
    exit() {
      this.auto = false;
      const fn = document.exitFullscreen || document.webkitExitFullscreen;
      if (this.on && fn) { try { fn.call(document)?.catch?.(() => {}); } catch { /* ignore */ } }
    },
    toggle() { if (!this.ok) return; this.auto = false; this.on ? this.exit() : this.enter(); },
    sync() {
      const on = this.on;
      if (!on) this.auto = false;
      for (const b of $$('[data-fs]')) {
        b.hidden = !this.ok;
        b.setAttribute('aria-pressed', on);
        b.title = on ? t('Vollbild beenden (V)') : t('Vollbild (V)');
        b.setAttribute('aria-label', on ? t('Vollbild beenden') : t('Vollbild'));
        $('use', b)?.setAttribute('href', on ? '#i-shrink' : '#i-expand');
      }
    },
  };
  for (const b of $$('[data-fs]')) b.onclick = () => FS.toggle();
  document.addEventListener('fullscreenchange', () => FS.sync());
  document.addEventListener('webkitfullscreenchange', () => FS.sync());
  FS.sync();

  const Theme = {
    mq: matchMedia('(prefers-color-scheme: light)'),
    mode: (() => { try { const m = localStorage.getItem('schuhkarton-theme'); return m === 'light' || m === 'dark' || m === 'system' ? m : ''; } catch { return ''; } })() || 'system',
    label: { system: 'System', light: 'Hell', dark: 'Dunkel' },
    apply() {
      const th = this.mode === 'system' ? (this.mq.matches ? 'light' : 'dark') : this.mode;
      const changed = document.documentElement.dataset.theme !== th;
      const lbl = t(this.label[this.mode]);
      document.documentElement.dataset.theme = th;
      $('#themeColor')?.setAttribute('content', th === 'light' ? '#f5f4f1' : '#0c0d0f');
      $('#theme').innerHTML = icon(this.mode === 'system' ? 'monitor' : this.mode === 'light' ? 'sun' : 'moon') + `<span class="lbl">${lbl}</span>`;
      $('#theme').title = t('Design: {x} (wechseln)', { x: lbl });
      return changed;
    },
    cycle() {
      this.mode = { system: 'light', light: 'dark', dark: 'system' }[this.mode];
      try { localStorage.setItem('schuhkarton-theme', this.mode); } catch { /* ignore */ }
      this.apply();
      toast(t('Design: {x}', { x: t(this.label[this.mode]) }));
    },
  };
  Theme.apply();
  Theme.mq.addEventListener('change', () => { if (Theme.mode === 'system') Theme.apply(); });
  // desktop: the sidebar folds to the icon rail of narrower screens, and stays so
  const sideMini = (on) => {
    document.body.classList.toggle('side-mini', on);
    $('#sideToggle').title = on ? t('Seitenleiste ausklappen') : t('Seitenleiste einklappen');
  };
  sideMini(!!store.get('side-mini', false));
  $('#sideToggle').onclick = () => { const on = !document.body.classList.contains('side-mini'); store.set('side-mini', on); sideMini(on); };
  $('#theme').onclick = () => Theme.cycle();
  $('#rescan').onclick = async () => { await post('/api/rescan', {}); toast(t('Ordner werden neu eingelesen')); pollStatus(); };
  $('#menu').onclick = () => $('#side').classList.toggle('open');
  $('#slideBtn').onclick = () => slideshow();
  document.addEventListener('click', (e) => {
    if ($('#side').classList.contains('open') && e.target.isConnected && !e.target.closest('#side') && !e.target.closest('#menu') && !e.target.closest('.pop')) $('#side').classList.remove('open');
  });

  // ---------------------------------------------------------------------------
  // account: anonymous viewers look, accounts personalise, admins manage
  // ---------------------------------------------------------------------------
  const Account = {
    me: { role: 'anon' },
    async load() {
      this.me = await api('/api/me').catch(() => ({ role: 'anon' }));
      const r = this.me.role || 'anon';
      document.body.dataset.role = r;
      S.me = this.me;
      this.render();
    },
    can(what) {
      const r = this.me.role;
      if (what === 'admin') return r === 'admin';
      if (what === 'user') return r === 'admin' || r === 'user';
      return true;
    },
    // need returns true when allowed; otherwise it explains and offers the login
    need(what) {
      if (this.can(what)) return true;
      toast(this.me.role === 'pending' ? t('Dein Konto wartet noch auf Freigabe') : what === 'admin' ? t('Nur für Admins') : t('Dafür bitte anmelden'));
      return false;
    },
    passwordDialog() {
      $('#pop')?.remove();
      const pop = document.createElement('div');
      pop.className = 'pop pw-pop themed';
      pop.id = 'pop';
      pop.innerHTML = `<b>${t('Passwort ändern')}</b>
        <form data-nosubmit><input type="text" autocomplete="username" value="${esc(this.me.name)}" hidden>
        <input type="password" id="pwOld" autocomplete="current-password" placeholder="${t('Bisheriges Passwort')}">
        <input type="password" id="pwNew" autocomplete="new-password" placeholder="${t('Neues Passwort (mind. 8 Zeichen)')}">
        <div class="row"><button class="primary" data-a="save">${t('Speichern')}</button><button data-a="cancel">${t('Abbrechen')}</button></div></form>`;
      document.body.appendChild(pop);
      sheetGrip(pop, { onClose: () => pop.remove() });
      layer(pop, () => pop.remove());
      if (!phoneMQ.matches) { // a phone: a sheet at the bottom
        const r = $('#account').getBoundingClientRect();
        pop.style.left = `${clamp(r.left, 8, innerWidth - 270)}px`;
        pop.style.top = `${clamp(r.top - 190, 8, innerHeight - 200)}px`;
      }
      $('#pwOld', pop).focus();
      pop.onclick = async (e) => {
        const a = e.target.closest('[data-a]')?.dataset.a;
        if (a === 'cancel') pop.remove();
        if (a !== 'save') return;
        const res = await post('/api/me/password', { old: $('#pwOld', pop).value, new: $('#pwNew', pop).value }).catch((err) => ({ ok: false, error: err.message }));
        if (!res.ok) { toast(t(res.error || '')); return; }
        pop.remove();
        toast(t('Passwort geändert'));
      };
    },
    loginURL() { return `/login?next=${encodeURIComponent(location.pathname + location.hash)}`; },
    render() {
      const el = $('#account');
      if (!el) return;
      const m = this.me;
      if (m.role === 'anon') {
        el.innerHTML = `<a class="acc-login" href="${esc(this.loginURL())}">${icon('user')}<span>${t('Anmelden')}</span></a>`;
        return;
      }
      const role = t({ admin: 'Admin', user: 'Konto', pending: 'wartet auf Freigabe' }[m.role] || '');
      // the account: one button, its menu has the password and the logout
      el.innerHTML = `<button type="button" class="acc-me" id="accBtn" aria-haspopup="menu" title="${esc(m.name)} · ${esc(role)}">${icon('user')}<span><b>${esc(m.name)}</b><small>${esc(role)}</small></span>${icon('down', 'acc-dn')}</button>
        ${m.pendingUsers ? `<a class="acc-pending" href="/setup#benutzer" data-n="${m.pendingUsers}">${pl(m.pendingUsers, '{n} Konto wartet auf Freigabe', '{n} Konten warten auf Freigabe')}</a>` : ''}`;
      $('#accBtn').onclick = (e) => menu(e.currentTarget, [
        { head: m.name, sub: role },
        { icon: 'key', label: t('Passwort ändern'), run: () => this.passwordDialog() },
        { icon: 'logout', label: t('Abmelden'), run: async () => { await post('/api/auth/logout', {}).catch(() => {}); location.reload(); } },
      ]);
    },
  };

  // internals for admin.js (admin tools) — not a public API
  // ---------------------------------------------------------------------------
  // quick rounds: a handful of faces the server chose, one after the other, zoomed to the face,
  // to name (one answer names the face's group, not approved yet) or to approve (yes / no).
  // Afterwards "Neu zuordnen" matches the other faces against what was answered.
  // ---------------------------------------------------------------------------
  // Header and thumb-reachable controls share the same review history.
  function reviewBack(position, face = false) {
    const label = esc(t('Zurück'));
    const cls = position === 'header' ? 'btn ghost icon qz-x cl-back' : 'review-back';
    return `<button type="button" class="${cls}" data-back ${face ? 'data-q="back"' : ''} disabled title="${label} (${face ? 'Z' : '←'})" aria-label="${label}">${icon('left')}${position === 'end' ? `<span>${label}</span>` : ''}</button>`;
  }

  // Use the ordinary gallery deep link, including when mounted below a proxy prefix.
  function reviewTab(id) {
    const label = esc(t('In neuem Tab öffnen'));
    return `<a class="review-tab" href="#/fotos%7C${encodeURIComponent(id)}" target="_blank" rel="noopener" data-item="${esc(id)}" title="${label}" aria-label="${label}">${icon('new-tab')}</a>`;
  }

  // A list started before a trash change may still contain the old snapshot.
  // Only wrap reads (including the filtered quiz lookup), never mutations.
  let reviewVersion = 0, reviewChannel, opened;
  async function reviewRead(read) {
    for (;;) {
      const version = reviewVersion;
      const result = await read();
      if (version === reviewVersion) return result;
    }
  }
  function refreshReviews() {
    reviewVersion++;
    window.SK.refreshCleanup?.();
    Quick.refreshFaces();
  }
  function skipTrashed(ids, notify = true) {
    const gone = new Set(ids);
    if (opened && gone.has(opened.id)) opened = null;
    window.SK.cleanupTrash?.(gone);
    const review = $$('.quiz, .dp-cmp').at(-1);
    if (review?.skTrash?.(gone) && notify) toast(t('Im Papierkorb – übersprungen'));
    if (!review) window.SK.dupes?.trash(gone);
    if (notify) refreshReviews();
  }
  try {
    reviewChannel = new BroadcastChannel('schuhkarton-trash:' + location.pathname);
    reviewChannel.onmessage = ({ data }) => {
      if (Array.isArray(data)) skipTrashed(data);
      else if (Array.isArray(data?.restored) && $('.quiz, .dp-cmp, .cl-tabs, .fr-list, [data-qn]')) restoreReviews(data.restored);
    };
  } catch { /* restricted storage: check on return below */ }
  function reviewTrash(ids) {
    // Notify other tabs only once the server has accepted the deletion.
    reviewChannel?.postMessage(ids);
    refreshReviews();
  }
  async function restoreReviews(ids) {
    refreshReviews();
    const review = $$('.quiz, .dp-cmp').at(-1);
    try { await window.SK.ui.refreshAfter(); }
    catch { scheduleReload(); return; }
    // A partial delete can leave only some files. Keep the current question
    // and append just the returned items to the same review.
    if (review?.isConnected) review.skRestore?.(new Set(ids.filter((id) => S.byId.has(id))));
  }
  function reviewRestored(ids) {
    reviewChannel?.postMessage({ restored: ids });
    return restoreReviews(ids);
  }
  // A suspended tab may miss the message. Check just the opened item once on return.
  document.addEventListener('click', (e) => {
    const link = e.target.closest('.review-tab');
    if (link) opened = { el: link.closest('.quiz, .dp-cmp'), id: link.dataset.item };
  });
  async function checkOpened() {
    if (document.hidden || !opened) return;
    const { el, id } = opened;
    opened = null;
    if (!el?.isConnected) return;
    const res = await fetch('/api/item/' + encodeURIComponent(id), { method: 'HEAD', cache: 'no-store' }).catch(() => null);
    if (res?.status === 404 && el.isConnected) skipTrashed([id]);
  }
  addEventListener('focus', checkOpened);
  document.addEventListener('visibilitychange', checkOpened);

  // Use the same rounded, bounded percentage on cards, filters and in the
  // wizard. Fused similarity can fall just outside the unit interval.
  const facePercent = (score) => score == null ? null : clamp(Math.round(score * 100), 0, 100);
  const scoreText = (score) => score == null ? '—' : `${num(facePercent(score))} %`;
  const Quiz = {
    el: null, mode: 'name', list: [], i: 0, done: [], stats: null, busy: false, sid: 0,
    queue: Promise.resolve(), // the answers on their way, one after another
    pending: 0, // how many: leaving the page asks first while there are any

    // person: approving the faces of that person only ({ id, name })
    // filtered: an ordered snapshot from a face list. Even an empty
    // snapshot must never fall back to the general quiz.
    async open(mode, person = null, filtered = null, continuous = false) {
      if (!Account.need('user')) return;
      this.close(true);
      this.sid++; // answers still on their way from a round before are dropped
      this.busy = false;
      this.mode = mode;
      this.person = mode === 'approve' ? person : null;
      this.filtered = filtered;
      this.continuous = continuous;
      this.stats = { named: 0, approved: 0, rejected: 0, skipped: 0 };
      const el = (this.el = document.createElement('div'));
      el.className = 'quiz';
      el.skTrash = (gone) => this.removeTrashed(gone);
      el.skRestore = (returned) => {
        const faces = this.trashed.filter((f) => returned.has(f.item));
        if (!faces.length) return;
        this.trashed = this.trashed.filter((f) => !returned.has(f.item));
        const active = this.list[this.i];
        // Filtered entries outside this batch still need server validation.
        for (const f of faces) {
          if (this.filtered && this.deferred.has(f)) this.filtered.push(f);
          else this.list.push(f);
        }
        if (active) this.progress();
        else if (!this.busy) this.show();
      };
      layer(el, () => this.close());
      el.innerHTML = `<div class="qz-top">${reviewBack('header', true)}<b>${continuous ? t(mode === 'name' ? 'Benennen' : 'Bestätigen') : mode === 'name' ? t('Schnell benennen') : t('Schnell bestätigen')}${this.person ? `: ${esc(this.person.name)}` : ''}</b><span class="qz-prog"></span>${Busy.mark()}
        <button type="button" class="btn ghost icon qz-x" data-q="close" title="${t('Schließen')} (Esc)">${icon('x')}</button></div>
        <div class="qz-body">${loading()}</div>`;
      document.body.appendChild(el);
      document.body.classList.add('locked');
      el.addEventListener('click', (e) => this.onClick(e));
      this.keyFn = (e) => this.onKey(e);
      addEventListener('keydown', this.keyFn, true);
      this.resizeFn = () => this.place();
      addEventListener('resize', this.resizeFn);
      await this.round();
    },

    close(quiet = false) {
      if (!this.el) return;
      this.stopVideo();
      for (const v of $$('video.qz-still', this.el)) releaseVideo(v);
      this.el.remove();
      this.el = null;
      document.body.classList.remove('locked');
      this.sid++;
      removeEventListener('keydown', this.keyFn, true);
      removeEventListener('resize', this.resizeFn);
      const changed = this.done.length || this.turned || !!this.filtered;
      this.filtered = null;
      if (!quiet) this.queue.then(() => {
        Quick.refreshFaces(); // also after Undo or closing an empty follow-up round
        if (changed) { scheduleReload(); loadPeople().catch(() => {}); }
      });
      this.done = [];
      this.turned = false;
    },

    async nextBatch() {
      const available = (f) => !S.leaving.has(f.item);
      if (!this.filtered) {
        const url = `/api/faces/quiz?mode=${this.mode}&n=12${this.person ? `&person=${encodeURIComponent(this.person.id)}` : ''}`;
        const res = await reviewRead(() => api(url));
        return { faces: (res.faces || []).filter(available) };
      }
      const remaining = this.filtered;
      while (remaining.length && this.filtered === remaining) {
        const batch = remaining.slice(0, this.continuous ? 24 : 12);
        const url = `/api/faces/quiz/list?mode=${this.mode}`;
        const res = await reviewRead(() => post(url, batch));
        // A trash notification may have shortened this batch during the lookup.
        const live = new Set();
        for (const f of batch) {
          const index = remaining.indexOf(f);
          if (index < 0) continue;
          remaining.splice(index, 1);
          live.add(f.item);
        }
        res.faces = res.faces.filter((f) => available(f) && live.has(f.item));
        if (res.faces.length) return res; // stale entries may have all gone away
      }
      return { faces: [] };
    },

    // a new round: the filtered selection or the server's best questions
    async round() {
      const body = $('.qz-body', this.el), sid = this.sid;
      this.list = [];
      this.trashed = [];
      this.deferred = new WeakSet();
      this.i = 0;
      this.done = [];
      body.innerHTML = loading();
      $('[data-back]', this.el).disabled = true;
      await this.queue; // the answers given first: their faces are not asked again
      if (!this.el || sid !== this.sid) return;
      const res = await this.nextBatch().catch((e) => ({ error: e.message }));
      if (!this.el || sid !== this.sid) return;
      if (res.error) { body.innerHTML = `<div class="empty"><h2>${t('Fehler: {e}', { e: esc(String(res.error).replace(/^\d{3} /, '')) })}</h2></div>`; return; }
      this.list = res.faces || [];
      this.suggs = new Map(); // the answers of the last round changed what faces look like
      if (!this.list.length) { this.end(true); return; }
      this.show();
    },

    // Append short, freshly checked batches to one continuous history.
    // Back and the progress indicator span the entire filtered selection.
    async extend() {
      const sid = this.sid, body = $('.qz-body', this.el);
      this.busy = true;
      body.innerHTML = loading();
      await this.queue;
      if (sid !== this.sid) return;
      const res = await this.nextBatch().catch((e) => ({ error: e.message }));
      if (sid !== this.sid) return;
      this.busy = false;
      if (res.error) {
        body.innerHTML = `<div class="empty"><p>${esc(t('Nicht erreichbar'))}</p><button class="btn" data-retry>${t('Erneut versuchen')}</button></div>`;
        $('[data-retry]', body).onclick = () => this.extend();
        return;
      }
      this.list.push(...res.faces);
      this.show();
    },

    progress() {
      const total = this.list.length + (this.continuous ? this.filtered.length : 0);
      $('.qz-prog', this.el).textContent = `${num(this.i + 1)} / ${num(total)}`;
    },

    removeTrashed(gone) {
      const current = this.list[this.i];
      this.trashed.push(...this.list.slice(this.i).filter((f) => gone.has(f.item)));
      if (this.filtered) {
        for (let i = this.filtered.length - 1; i >= 0; i--) {
          if (gone.has(this.filtered[i].item)) {
            this.deferred.add(this.filtered[i]);
            this.trashed.push(...this.filtered.splice(i, 1));
          }
        }
        if (current && this.continuous) this.progress();
      }
      if (!this.list.some((f) => gone.has(f.item))) return false;
      this.i -= this.list.slice(0, this.i).filter((f) => gone.has(f.item)).length;
      this.list = this.list.filter((f) => !gone.has(f.item));
      this.done = this.done.filter((d) => !gone.has(d.f.item));
      for (const d of this.done) d.i = this.list.indexOf(d.f);
      this.updateBack();
      if (!current) return false;
      if (gone.has(current.item)) { this.show(); return true; }
      this.progress();
      return false;
    },

    show() {
      const f = this.list[this.i];
      this.stopVideo(); // the face before played its video
      for (const v of $$('video.qz-still', this.el)) releaseVideo(v);
      if (!f && this.continuous && this.filtered.length) { this.extend(); return; }
      if (!f) { this.finish(); return; }
      this.progress();
      const body = $('.qz-body', this.el);
      const info = this.mode === 'name'
        ? `<div class="qz-q">${t('Wer ist das?')}</div><div class="qz-sub">${f.photos > 1 ? t('Gilt für die ganze Gruppe ({n}), noch nicht bestätigt', { n: pl(f.photos, '{n} Foto', '{n} Fotos') }) : ''}</div>`
        : `<div class="qz-q">${t('Ist das {name}?', { name: `<b>${esc(f.name)}</b>` })}</div>`;
      const it = S.byId.get(f.item);
      const when = [it && fmtLong(it.t), it && !it.ap && fmtTime(it.t), it?.p, f.video && `${t('Video')} ${fmtDur(f.t || 0)}`].filter(Boolean).map(esc).join(' · ');
      body.innerHTML = `<div class="qz-crop"><div class="qz-pan"><img alt="" draggable="false"><div class="qz-box"></div></div><div class="qz-when">${when}
          <div class="qz-scores"><span>${t('Erkennung')} <b>${scoreText(f.detection)}</b></span><span>${t('Ähnlichkeit')} <b>${scoreText(f.match)}</b></span></div></div>
        ${reviewTab(f.item)}
        <button type="button" class="qz-play" data-q="play" ${f.video ? '' : 'disabled'} title="${t('Video ab hier abspielen')} (P)">${icon('play')}</button>
        <button type="button" class="qz-zoom" data-q="zoom"></button></div>${info}<div class="qz-acts"></div>`;
      this.fz = null; // zoomed by hand: none yet
      this.zoomBtn();
      const img = $('.qz-crop img', body);
      const ahead = () => {
        if (!img.isConnected) return;
        const next = this.list[this.i + 1];
        if (next) warmImage(next.video ? frameURL(next) : largeURL({ id: next.item, v: next.v }));
      };
      // the frame not made (the video's file out of reach for the moment, ffmpeg failed): the
      // video itself, standing at the face's moment
      if (f.video) {
        img.onload = ahead;
        img.onerror = () => { if (img.isConnected) this.still(f); };
        img.src = frameURL(f);
      } else {
        const source = { id: f.item, v: f.v };
        progressive(img, thumbURL(source), largeURL(source), ahead);
      }
      this.bindSwipe($('.qz-crop', body));
      if (this.mode === 'name') {
        this.namePicker(f, true);
        for (const g of this.list.slice(this.i + 1, this.i + 3)) this.suggest(g); // ready when they come
      } else {
        this.approveActs(f);
        this.suggest(f); // the names behind "Jemand anders …" ready when asked for
        this.updateBack();
      }
    },

    // the photo zoomed so the face is about 40 % of the frame's height, in its middle; or the whole
    // photo (this.whole, kept for the round)
    place() {
      const f = this.list[this.i], crop = $('.qz-crop', this.el);
      if (!f || !crop) return;
      this.freeZoom(null); // a new size: as placed
      const cw = crop.clientWidth, ch = crop.clientHeight, a = f.aspect || 1;
      let iw, left, top;
      if (this.whole) {
        iw = Math.min(cw, ch * a);
        left = (cw - iw) / 2;
        top = (ch - iw / a) / 2;
      } else {
        iw = clamp(Math.min((0.4 * ch) / (f.h / a), (0.4 * cw) / f.w), cw * 0.5, cw * 14);
        left = cw / 2 - (f.x + f.w / 2) * iw;
        top = ch / 2 - (f.y + f.h / 2) * (iw / a);
      }
      const ih = iw / a;
      const img = $('img', crop), box = $('.qz-box', crop);
      for (const m of [img, ...$$('video', crop)]) Object.assign(m.style, { width: `${iw}px`, height: `${ih}px`, left: `${left}px`, top: `${top}px` });
      Object.assign(box.style, { width: `${f.w * iw}px`, height: `${f.h * ih}px`, left: `${left + f.x * iw}px`, top: `${top + f.y * ih}px` });
    },

    // the name it has (yes), the other person it is most alike (no, it is that one) and somebody
    // else (no, then the names to choose from); a face of the person on each
    approveActs(f) {
      const cover = new Map();
      for (const p of namedPeople()) if (!(cover.get(p.name)?.count >= p.count)) cover.set(p.name, p);
      const alt = f.alt && f.alt !== f.name && cover.has(f.alt) ? f.alt : '';
      const pic = (n) => { const p = cover.get(n); return p?.cover ? `<img src="${faceURL(p.cover.item, p.cover.idx)}" alt="">` : ''; };
      const altTitle = alt ? t('Nein, das ist {name}', { name: alt }) + ' (A)' : t('Keine Alternative');
      $('.qz-acts', this.el).innerHTML = `<div class="qz-yesno">
          <button type="button" class="qz-alt" data-q="alt" ${alt ? '' : 'disabled'} title="${esc(altTitle)}">${pic(alt) || icon('user')}<span>${esc(alt || altTitle)}</span></button>
          <button type="button" class="qz-yes" data-q="yes" title="${esc(t('Ja, das ist {name}', { name: f.name }))} (J, Enter, →)">${pic(f.name) || icon('check')}<span>${esc(f.name)}</span></button></div>
        ${this.actions(f, cover.size)}`;
      this.place();
    },

    // Keep each action under the same finger throughout a round, including
    // the name picker after rejecting a suggestion.
    actions(f, hasNames, picking = false) {
      const naming = this.mode === 'name';
      const unknown = naming ? t('Unbekannt: keine der Personen mit Namen (die ganze Gruppe)') : t('Keine der Personen mit Namen');
      const skip = picking && !naming ? t('Weiter') : t('Überspringen');
      return `<div class="qz-more">
        ${reviewBack('actions', true)}
        <button type="button" class="qz-rot" data-q="rotate" ${f.video || !Account.can('admin') ? 'disabled' : ''} title="${t('Im Uhrzeigersinn drehen')} (R)">${icon('rotate')}</button>
        <button type="button" data-q="noface" title="${t('Kein Gesicht')}">${icon('face-x')}<span>${t('Kein Gesicht')}</span></button>
        ${naming ? `<button type="button" data-q="hide" title="${t('Ausblenden')}">${icon('eye-off')}<span>${t('Ausblenden')}</span></button>` : ''}
        <button type="button" data-q="nonenamed" ${hasNames ? '' : 'disabled'} title="${unknown}">${icon('user-q')}<span>${t('Unbekannt')}</span></button>
        ${naming ? '' : `<button type="button" class="qz-no" data-q="no" ${picking ? 'disabled' : ''} title="${t('Jemand anders')} (N, ←)">${icon('user')}<span>${t('Jemand anders …')}</span></button>`}
        <button type="button" data-q="skip" title="${skip}">${icon('right')}<span>${skip}</span></button>
      </div>`;
    },

    // admins: the photo turned clockwise, its faces looked for again (a face lying sideways)
    async rotate(f) {
      if (this.busy || !f || f.video || !Account.can('admin')) return;
      const crop = $('.qz-crop', this.el);
      crop?.classList.add('turning');
      const r = await this.send(() => post(`/api/face/${f.item}/${f.idx}/rotate`, { deg: 90 }));
      crop?.classList.remove('turning');
      if (!r || this.list[this.i] !== f) return;
      if (!r.ok) { toast(t('Fehler: {e}', { e: String(r.error || '') })); return; }
      this.turned = true; // the gallery shows the turned photo once the round is closed
      if (!r.found) { toast(t('Gedreht: dort jetzt kein Gesicht mehr gefunden')); this.stats.skipped++; this.next(); return; }
      this.suggs?.delete(`${f.item}/${f.idx}`); // the face looks different now
      Object.assign(f, { detection: null, match: null }, r.face); // found again, maybe under another number
      this.suggs?.delete(`${f.item}/${f.idx}`);
      this.show();
    },

    // no, it is the other person offered: "no" to the name shown and that name, one step
    altAnswer(f) {
      if (this.busy || !f?.alt) return;
      this.reject(f, false);
      this.answerName(f, f.alt, false);
    },

    // names to choose from: the people the face looks like first, then the recent ones; a name
    // can be typed too
    async namePicker(f, group, not = '') {
      const acts = $('.qz-acts', this.el);
      const named = namedPeople();
      const names = [...new Set(named.map((p) => p.name))].sort((a, b) => a.localeCompare(b));
      const cover = new Map();
      for (const p of named) if (!(cover.get(p.name)?.count >= p.count)) cover.set(p.name, p);
      const chip = (n) => { const p = cover.get(n); return `<button type="button" class="qz-chip" data-name="${esc(n)}">${p?.cover ? `<img src="${faceURL(p.cover.item, p.cover.idx)}" alt="">` : ''}<span>${esc(n)}</span></button>`; };
      // the names once the suggestions are there (asked for ahead): drawn once, they do not
      // change their order under a finger about to tap one
      const top = (sugg) => [...new Set([...sugg, ...store.get('recent-names', [])])].filter((n) => cover.has(n) && n !== not).slice(0, 8);
      const fill = (sugg) => {
        const row = $('.qz-chips', acts);
        if (!row || row.dataset.done) return;
        row.dataset.done = '1';
        // approving: the other person offered on the left button first, as it was offered
        row.innerHTML = top(f.alt ? [f.alt, ...sugg] : sugg).map(chip).join('');
      };
      const draw = () => {
        // the names in one row that scrolls sideways, the typed name below, the other answers as
        // a row of equal buttons
        acts.innerHTML = `<div class="qz-chips"></div>
          <form class="qz-form"><input class="qz-name" list="qzNames" placeholder="${t('Name eingeben …')}" autocomplete="off" enterkeyhint="done"><datalist id="qzNames">${names.map((n) => `<option value="${esc(n)}">`).join('')}</datalist><button class="btn primary" disabled title="Enter">${icon('check')}</button></form>
          ${this.actions(f, cover.size, true)}`;
        const form = $('.qz-form', acts), inp = $('.qz-name', acts), row = $('.qz-chips', acts);
        // a mouse wheel scrolls the names sideways
        if (row) {
          row.onwheel = (e) => {
            if (Math.abs(e.deltaY) <= Math.abs(e.deltaX)) return;
            const end = row.scrollWidth - row.clientWidth;
            const px = e.deltaY * (e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? row.clientWidth : 1); // lines, pages
            if ((px > 0 && row.scrollLeft < end - 1) || (px < 0 && row.scrollLeft > 0)) { e.preventDefault(); row.scrollLeft += px; } // at an end: the page scrolls
          };
        }
        inp.oninput = () => { $('button', form).disabled = !inp.value.trim(); };
        form.onsubmit = (e) => { e.preventDefault(); const n = inp.value.trim(); if (n) this.answerName(f, n, group); };
        this.place();
        if (!isTouch) inp.focus();
      };
      draw();
      this.updateBack();
      const row = $('.qz-chips', acts);
      if (!cover.size) return;
      const late = setTimeout(() => fill([]), 2500); // the server slow: the recent names
      const sugg = await this.suggest(f);
      clearTimeout(late);
      if (row.isConnected) fill(sugg);
    },

    // the people a face looks like (names), asked for once per face: the next faces of the round
    // are asked for ahead, so their names are there when they are shown
    suggest(f) {
      const k = `${f.item}/${f.idx}`;
      this.suggs ||= new Map();
      if (!this.suggs.has(k)) {
        this.suggs.set(k, api(`/api/face/${f.item}/${f.idx}/suggest`, { quiet: true })
          .then((r) => { const a = r?.suggestions || r || []; return Array.isArray(a) ? a.map((s) => s.name) : []; })
          .catch(() => { this.suggs.delete(k); return []; }));
        if (this.suggs.size > 200) this.suggs.delete(this.suggs.keys().next().value);
      }
      return this.suggs.get(k);
    },

    // the whole photo or the face zoomed, for the rest of the round; zoomed by hand: back to
    // how it was placed
    // a face of a video: the video played from a second before the face's frame, in place of the
    // frame (zooming and moving it as the frame); again: the frame back
    play(f) {
      const crop = $('.qz-crop', this.el);
      if (!f?.video || !crop) return;
      if (this.stopVideo()) return;
      const pan = $('.qz-pan', crop), img = $('img', pan), v = document.createElement('video');
      v.className = 'qz-vid';
      v.playsInline = true;
      v.preload = 'auto';
      v.style.cssText = img.style.cssText;
      pan.insertBefore(v, img.nextSibling);
      crop.classList.add('playing');
      const b = $('.qz-play', crop);
      b.innerHTML = icon('pause');
      b.title = `${t('Zurück zum Bild')} (P)`;
      v.onloadedmetadata = () => { v.currentTime = Math.max(0, (f.t || 0) - 1); };
      v.onended = () => this.stopVideo();
      videoSource(v, f.item, S.byId.get(f.item));
      v.play().catch(() => {});
    },
    // in place of a frame that did not come: the video, standing at the face's moment
    still(f) {
      const crop = $('.qz-crop', this.el), pan = crop && $('.qz-pan', crop);
      if (!pan || $('video.qz-still', pan)) return;
      const img = $('img', pan), v = document.createElement('video');
      v.className = 'qz-still';
      v.playsInline = true;
      v.muted = true;
      v.preload = 'auto';
      v.style.cssText = img.style.cssText;
      pan.insertBefore(v, img.nextSibling);
      v.onloadedmetadata = () => { v.currentTime = Math.min(f.t || 0, Math.max(0, (v.duration || 0) - 0.1)); };
      videoSource(v, f.item, S.byId.get(f.item), false);
    },
    // the video of play() stopped, the frame shown again; false when none played
    stopVideo() {
      const crop = this.el && $('.qz-crop', this.el), v = crop && $('video.qz-vid', crop);
      if (!v) return false;
      releaseVideo(v);
      v.remove();
      crop.classList.remove('playing');
      const b = $('.qz-play', crop);
      if (b) { b.innerHTML = icon('play'); b.title = `${t('Video ab hier abspielen')} (P)`; }
      return true;
    },

    zoom() {
      if (this.fz) { this.freeZoom(null); return; }
      this.whole = !this.whole;
      this.zoomBtn();
      this.place();
    },
    // the button on the picture: zoomed by hand it puts the picture back, else it switches
    // between the face and the whole photo
    zoomBtn() {
      const b = $('.qz-zoom', this.el);
      if (!b) return;
      const ic = this.fz ? 'recenter' : this.whole ? 'zoom-in' : 'zoom-out';
      b.title = `${this.fz ? t('Zurücksetzen') : this.whole ? t('Gesicht vergrößern') : t('Ganzes Foto')} (V)`;
      if (b.dataset.ic !== ic) { b.dataset.ic = ic; b.innerHTML = icon(ic); }
    },
    // zoomed by hand ({ s, x, y }: scale and shift of the placed picture; null: as placed)
    freeZoom(z) {
      const crop = $('.qz-crop', this.el), pan = crop && $('.qz-pan', crop);
      if (z && Math.abs(z.s - 1) < 0.02 && Math.abs(z.x) < 2 && Math.abs(z.y) < 2) z = null;
      this.fz = z;
      if (pan) pan.style.transform = z ? `translate(${z.x}px, ${z.y}px) scale(${z.s})` : '';
      crop?.classList.toggle('free', !!z);
      this.zoomBtn();
    },
    // zooms by hand around a point of the frame (cx, cy: relative to it)
    zoomAround(cx, cy, ns) {
      const z = this.fz || { s: 1, x: 0, y: 0 };
      ns = clamp(ns, 1, 8);
      const k = ns / z.s;
      this.freeZoom({ s: ns, x: cx - (cx - z.x) * k, y: cy - (cy - z.y) * k });
    },

    onClick(e) {
      if (e.target.closest('button:disabled')) return;
      if (e.target.closest('[data-q="zoom"]')) { this.zoom(); return; }
      if (this.busy && !e.target.closest('[data-q="close"]')) return; // an answer is being saved
      const n = e.target.closest('[data-name]')?.dataset.name;
      const f = this.list[this.i];
      if (n && f) { this.answerName(f, n, this.mode === 'name'); return; }
      const q = e.target.closest('[data-q]')?.dataset.q;
      if (!q) return;
      if (q === 'close') this.close();
      else if (q === 'yes') this.approve(f);
      else if (q === 'no') this.reject(f);
      else if (q === 'alt') this.altAnswer(f);
      else if (q === 'skip') this.skip();
      else if (q === 'back') this.back();
      else if (q === 'rotate') this.rotate(f);
      else if (q === 'play') this.play(f);
      else if (q === 'noface') this.label(f, '-', false, 'named');
      else if (q === 'hide') this.label(f, '~', false, 'named');
      else if (q === 'nonenamed') this.noneNamed(f);
      else if (q === 'again') this.round();
      else if (q === 'rematch') this.rematch(e.target.closest('button'));
    },

    onKey(e) {
      if (!this.el) return;
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); this.close(); return; }
      if (isTyping(e.target)) return;
      const f = this.list[this.i];
      const k = e.key.toLowerCase();
      e.stopPropagation(); // the viewer and the gallery below get no keys
      if (k === 'v' && f) { e.preventDefault(); this.zoom(); return; }
      if (k === 'p' && f?.video) { e.preventDefault(); this.play(f); return; }
      if (this.busy) return;
      if (k === 'enter' && e.target.closest?.('.quiz button, .review-tab')) return;
      if (!f) { if (k === 'backspace' || k === 'z') { e.preventDefault(); this.back(); } return; } // the end: back to the last answer
      if (this.mode === 'approve' && $('.qz-yesno', this.el)) {
        if (k === 'j' || k === 'y' || k === 'enter' || k === 'arrowright') { e.preventDefault(); this.approve(f); }
        else if (k === 'n' || k === 'arrowleft') { e.preventDefault(); this.reject(f); }
        else if (k === 'a') { e.preventDefault(); $('[data-q="alt"]', this.el).click(); }
        else if (k === 's' || k === 'arrowdown') { e.preventDefault(); this.skip(); }
      }
      if (k === 'backspace' || k === 'z') { e.preventDefault(); this.back(); }
      if (k === 'r' && f && !f.video && Account.can('admin')) { e.preventDefault(); this.rotate(f); }
    },

    // the picture by hand: two fingers zoom, one moves it once zoomed, the wheel zooms; a swipe
    // while not zoomed by hand answers (approving: right yes, left no)
    bindSwipe(crop) {
      const pts = new Map();
      let st = null, pinch = null, multi = false;
      const at = (e) => { const r = crop.getBoundingClientRect(); return { x: e.clientX - r.left, y: e.clientY - r.top }; };
      const two = () => {
        const [a, b] = [...pts.values()];
        return { d: Math.hypot(a.x - b.x, a.y - b.y) || 1, cx: (a.x + b.x) / 2, cy: (a.y + b.y) / 2 };
      };
      crop.onpointerdown = (e) => {
        if (e.target.closest('button, a')) return;
        pts.set(e.pointerId, at(e));
        crop.setPointerCapture?.(e.pointerId);
        if (pts.size === 2) {
          multi = true;
          const g = two(), z = this.fz || { s: 1, x: 0, y: 0 };
          pinch = { ...g, s: z.s, x: z.x, y: z.y };
        } else if (pts.size === 1) {
          multi = false;
          const p = at(e), z = this.fz || { s: 1, x: 0, y: 0 };
          st = { px: p.x, py: p.y, zx: z.x, zy: z.y };
        }
      };
      crop.onpointermove = (e) => {
        if (!pts.has(e.pointerId)) return;
        pts.set(e.pointerId, at(e));
        if (pinch && pts.size >= 2) {
          const g = two(), ns = clamp(pinch.s * g.d / pinch.d, 1, 8), k = ns / pinch.s;
          // the point under the fingers stays under them, and follows them
          this.freeZoom({ s: ns, x: g.cx - (pinch.cx - pinch.x) * k, y: g.cy - (pinch.cy - pinch.y) * k });
        } else if (st && this.fz && pts.size === 1) {
          const p = at(e);
          this.freeZoom({ ...this.fz, x: st.zx + p.x - st.px, y: st.zy + p.y - st.py });
        }
      };
      const up = (e) => {
        if (!pts.has(e.pointerId)) return;
        const p = at(e);
        pts.delete(e.pointerId);
        if (pts.size === 1) { // one finger of the pinch lifted: the other one moves on
          pinch = null;
          const [q] = [...pts.values()], z = this.fz || { s: 1, x: 0, y: 0 };
          st = { px: q.x, py: q.y, zx: z.x, zy: z.y };
          return;
        }
        if (pts.size) return;
        const s0 = st;
        st = pinch = null;
        if (e.type !== 'pointerup' || multi || this.fz || !s0) return;
        if (this.busy || this.mode !== 'approve' || !$('.qz-yesno', this.el)) return;
        const dx = p.x - s0.px, dy = p.y - s0.py;
        if (Math.abs(dx) < 70 || Math.abs(dy) > Math.abs(dx)) return;
        const f = this.list[this.i];
        if (dx > 0) this.approve(f); else this.reject(f);
      };
      crop.onpointerup = up;
      crop.onpointercancel = up;
      crop.onwheel = (e) => {
        e.preventDefault();
        const p = at(e), z = this.fz || { s: 1 };
        this.zoomAround(p.x, p.y, z.s * Math.exp(-e.deltaY * (e.deltaMode === 1 ? 0.05 : 0.0022)));
      };
      crop.ondblclick = (e) => { // a mouse: twice zooms in there, or back
        if (e.target.closest('button, a')) return;
        const p = at(e);
        if (this.fz) this.freeZoom(null); else this.zoomAround(p.x, p.y, 2.5);
      };
    },

    // one answer at a time; null when it failed or the round was closed meanwhile
    async send(fn) {
      if (this.busy) return null;
      this.busy = true;
      const sid = this.sid;
      try {
        const res = await fn();
        return sid === this.sid ? res : null;
      } catch (e) {
        if (sid === this.sid) toast(t('Fehler: {e}', { e: String(e.message || e).replace(/^\d{3} /, '') }));
        return null;
      } finally { if (sid === this.sid) this.busy = false; }
    },

    // An answer goes to the server in the background, after the ones before it: the next face
    // is there at once (saving can take seconds on a small machine while it groups faces).
    // Going back waits for them. An answer that failed says so and is taken back out (undo).
    later(fn, undo) {
      const sid = this.sid;
      if (this.pending++ === 0) addEventListener('beforeunload', this.leaving);
      const p = this.queue.then(fn).catch((e) => {
        if (sid === this.sid) undo(); // the round's list; a round closed meanwhile has none
        toast(t('Nicht gespeichert: {e}', { e: String(e.message || e).replace(/^\d{3} /, '') }));
      }).finally(() => { if (--this.pending === 0) removeEventListener('beforeunload', this.leaving); });
      this.queue = p;
      return p;
    },
    leaving(e) { e.preventDefault(); },
    // the round done: its summary once every answer is saved (a failed one is not counted)
    async finish() {
      const sid = this.sid;
      this.end(false, !!this.pending);
      if (!this.pending) return;
      const list = this.list;
      await this.queue;
      if (sid === this.sid && this.el && list === this.list && $('.qz-end', this.el) && !this.busy)
        this.end(); // reconcile failures without blocking the summary
    },
    // the undo of an answer given right after "no" goes with the "no"; when that one failed and
    // is out of the list, the answer becomes a step of its own
    joined(prev, labels, stat, sid) {
      if (sid !== this.sid || !this.list.includes(prev.f)) return;
      if (this.done.includes(prev)) { prev.labels2 = labels; return; }
      const at = this.done.findIndex((d) => d.i > prev.i); // in its place among the answers
      this.done.splice(at < 0 ? this.done.length : at, 0, { f: prev.f, i: prev.i, labels, stat });
      this.updateBack();
    },
    // an answer taken back out of the round's list
    drop(d, counted = true) {
      const k = this.done.indexOf(d);
      if (k >= 0) this.done.splice(k, 1);
      this.updateBack();
      if (counted) this.stats[d.stat] = Math.max(0, this.stats[d.stat] - 1);
    },

    // yes: the face gets the name shown (approved by it), whoever it is grouped with meanwhile
    approve(f) {
      if (this.busy) return; // going back waits for the answers before
      const d = { f, i: this.i, stat: 'approved' };
      this.done.push(d);
      this.stats.approved++;
      this.later(() => post(`/api/face/${f.item}/${f.idx}`, { name: f.name }).then((r) => { d.labels = r.undo; }), () => this.drop(d));
      this.next();
    },

    // not this person: said so, then the right name can be given (or not)
    reject(f, pick = true) {
      if (this.busy) return;
      const d = { f, i: this.i, stat: 'rejected' };
      this.done.push(d);
      this.stats.rejected++;
      this.later(() => post(`/api/face/${f.item}/${f.idx}`, { not: f.name }).then((r) => { d.labels = r.undo; }), () => this.drop(d)); // the name shown
      if (!pick) return;
      $('.qz-q', this.el).innerHTML = t('Wer ist das dann?');
      this.namePicker(f, false, f.name); // not the name it was said not to be
    },

    // none of the people named now (naming: the whole group, as a name would)
    noneNamed(f) {
      if (this.busy) return;
      const body = { noneNamed: true, group: this.mode === 'name' };
      const prev = this.done[this.done.length - 1];
      if (this.mode === 'approve' && prev?.f === f && prev.stat === 'rejected') { // with its "no"
        const sid = this.sid;
        this.later(() => post(`/api/face/${f.item}/${f.idx}`, body).then((r) => this.joined(prev, r.undo, 'skipped', sid)), () => {});
      } else {
        const d = { f, i: this.i, stat: 'skipped' };
        this.done.push(d);
        this.later(() => post(`/api/face/${f.item}/${f.idx}`, body).then((r) => { d.labels = r.undo; }), () => this.drop(d, false));
      }
      this.next();
    },

    answerName(f, name, group) {
      if (this.busy) return;
      store.set('recent-names', [name, ...store.get('recent-names', []).filter((n) => n !== name)].slice(0, 12));
      this.label(f, name, group, 'named');
    },

    label(f, name, group, stat) {
      if (this.busy) return;
      // the name offered on the next faces right away; again once saved (the server's list of
      // names waiting for grouping, read meanwhile, may not have had it yet)
      pendingName(name, f.item, f.idx);
      const real = !['-', '~'].includes(name) && !name.startsWith('!'); // a name, not "no face" or "hide"
      const u = unsaved.get(name) || { n: 0, cover: { item: f.item, idx: f.idx } };
      if (real) { u.n++; unsaved.set(name, u); }
      // saved or failed: no longer kept by hand; a failed one goes once the server is asked again
      const saved = (ok) => {
        if (!real) return;
        if (--u.n === 0 && unsaved.get(name) === u) unsaved.delete(name);
        if (!ok) syncPending();
      };
      const send = () => post(`/api/face/${f.item}/${f.idx}`, { name, group }).then((r) => { saved(true); return r; }, (e) => { saved(false); throw e; });
      // after "no" in approving: one step together with it (back undoes both)
      const prev = this.done[this.done.length - 1];
      if (this.mode === 'approve' && prev?.f === f && prev.stat === 'rejected') {
        prev.named2 = true; // counted as named: back takes it off again
        this.stats.named++;
        const sid = this.sid;
        this.later(() => send().then((r) => { this.joined(prev, r.undo, 'named', sid); pendingName(name, f.item, f.idx); }),
          () => { prev.named2 = false; this.stats.named = Math.max(0, this.stats.named - 1); });
      } else {
        const d = { f, i: this.i, stat };
        this.done.push(d);
        this.stats[stat]++;
        this.later(() => send().then((r) => { d.labels = r.undo; d.hints = r.hints; pendingName(name, f.item, f.idx); }), () => this.drop(d));
      }
      this.next();
    },

    updateBack() {
      if (this.el) for (const b of $$('[data-back]', this.el)) b.disabled = !this.done.length;
    },

    skip() {
      if (this.busy) return;
      const f = this.list[this.i];
      // After choosing “no”, skipping the name is part of that same
      // answer. A plain skip is its own step with nothing to undo.
      if (this.done.at(-1)?.f !== f) {
        this.done.push({ f, i: this.i, stat: 'skipped' });
        this.stats.skipped++;
      }
      this.next();
    },

    next() {
      this.i++;
      this.show();
    },

    // the last answer undone, its face shown again
    async back() {
      if (this.busy) return;
      const sid = this.sid;
      this.busy = true; // the answers on their way first: what they undo is known then
      await this.queue;
      if (sid !== this.sid) return;
      this.busy = false;
      const d = this.done.pop();
      if (!d) return;
      const ok = await this.send(async () => {
        if (d.labels2) await post('/api/faces/labels', { labels: d.labels2 });
        if (d.labels) await post('/api/faces/labels', { labels: d.labels });
        if (d.hints) await post('/api/faces/hints', { hints: d.hints });
        if (d.approve) await post(`/api/faces/${d.f.item}/approve`, { undo: d.approve });
        if (d.labels || d.labels2) { // a name given just now may be gone again: not offered for this face
          clearTimeout(pendingT);
          await loadPeople().catch(() => {});
        }
        return true;
      });
      if (sid !== this.sid) { Quick.refreshFaces(); return; } // closed during Undo
      d.i = this.list.indexOf(d.f);
      if (d.i < 0) { this.updateBack(); return; }
      if (!ok) { this.done.push(d); return; }
      this.stats[d.stat] = Math.max(0, this.stats[d.stat] - 1);
      if (d.named2) this.stats.named = Math.max(0, this.stats.named - 1);
      this.i = d.i;
      this.show();
    },

    end(none = false, saving = false) {
      const s = this.stats;
      $('.qz-prog', this.el).textContent = '';
      const parts = [s.named && pl(s.named, '{n} benannt', '{n} benannt'), s.approved && pl(s.approved, '{n} bestätigt', '{n} bestätigt'),
        s.rejected && pl(s.rejected, '{n} abgelehnt', '{n} abgelehnt')].filter(Boolean);
      const admin = Account.can('admin');
      $('.qz-body', this.el).innerHTML = `<div class="qz-end">${icon(none ? 'check' : 'people')}
        <h2>${this.continuous ? t('Auswahl durchgesehen') : none ? (this.filtered ? t('Auswahl durchgesehen') : this.mode === 'name' ? t('Keine Gesichter zu benennen') : t('Nichts zu bestätigen')) : t('Runde fertig')}</h2>
        ${this.filtered && !this.continuous ? `<p>${t('Noch {n} in der Auswahl', { n: num(this.filtered.length) })}</p>` : ''}
        ${parts.length ? `<p>${parts.join(' · ')}</p>` : ''}
        ${!none && admin ? `<p class="qz-sub">${t('Mit „Neu zuordnen“ lernen die übrigen Gesichter aus den Antworten.')}</p>` : ''}
        <div class="qz-endacts">${this.continuous ? '' : `<button type="button" class="primary" data-q="again" ${none || this.filtered?.length === 0 ? 'disabled' : ''}>${icon('refresh')}<span>${t('Weitere Runde')}</span></button>`}
          ${admin ? `<button type="button" data-q="rematch" ${!none && (s.named || s.approved || s.rejected) ? '' : 'disabled'}>${icon('people')}<span>${t('Neu zuordnen')}</span></button>` : ''}
          <div class="qz-endrow">${reviewBack('end', true)}<button type="button" data-q="close">${icon('check')}<span>${t('Fertig')}</span></button></div></div></div>`;
      this.updateBack();
      if (!saving && !this.filtered) scheduleReload(); // the answers stay undoable (Zurück) until the next round
    },

    async rematch(btn) {
      btn.disabled = true;
      await this.queue; // with every answer of the round
      const res = await post('/api/faces/rematch', {}).catch((e) => ({ error: e.message }));
      if (res.error) { toast(t('Fehler: {e}', { e: String(res.error).replace(/^\d{3} /, '') })); btn.disabled = false; return; }
      toast(t('Namen werden im Hintergrund neu zugeordnet ({x})', { x: pl(res.n, '{n} Gesicht', '{n} Gesichter') }));
    },
  };

  // ---------------------------------------------------------------------------
  // quick rounds: a dozen decisions, one after the other, a few seconds each. The faces are
  // here, duplicates and the cleanup checks come from dupes.js and cleanup.js (admins). One
  // button with the same sign on the pages offers them all; the page "Schnellrunden" too.
  // ---------------------------------------------------------------------------
  const faceRec = () => !!(S.peopleInfo?.recognition ?? S.status?.faceRecognition);
  const faceDet = () => !!(S.peopleInfo?.detection ?? S.status?.faceDetection);
  // background jobs over the faces not approved: asked how many first, then started
  // (complete: also the photos whose faces are all approved one by one, offered as a second button)
  const bgJob = async (path, none, ask, started, unit) => {
    const fail = (e) => toast(t('Fehler: {e}', { e: String(e).replace(/^\d{3} /, '') }));
    const c = await api(path).catch((e) => ({ error: e.message }));
    if (c.error) { fail(c.error); return; }
    const more = (c.complete || 0) - c.n;
    if (!c.n && more <= 0) { toast(t(none)); return; }
    const start = (complete) => async () => {
      const res = await post(path, { complete }).catch((e) => ({ error: e.message }));
      if (res.error) { fail(res.error); return; }
      toast(t(started, { x: unit(res.n) }));
      setTimeout(() => { if (route.view === 'personen') rerender(); }, 3000);
    };
    const acts = [...(c.n ? [[t('Starten'), start(false)]] : []),
      ...(more > 0 ? [[t('Auch vollständig bestätigte (+{n})', { n: num(more) }), start(true)]] : [])];
    toast(t(ask, { x: unit(c.n) }), acts);
  };
  // the face jobs (admins): matching names anew and looking for faces again; below the quick
  // rounds in their menu (photos, people) and on the cleanup page
  const faceJobs = () => Account.can('admin') ? [
    // names of the faces not approved, matched anew against the approved faces (no search)
    ...(faceRec() ? [{ key: 'rematch', icon: 'people', label: t('Neu zuordnen'),
      run: () => bgJob('/api/faces/rematch', 'Keine Gesichter ohne Bestätigung',
        '{x} nicht bestätigt: Namen neu zuordnen?', 'Namen werden im Hintergrund neu zugeordnet ({x})', (n) => pl(n, '{n} Gesicht', '{n} Gesichter')) }] : []),
    // the faces of all photos not approved as a whole are looked for again
    ...(faceDet() ? [{ key: 'rethink', icon: 'refresh', label: t('Neu suchen'),
      run: () => bgJob('/api/faces/rethink', 'Alle Fotos sind bestätigt oder warten schon',
        '{x} nicht bestätigt: Gesichter neu suchen?', '{x} werden im Hintergrund neu durchsucht', (n) => pl(n, '{n} Foto', '{n} Fotos')) }] : []),
  ] : [];
  let faceCountRequest = 0;
  const Quick = {
    // One snapshot for both cards. An older response must not overwrite
    // a later one after an answer, Undo or background regrouping.
    async refreshFaces() {
      const cards = $$('#view [data-qn="name"], #view [data-qn="approve"]');
      if (!cards.length) return;
      const req = ++faceCountRequest;
      const counts = await api('/api/faces/quiz?counts=1', { quiet: true }).catch(() => null);
      if (req !== faceCountRequest || !counts) return;
      for (const el of cards) {
        const n = counts[el.dataset.qn];
        if (n == null) continue;
        el.textContent = n ? num(n) : '✓';
        el.classList.toggle('none', !n);
      }
    },
    list: [],
    // q: { key, order, icon, label, hint, route?, can(), run(), count?() -> Promise<number|null> }
    add(q) { this.list = [...this.list.filter((x) => x.key !== q.key), q].sort((a, b) => a.order - b.order); },
    avail() { return this.list.filter((q) => q.can()); },
    // extra: what comes below the rounds ({ head, entries }): the face jobs on photos and people
    extra() {
      const entries = ['fotos', 'personen'].includes(route.view) ? faceJobs() : [];
      return entries.length ? { head: t('Gesichter'), entries } : null;
    },
    menu(anchor) {
      const qs = this.avail();
      const x = this.extra();
      if (!qs.length && !x) { toast(t('Keine Schnellrunden verfügbar')); return; }
      menu(anchor, [{ head: t('Schnellrunden'), sub: t('Eins nach dem anderen, ein Dutzend auf einmal') },
        ...qs.map((q) => ({ icon: q.icon, label: t(q.label), run: q.run })),
        { icon: 'bolt', label: t('Alle Schnellrunden …'), run: () => { location.hash = '#/schnell'; } },
        ...(x ? [{ head: x.head }, ...x.entries] : [])]);
    },
    // the button for a page's tools ('' when there is nothing for this account)
    button() {
      const x = this.extra();
      return this.avail().length || x ? `<button class="btn sort-btn quick-btn" data-quick aria-haspopup="menu" title="${t('Schnellrunden')}">${icon('bolt')}${icon('down')}</button>` : '';
    },
    bind(root) { $('[data-quick]', root)?.addEventListener('click', (e) => Quick.menu(e.currentTarget)); },
    // a page drawn before the account, the faces or the status were known gets its button now
    refresh() {
      SK.refreshFaceTabs?.();
      if (['fotos', 'personen'].includes(route.view)) this.into($('#view'));
      // the page of all quick rounds: drawn anew when more became available
      if (route.view === 'schnell' && $('#view').dataset.qk !== this.avail().map((q) => q.key).join()) VIEWS.schnell($('#view'));
    },
    // into a page head: first of its tools
    into(view) {
      const tools = $('.head .tools', view);
      if (!tools || $('[data-quick]', tools)) return;
      tools.insertAdjacentHTML('afterbegin', this.button());
      this.bind(tools);
    },
  };
  Quick.add({ key: 'name', route: 'gesichterbenennen', order: 10, icon: 'tag', label: 'Schnell benennen', hint: 'Eine Frage pro Gruppe oder einzelnem Gesicht',
    can: () => Account.can('user') && faceRec(), run: () => Quiz.open('name') });
  Quick.add({ key: 'approve', route: 'gesichterbestaetigen', order: 20, icon: 'check', label: 'Schnell bestätigen', hint: 'Jedes erkannte Gesicht einzeln bestätigen oder richtigstellen',
    can: () => Account.can('user') && faceRec(), run: () => Quiz.open('approve') });

  VIEWS.schnell = (view) => {
    const qs = Quick.avail();
    view.dataset.qk = qs.map((q) => q.key).join();
    view.innerHTML = `<div class="head"><div><h1>${t('Schnellrunden')}</h1><div class="sub">${t('Offene Fragen · bis zu 12 pro Runde')}</div></div></div>
      ${qs.length ? `<div class="qk-list">${qs.map((q) => `${q.route ? '<div class="cl-card">' : ''}<button type="button" class="${q.route ? 'cl-card-main' : 'qk-card'}" data-qk="${esc(q.key)}">${icon(q.icon)}
        <span class="qk-text"><b>${esc(t(q.label))}</b><small>${esc(t(q.hint))}</small></span><em class="qk-n" data-qn="${esc(q.key)}"></em>${icon('right')}</button>
        ${q.route ? `<div class="cl-btns"><a class="btn" href="#/${q.route}">${icon('sliders')}${t('Alle anzeigen und filtern')}</a></div></div>` : ''}`).join('')}</div>`
        : `<div class="empty">${icon('bolt')}<h2>${t('Keine Schnellrunden verfügbar')}</h2><p>${Account.can('user') ? t('Sie kommen mit der Gesichtserkennung.') : t('Schnellrunden gehören zu einem Konto.')}</p></div>`}`;
    for (const b of $$('[data-qk]', view)) b.onclick = () => qs.find((q) => q.key === b.dataset.qk)?.run();
    Quick.refreshFaces();
    for (const q of qs) {
      const el = $(`[data-qn="${q.key}"]`, view);
      q.count?.().then((n) => {
        if (el && n != null) { el.textContent = n ? num(n) : '✓'; el.classList.toggle('none', !n); }
      }).catch(() => {});
    }
  };

  window.SK = {
    reviewTab, reviewTrash, reviewRestored, skipTrashed, reviewRead, facePercent, scoreText,
    t, LANG, S, VIEWS, Viewer, Gallery, Account, api, post, toast, esc, icon, $, $$, num, plural, pl, clamp, debounce, store,
    fmtLong, fmtTime, fmtMonth, faceURL, thumbURL, largeURL, progressive, warmImage, tileLayer, galleryView,
    DAMAGE, Quiz, Quick, reviewBack, faceJobs, NAV_PARENT, route: () => route, render, rerender, refreshGallery, galleryPage, scheduleRefresh, loadItems, loadPeople, scheduleReload, selectionChanged, endSelection, updateCounts, sheetGrip, phoneMQ, layer,
    fmtSize, fmtDay, placeNames, canonicalPlace, shown, isTyping, menu, pageSelection, pageSelActive: () => !!pageSel, loader, loading, Busy, ring, jobNote, pollStatus, WORK, workLabel,
  };

  // ---------------------------------------------------------------------------
  // start
  // ---------------------------------------------------------------------------
  window.skTranslate?.();
  $('#langBtn').innerHTML = `${icon('globe')}<span class="lbl">${LANG.toUpperCase()}</span>`;
  $('#langBtn').title = LANG === 'de' ? 'Sprache: Deutsch – switch to English' : 'Language: English – auf Deutsch wechseln';
  $('#langBtn').onclick = () => window.skSetLang?.(LANG === 'de' ? 'en' : 'de');

  (async () => {
    const initialItems = loadItems().catch((error) => error);
    S.config = await api('/api/config').catch(() => ({}));
    if ($('#navDocs')) $('#navDocs').hidden = !S.config.docs;
    if (S.config.title) {
      document.title = S.config.title;
      $('.brand span').textContent = S.config.title;
    }
    if (S.config.theme && (() => { try { return !localStorage.getItem('schuhkarton-theme'); } catch { return true; } })()) {
      Theme.mode = S.config.theme;
      Theme.apply();
    }
    await Account.load();
    const e = await initialItems;
    if (e) { $('#view').innerHTML = `<div class="empty"><h2>${t('Server nicht erreichbar')}</h2><p>${esc(e.message)}</p></div>`; }
    loadPeople().catch(() => {});
    onRoute();
    pollStatus();
  })();
})();
