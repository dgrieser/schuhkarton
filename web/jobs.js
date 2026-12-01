/* Schuhkarton — the background work in detail (admins): every job with its
   progress, why it stopped or waits, the files it failed on and why, and
   buttons to try them again. Linked from the background work panel in the
   sidebar. Loaded after app.js and admin.js; uses window.SK. */
'use strict';
(() => {
  const SK = window.SK;
  if (!SK) return;
  const { t, S, $, $$, esc, icon, api, post, toast, num, pl, LANG } = SK;
  const admin = () => SK.Account.can('admin');
  const loc = () => (LANG === 'en' ? 'en-GB' : 'de-DE');
  const when = (ts) => {
    if (!ts) return '';
    const d = new Date(ts * 1000), today = d.toDateString() === new Date().toDateString();
    return today ? d.toLocaleTimeString(loc(), { hour: '2-digit', minute: '2-digit' })
      : d.toLocaleString(loc(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
  };

  // the jobs with failures to look at: status prefix, label, shown when
  const JOBS = [
    ['ai', 'Beschreibungen', (s) => s.aiMode === 'on'],
    ['ocr', 'Texterkennung', (s) => s.ocrMode && s.ocrMode !== 'off'],
    ['speech', 'Spracherkennung', (s) => s.speechOn],
    ['check', 'Bilder prüfen', (s) => s.checkOn],
    ['xmp', 'In Dateien schreiben', (s) => s.xmpOn],
  ];
  const open = new Set(); // jobs whose failures are unfolded
  // job -> the failures kept ({ items: the newest 200, total, at: when loaded }); a failure
  // stays until the file is tried again, also once the job counts it as due
  const fails = {};
  const seen = {}; // job -> its counters when its failures were loaded (an open list: loaded anew when they change)
  // the kind of work in the background windows of a job (status windowWait)
  const WINDOW = { ai: 'ai', ocr: 'ocr', speech: 'speech', check: 'ai', xmp: 'metadata' };
  // a job waiting for its time window: until when ('' when it may run)
  const waitOf = (s, p) => {
    const job = WINDOW[p];
    if (s.windowWait && job in s.windowWait) {
      const at = s.windowWait[job];
      return at ? t('wartet bis {t}', { t: when(at) }) : t('wartet, kein Zeitfenster dafür');
    }
    return s.windowNext ? t('wartet bis {t}', { t: when(s.windowNext) }) : '';
  };

  const jobCard = (s, [p, label]) => {
    const done = s[`${p}Done`] || 0, todo = s[`${p}Todo`] || 0, fail = Math.max(s[`${p}Fail`] || 0, fails[p]?.total || 0);
    const err = s[`${p}Error`], paused = s[`${p}PausedUntil`];
    let state;
    if (err && !paused) state = `<span class="bad">${icon('warn')}<span>${esc(t('Angehalten'))}: ${esc(t(err))}</span></span>`;
    else if (done >= todo) state = `<span class="ok">${icon('check')}<span>${esc(t(todo ? 'Fertig' : 'Nichts zu tun'))}</span></span>`;
    else if (!paused && waitOf(s, p)) state = `<span class="note"><span>${esc(waitOf(s, p))}</span></span>`;
    else state = `<span class="note">${SK.jobNote({ ...s, [`${p}Fail`]: 0 }, p) || esc(t('Läuft'))}</span>`; // the failures: below
    const list = open.has(p) ? failList(p) : '';
    return `<section class="bg-job" data-job="${p}">
      <div class="bg-top">${SK.ring(todo ? done / todo : 1)}<b>${esc(t(label))}</b><span class="bg-n">${num(done)} / ${num(todo)}</span></div>
      <div class="bg-state">${state}</div>
      ${fail ? `<div class="bg-fail"><button type="button" class="link" data-fold="${p}" aria-expanded="${open.has(p)}">${icon('down', 'chev')}<span>${esc(pl(fail, '{n} fehlgeschlagen', '{n} fehlgeschlagen'))}</span></button>
        <button type="button" class="btn" data-retry-all="${p}">${icon('refresh')}<span>${esc(t('Alle erneut versuchen'))}</span></button></div>` : ''}
      ${list}</section>`;
  };
  const failList = (p) => {
    const f = fails[p];
    if (!f) return `<div class="bg-list">${SK.loading()}</div>`;
    if (!f.items.length) return `<div class="bg-list"><p class="faint">${esc(t('Nichts fehlgeschlagen'))}</p></div>`;
    return `<div class="bg-list">${f.items.map((x) => {
      const it = S.byId.get(x.id);
      const pic = it ? `<img loading="lazy" alt="" src="${SK.thumbURL(it)}">` : icon('photos');
      const why = x.detail === 'translation' ? `${t('Übersetzung')}: ${t(x.why)}` : t(x.why);
      const info = [x.album, x.at && t('fehlgeschlagen {t}', { t: when(x.at) }),
        x.stuck ? t('wird unter „Nicht lesbar“ erneut versucht') : x.next > Date.now() / 1000 ? t('neuer Versuch {t}', { t: when(x.next) }) : t('neuer Versuch beim nächsten Durchgang')].filter(Boolean).join(' · ');
      return `<div class="bg-row" data-id="${esc(x.id)}"><button type="button" class="bg-pic" data-open title="${esc(t('Im Betrachter öffnen'))}">${pic}</button>
        <div class="bg-txt"><b>${esc(x.name)}</b><span class="bad">${esc(why)}</span><small>${esc(info)}</small></div>
        ${x.stuck ? '' : `<button type="button" class="btn icon" data-retry title="${esc(t('Erneut versuchen'))}">${icon('refresh')}</button>`}</div>`;
    }).join('')}${f.total > f.items.length ? `<p class="faint">${esc(t('… und {n} weitere', { n: num(f.total - f.items.length) }))}</p>` : ''}</div>`;
  };
  const unreadCard = (s) => {
    const u = s.unreadable || [];
    if (!u.length) return '';
    return `<section class="bg-job"><div class="bg-top">${icon('warn')}<b>${esc(t('Nicht lesbar'))}</b><span class="bg-n">${esc(pl(u.length, '{n} Datei', '{n} Dateien'))}</span></div>
      <div class="bg-state"><span class="note">${esc(t('Das Netzlaufwerk hängt beim Lesen dieser Dateien. Sie werden ausgelassen, bis sie sich ändern. Jeder Versuch kann das Netzlaufwerk für einige Minuten anhalten.'))}</span></div>
      <div class="bg-list">${u.map((f) => `<div class="bg-row"><div class="bg-txt"><b>${esc(f.name)}</b><span class="bad">${esc(t(f.err || ''))}</span><small>${esc([f.at && t('zuletzt {t}', { t: when(f.at) }), f.aside ? t('ausgelassen') : t('wird später noch einmal versucht')].filter(Boolean).join(' · '))}</small></div>
        <button type="button" class="btn icon" data-unread="${esc(f.path || '')}" title="${esc(t('Erneut versuchen'))}">${icon('refresh')}</button></div>`).join('')}</div></section>`;
  };

  let timer = 0, gen = 0;
  SK.VIEWS.hintergrund = async (view) => {
    clearTimeout(timer);
    // still this page (the router reuses the view for the next page)
    const mine = ++gen;
    const here = () => mine === gen && SK.route().view === 'hintergrund' && view.isConnected;
    if (!admin()) { view.innerHTML = `<div class="empty">${icon('info')}<h2>${esc(t('Hintergrundarbeit'))}</h2><p>${esc(t('Nur für Admins.'))}</p></div>`; return; }
    const draw = () => {
      if (!here()) return;
      const s = S.status;
      if (!s) { view.innerHTML = SK.loading(); return; }
      const jobs = JOBS.filter(([, , on]) => on(s));
      const win = s.window ? t('Zeitfenster für Hintergrundarbeit: {w}', { w: s.window }) : t('Kein Zeitfenster: läuft jederzeit');
      view.innerHTML = `<div class="head"><div><h1>${esc(t('Hintergrundarbeit'))}</h1><div class="sub">${esc(win)}${s.windowNext ? ` · ${esc(t('weiter um {t}', { t: when(s.windowNext) }))}` : ''}</div></div></div>
        <div class="bg-jobs">${jobs.map((j) => jobCard(s, j)).join('') || `<div class="empty"><p>${esc(t('Keine Hintergrundarbeit eingeschaltet'))}</p></div>`}${unreadCard(s)}</div>`;
    };
    const counters = (p) => { const s = S.status || {}; return `${s[`${p}Fail`]}/${s[`${p}Done`]}/${s[`${p}Todo`]}`; };
    const fetchFails = async (p) => {
      const sig = counters(p);
      const r = await api(`/api/admin/jobs/${p}/failures`, { quiet: true }).catch(() => null);
      if (!r) return; // not reachable: asked again with the next poll
      fails[p] = { items: r.items || [], total: r.total || 0, at: Date.now() };
      seen[p] = sig;
    };
    // the status poll keeps S.status fresh; drawn anew while the page is shown (an open list stays)
    const tick = async () => {
      if (!here()) return;
      // the failures of every job now and then (also those the job counts as due again),
      // an open list also once its job's counters moved (retried by itself, new failures)
      const s = S.status;
      const due = s ? JOBS.filter(([p, , on]) => on(s) && (!fails[p] || Date.now() - fails[p].at > 30000 || (open.has(p) && seen[p] !== counters(p)))) : [];
      await Promise.all(due.map(([p]) => fetchFails(p)));
      if (!here()) return;
      const y = scrollY;
      draw();
      scrollTo(0, y);
      timer = setTimeout(tick, 5000);
    };
    view.onclick = async (e) => {
      const b = e.target.closest('button');
      if (!b) return;
      const job = b.closest('[data-job]')?.dataset.job;
      if (b.dataset.fold) {
        const p = b.dataset.fold;
        if (open.has(p)) open.delete(p); else { open.add(p); draw(); await fetchFails(p); }
        draw(); // nothing when another page is shown meanwhile
      } else if (b.dataset.retryAll || b.hasAttribute('data-retry')) {
        const p = b.dataset.retryAll || job;
        const ids = b.dataset.retryAll ? [] : [b.closest('[data-id]').dataset.id];
        b.disabled = true;
        try {
          const r = await post(`/api/admin/jobs/${p}/retry`, { ids });
          toast(r.changed ? t('{n} werden erneut versucht', { n: num(r.changed) }) : t('Nichts zu wiederholen'));
        } catch (err) { toast(t('Fehler: {e}', { e: String(err.message).replace(/^\d{3} /, '') })); }
        await SK.pollStatus?.();
        if (open.has(p)) await fetchFails(p);
        draw();
      } else if (b.hasAttribute('data-open')) {
        const id = b.closest('[data-id]').dataset.id, list = (fails[job]?.items || []).map((x) => S.byId.get(x.id)).filter(Boolean);
        const i = list.findIndex((it) => it.id === id);
        if (i >= 0) SK.Viewer.open(list, i);
      } else if (b.dataset.unread !== undefined) {
        b.disabled = true;
        try {
          await post('/api/admin/unreadable/retry', { paths: b.dataset.unread ? [b.dataset.unread] : [] });
          toast(t('Wird noch einmal versucht'));
        } catch (err) { toast(err.message); }
        await SK.pollStatus?.();
        draw();
      }
    };
    draw();
    tick();
  };
})();
