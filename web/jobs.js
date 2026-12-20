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
  // a kind of work waiting for its time window: until when ('' when it may run)
  const waitOf = (s, job) => {
    if (s.windowWait && job in s.windowWait) {
      const at = s.windowWait[job];
      return at ? t('wartet bis {t}', { t: when(at) }) : t('wartet, kein Zeitfenster dafür');
    }
    return s.windowNext ? t('wartet bis {t}', { t: when(s.windowNext) }) : '';
  };

  // the chip of the time windows a card belongs to
  const tag = (job) => `<span class="wk">${esc(SK.workLabel(job))}</span>`;
  // the state line of a card: done, waiting for its window, or what it does
  const stateOf = (s, job, done, todo, running) => {
    if (done >= todo) return `<span class="ok">${icon('check')}<span>${esc(t(todo ? 'Fertig' : 'Nichts zu tun'))}</span></span>`;
    const w = waitOf(s, job);
    return w ? `<span class="note"><span>${esc(w)}</span></span>` : `<span class="note">${running || esc(t('Läuft'))}</span>`;
  };
  // a card: ring, name, counts; the chip and the state below
  const card = ({ key = '', label, done, todo, job, state, more = '', wide = false }) => `<section class="bg-job${wide ? ' wide' : ''}"${key ? ` data-job="${key}"` : ''}>
      <div class="bg-top">${SK.ring(todo ? Math.min(1, done / todo) : 1)}<b>${esc(label)}</b><span class="bg-n">${num(done)} / ${num(todo)}</span></div>
      <div class="bg-state">${job ? tag(job) : ''}${state}</div>${more}</section>`;

  // the work Schuhkarton does itself: thumbnails, videos, faces, duplicates
  const mediaCards = (s) => {
    const lv = S.items.filter((it) => it.lv).length, out = [];
    const unread = (n) => n ? `<span class="faint">${esc(pl(n, '{n} nicht lesbar', '{n} nicht lesbar'))}</span>` : '';
    const add = (label, done, todo, fail, job, extra = '') => {
      const st = stateOf(s, job, done + fail, todo);
      out.push(card({ label, done, todo, job, state: st + (fail || extra ? `<span class="note">${unread(fail)}${extra}</span>` : '') }));
    };
    add(t('Vorschaubilder'), s.thumbs + s.posters, s.photos + s.videos + lv, s.thumbFail || 0, 'thumbs');
    if (S.config.videoPreviews) add(t('Video-Vorschauen'), s.previews, s.videos + lv, s.previewFail || 0, 'video');
    if (s.prepareTotal) add(t('H.264-Kopien'), s.preparedVideos || 0, s.prepareTotal, s.prepareFailed || 0, 'video');
    if (s.faceDetection) add(t('Gesichter'), s.faces, s.faceTodo || s.faces, 0, 'faces');
    if (s.dupeMode === 'on') add(t('Duplikate prüfen'), s.dupeDone, s.dupeTodo, 0, 'dupes');
    return out.join('');
  };

  const jobCard = (s, [p, label]) => {
    const done = s[`${p}Done`] || 0, todo = s[`${p}Todo`] || 0, fail = Math.max(s[`${p}Fail`] || 0, fails[p]?.total || 0);
    const err = s[`${p}Error`], paused = s[`${p}PausedUntil`];
    let state;
    if (err && !paused) state = `<span class="bad">${icon('warn')}<span>${esc(t('Angehalten'))}: ${esc(t(err))}</span></span>`;
    else if (paused) state = `<span class="note">${SK.jobNote({ ...s, [`${p}Fail`]: 0 }, p)}</span>`;
    else state = stateOf(s, WINDOW[p], done, todo, SK.jobNote({ ...s, [`${p}Fail`]: 0 }, p)); // the failures: below
    const more = fail ? `<div class="bg-fail"><button type="button" class="link" data-fold="${p}" aria-expanded="${open.has(p)}">${icon('down', 'chev')}<span>${esc(pl(fail, '{n} fehlgeschlagen', '{n} fehlgeschlagen'))}</span></button>
        <button type="button" class="btn sm" data-retry-all="${p}">${icon('refresh')}<span>${esc(t('Alle erneut versuchen'))}</span></button></div>${open.has(p) ? failList(p) : ''}` : '';
    return card({ key: p, label: t(label), done, todo, job: WINDOW[p], state, more, wide: open.has(p) });
  };

  // Date checks retry automatically and have no per-file retry endpoint.
  const dateState = (s) => {
    if (!s.dateReady) return esc(t('Wird geladen …'));
    const fail = s.dateFail ? `<span class="bad">${esc(pl(s.dateFail, '{n} fehlgeschlagen', '{n} fehlgeschlagen'))}</span>` : '';
    let state;
    if (s.datePausedUntil) state = SK.jobNote({ ...s, dateFail: 0 }, 'date');
    else if (s.dateError) state = `<span class="bad">${esc(t('Angehalten'))} · ${esc(t(s.dateError))}</span>`;
    else if (fail && s.dateDone >= s.dateTodo) return fail;
    else state = stateOf(s, 'dates', s.dateDone, s.dateTodo, SK.jobNote({ ...s, dateFail: 0 }, 'date'));
    return state + fail;
  };
  const dateCard = (s) => s.dateOn ? card({ key: 'date', label: t('Datumsschätzung'),
    done: s.dateDone, todo: s.dateTodo, job: 'dates', state: dateState(s) }) : '';

  SK.refreshDateProgress = () => {
    const row = $('[data-date-progress]'), s = S.status;
    if (!row) return;
    row.hidden = !admin() || !s?.dateOn || !s.dateTodo;
    if (!row.hidden) row.innerHTML = `${SK.ring(s.dateDone / s.dateTodo)}<span>${esc(t('Datumsschätzung'))} · ${num(s.dateDone)} / ${num(s.dateTodo)}</span><span class="bg-state">${dateState(s)}</span>`;
  };

  // weekdays as ranges: Mo–Fr, Sa, So
  const SHORT = ['So', 'Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa'], ORDER = [1, 2, 3, 4, 5, 6, 0];
  const daysText = (m) => {
    if ((m & 127) === 127) return t('täglich');
    const out = [];
    for (let i = 0; i < 7;) {
      if (!(m & (1 << ORDER[i]))) { i++; continue; }
      let j = i;
      while (j + 1 < 7 && m & (1 << ORDER[j + 1])) j++;
      out.push(j - i >= 2 ? `${t(SHORT[ORDER[i]])}–${t(SHORT[ORDER[j]])}` : ORDER.slice(i, j + 1).map((d) => t(SHORT[d])).join(', '));
      i = j + 1;
    }
    return out.join(', ');
  };
  // the time windows with the chips of the work each allows
  const windowsCard = (s) => {
    const ws = s.windows || [];
    const rows = ws.map((w) => {
      const when = w.once
        ? `${t('einmalig')} ${new Date(w.start * 1000).toLocaleString(loc(), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })}–${new Date(w.end * 1000).toLocaleTimeString(loc(), { hour: '2-digit', minute: '2-digit' })}`
        : `${daysText(w.days || 127)} ${w.from}–${w.to}`;
      const jobs = w.jobs?.length ? SK.WORK.filter(([k]) => w.jobs.includes(k)) : null;
      return `<div class="bg-win${w.open ? ' open' : ''}"><div class="bg-when">${w.open ? `<i class="dot" title="${esc(t('Jetzt offen'))}"></i>` : ''}<span>${esc(when)}</span></div>
        <div class="bg-wk">${jobs ? jobs.map(([k]) => tag(k)).join('') : `<span class="wk all">${esc(t('alle Arbeit'))}</span>`}</div></div>`;
    }).join('');
    return `<section class="bg-job wide"><div class="bg-top">${icon('clock')}<b>${esc(t('Zeitfenster'))}</b><a class="link bg-n" href="/setup">${esc(t('Ändern'))}</a></div>
      ${rows || `<div class="bg-state"><span class="note">${esc(t('Kein Zeitfenster: läuft jederzeit'))}</span></div>`}</section>`;
  };
  // what else runs: filing by the rules, changes asked for, import, backup, folders away
  const otherCard = (s) => {
    const rows = [];
    if (s.rulesRunning) rows.push(`${esc(t('Einsortieren'))}: ${num(s.rulesDone)} / ${num(s.rulesTodo)}${s.rulesFail ? ` · <span class="bad">${esc(pl(s.rulesFail, '{n} fehlgeschlagen', '{n} fehlgeschlagen'))}</span>` : ''}`);
    if (s.ops) rows.push(esc(pl(s.ops, '{n} Änderung wird ausgeführt', '{n} Änderungen werden ausgeführt')));
    if (s.import?.waiting) rows.push(`${tag('import')}${esc(pl(s.import.waiting, '{n} Datei wird noch geschrieben', '{n} Dateien werden noch geschrieben'))}`);
    if (s.import?.error) rows.push(`${tag('import')}<span class="bad">${esc(t(s.import.error))}</span>`);
    // files already in the library (or its trash): not imported again
    if (s.import?.copies) rows.push(`${tag('import')}<span title="${esc(t('Gleiche Dateien wie in der Bibliothek oder im Papierkorb werden nicht noch einmal importiert.'))}">${esc(s.import.copiesDeleted
      ? pl(s.import.copies, '{n} Datei schon vorhanden: gelöscht', '{n} Dateien schon vorhanden: gelöscht')
      : pl(s.import.copies, '{n} Datei schon vorhanden: in den Papierkorb gelegt', '{n} Dateien schon vorhanden: in den Papierkorb gelegt'))}</span>`);
    const re = s.import?.reencode;
    if (re && (re.cur || re.done || re.fail || re.todo)) { // also all still waiting (before the import window)
      const parts = [re.cur ? t('jetzt {name}', { name: re.cur }) : '', re.done ? t('{n} fertig, {size} gespart', { n: num(re.done), size: SK.fmtSize(re.saved) }) : '', re.todo ? t('{n} offen', { n: num(re.todo) }) : ''];
      rows.push(`${tag('import')}${esc(t('Videos neu kodieren'))}: ${esc(parts.filter(Boolean).join(' · '))}${re.fail ? ` · <span class="bad">${esc(pl(re.fail, '{n} fehlgeschlagen', '{n} fehlgeschlagen'))}</span>` : ''}`);
    }
    const bk = S.backupStatus;
    if (bk?.running) rows.push(`${tag('backup')}${esc(t(bk.phase || ''))} · ${esc(t('{n} kopiert', { n: num(bk.copied) }))}`);
    if (s.offline?.length) rows.push(`<span class="bad">${esc(t('Nicht erreichbar'))}: ${esc(s.offline.join(', '))}</span>`);
    if (!rows.length) return '';
    return `<section class="bg-job wide"><div class="bg-top">${icon('info')}<b>${esc(t('Außerdem'))}</b></div>
      <div class="bg-other">${rows.map((r) => `<div>${r}</div>`).join('')}</div></section>`;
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
  const unreadRow = (f, excluded) => `<div class="bg-row"><div class="bg-txt"><b>${esc(f.name)}</b><span class="bad">${esc(t(f.err || ''))}</span><small>${esc([f.at && t('zuletzt {t}', { t: when(f.at) }), excluded ? t('ausgeschlossen') : f.aside ? t('ausgelassen') : t('wird später noch einmal versucht')].filter(Boolean).join(' · '))}</small></div>
        ${excluded ? '' : `<button type="button" class="btn icon" data-unread-exclude="${esc(f.path || '')}" title="${esc(t('Ausschließen: nicht mehr als Problem zeigen, weiter auslassen'))}">${icon('eye-off')}</button>
        <button type="button" class="btn icon" data-unread-repair="${esc(f.path || '')}" title="${esc(t('In den Reparatur-Ordner verschieben (aus der Bibliothek)'))}">${icon('folder')}</button>`}
        <button type="button" class="btn icon" data-unread="${esc(f.path || '')}" title="${esc(t(excluded ? 'Wieder aufnehmen und erneut versuchen' : 'Erneut versuchen'))}">${icon('refresh')}</button></div>`;
  const unreadCard = (s) => {
    const all = s.unreadable || [], u = all.filter((f) => !f.excluded), ex = all.filter((f) => f.excluded);
    if (!all.length) return '';
    const exFold = ex.length ? `<div class="bg-fail"><button type="button" class="link" data-fold="unreadex" aria-expanded="${open.has('unreadex')}">${icon('down', 'chev')}<span>${esc(pl(ex.length, '{n} Datei ausgeschlossen', '{n} Dateien ausgeschlossen'))}</span></button></div>
      ${open.has('unreadex') ? `<div class="bg-list">${ex.map((f) => unreadRow(f, true)).join('')}</div>` : ''}` : '';
    if (!u.length) return `<section class="bg-job wide"><div class="bg-top">${icon('info')}<b>${esc(t('Nicht lesbar'))}</b></div>${exFold}</section>`;
    return `<section class="bg-job wide"><div class="bg-top">${icon('warn', 'bad')}<b>${esc(t('Nicht lesbar'))}</b><span class="bg-n">${esc(pl(u.length, '{n} Datei', '{n} Dateien'))}</span></div>
      <div class="bg-state"><span class="note">${esc(t('Das Netzlaufwerk hängt beim Lesen dieser Dateien. Sie werden ausgelassen, bis sie sich ändern. Jeder Versuch kann das Netzlaufwerk für einige Minuten anhalten.'))}</span></div>
      <div class="bg-fail"><button type="button" class="link" data-fold="unread" aria-expanded="${open.has('unread')}">${icon('down', 'chev')}<span>${esc(pl(u.length, '{n} Datei', '{n} Dateien'))}</span></button>
        <button type="button" class="btn sm" data-unread="" data-all>${icon('refresh')}<span>${esc(t(unreadArmed > Date.now() ? 'Wirklich? Noch einmal klicken' : 'Alle erneut versuchen'))}</span></button></div>
      ${open.has('unread') ? `<div class="bg-list">${u.map((f) => unreadRow(f, false)).join('')}</div>` : ''}${exFold}</section>`;
  };

  let timer = 0, gen = 0, unreadArmed = 0;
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
      const sub = s.windowNext ? t('Hintergrundarbeit ab {t}', { t: when(s.windowNext) })
        : s.windows?.length ? t('Im Zeitfenster') : t('Kein Zeitfenster: läuft jederzeit');
      view.innerHTML = `<div class="head"><div><h1>${esc(t('Hintergrundarbeit'))}</h1><div class="sub">${esc(sub)}</div></div></div>
        <div class="bg-jobs">${windowsCard(s)}${mediaCards(s)}${jobs.map((j) => jobCard(s, j)).join('')}${dateCard(s)}${otherCard(s)}${unreadCard(s)}</div>`;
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
        if (open.has(p)) open.delete(p); else { open.add(p); draw(); if (p !== 'unread' && p !== 'unreadex') await fetchFails(p); }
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
      } else if (b.dataset.unreadExclude !== undefined || b.dataset.unreadRepair !== undefined) {
        const repair = b.dataset.unreadRepair !== undefined, path = repair ? b.dataset.unreadRepair : b.dataset.unreadExclude;
        b.disabled = true;
        try {
          if (repair) {
            const r = await post('/api/admin/unreadable/repair', { paths: [path] });
            const w = (r.warnings || [])[0];
            toast(r.moved ? t('In den Reparatur-Ordner verschoben: {dir}', { dir: r.dir }) + (w ? ` · ${w}` : '') : w || t('Nichts verschoben'));
          } else {
            await post('/api/admin/unreadable/exclude', { paths: [path] });
            toast(t('Ausgeschlossen'));
          }
        } catch (err) { toast(t('Fehler: {e}', { e: String(err.message).replace(/^\d{3} /, '') })); }
        await SK.pollStatus?.();
        draw();
      } else if (b.dataset.unread !== undefined) {
        if (b.hasAttribute('data-all') && Date.now() >= unreadArmed) {
          unreadArmed = Date.now() + 5000;
          draw();
          setTimeout(draw, 5100);
          return;
        }
        unreadArmed = 0;
        b.disabled = true;
        try {
          // all: the ones listed as problems, not the ones excluded on purpose
          const paths = b.dataset.unread ? [b.dataset.unread] : (S.status?.unreadable || []).filter((f) => !f.excluded).map((f) => f.path);
          if (paths.length) await post('/api/admin/unreadable/retry', { paths });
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
