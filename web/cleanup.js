/* Schuhkarton — cleanup (admins): duplicates (dupes.js), photos turned the
   wrong way, photos so small they are likely thumbnails, and documents among
   the photos. Each has its page with the files found; they are decided one
   by one in a full screen view, all of them in order or a quick round of a
   dozen. What is left as it is stays so (the server remembers it). Loaded
   after dupes.js; uses window.SK. */
'use strict';
(() => {
  const dateUI = window.skDates;
  const SK = window.SK;
  if (!SK) return;
  const { t, S, $, $$, esc, icon, api, toast, num } = SK;
  const ui = SK.ui;
  const admin = () => SK.Account.can('admin');
  const ROUND = 12;

  // the kinds besides duplicates: their page (route), and what deciding does
  const KIND = {
    orient: { route: 'ausrichtung', title: 'Ausrichtung', icon: 'rotate', quick: 'Ausrichtung prüfen',
      hint: 'Fotos, die wohl falsch herum stehen: drehen oder lassen',
      empty: 'Keine falsch gedrehten Fotos gefunden', order: 40 },
    small: { route: 'kleinbilder', title: 'Kleine Bilder', icon: 'small', quick: 'Kleine Bilder prüfen',
      hint: 'Sehr kleine Bilder, meist Vorschaubilder: löschen oder behalten',
      empty: 'Keine kleinen Bilder gefunden', order: 50 },
    docs: { route: 'dokumentepruefen', title: 'Dokumente', icon: 'file', quick: 'Dokumente erkennen',
      hint: 'Dokumente zwischen den Fotos: zu den Dokumenten verschieben',
      empty: 'Keine Dokumente zwischen den Fotos gefunden', order: 60 },
    place: { route: 'ortepruefen', title: 'Ungefähre Orte', icon: 'pin', quick: 'Orte prüfen',
      hint: 'Orte aus Fotos derselben Zeit oder aus dem Ordnernamen beim Import: übernehmen oder bestätigen',
      empty: 'Keine ungefähren Orte zu prüfen', order: 62 },
    dates: { route: 'datenpruefen', title: 'Ungefähre Daten', icon: 'cal', quick: 'Daten prüfen',
      hint: 'Stempel, ähnliche Aufnahmen und Bildfolgen prüfen',
      empty: 'Keine ungefähren Daten zu prüfen', order: 64 },
  };
  SK.NAV_PARENT.beschaedigt = 'aufraeumen';
  const faceTitles = { name: 'Gesichter ohne Namen', approve: 'Nicht bestätigte Gesichter' };
  const faceRounds = SK.Quick.list.filter((q) => q.route);
  const TABS = [['dupes', 'duplikate', 'Duplikate', 'dupes'], ...Object.entries(KIND).map(([k, d]) => [k, d.route, d.title, d.icon])];
  const virtualHint = 'Orte und GPS-Bereiche zusammenfassen, ohne die Originaldaten zu ändern';
  TABS.push(['virtual', 'virtuelleorte', 'Virtuelle Orte', 'pin']);
  const speechOn = () => S.config?.speech === 'on';
  const speechHint = 'Videos und Live Photos filtern und die Auswahl neu anhören';
  TABS.push(['speech', 'sprachepruefen', 'Spracherkennung', 'text', speechOn]);
  const faceTabs = faceRounds.map((q) => [q.key, q.route, faceTitles[q.key], q.key === 'name' ? 'face' : 'people', q.can]);
  for (const q of faceRounds) SK.NAV_PARENT[q.route] = 'aufraeumen';
  for (const [, r] of TABS) SK.NAV_PARENT[r] = 'aufraeumen';

  // ---------------------------------------------------------------------------
  // counts: for the sidebar, the tabs and the quick rounds
  // ---------------------------------------------------------------------------
  // the counts of the last visit first: counting takes the server a few seconds on a small machine
  const C = { counts: { ...(SK.store?.get('clean-counts', {}) || {}) }, status: null, at: 0 };
  SK.cleanCount = (kind, n) => {
    if (n === null) delete C.counts[kind]; else C.counts[kind] = n;
    drawCounts();
  };
  function drawCounts() {
    SK.store?.set('clean-counts', C.counts);
    const total = Object.values(C.counts).reduce((s, n) => s + (n || 0), 0);
    const el = $('#cleanCount');
    if (el) el.textContent = total ? num(total) : '';
    for (const el of $$('[data-qn]')) {
      const n = C.counts[el.dataset.qn];
      if (n != null) { el.textContent = n ? num(n) : '✓'; el.classList.toggle('none', !n); }
    }
    for (const b of $$('[data-ctab]')) {
      const n = C.counts[b.dataset.ctab];
      $('em', b).textContent = n ? num(n) : '';
    }
    revealTab();
  }
  // counted here (a decision, its undo): the server's counts asked for before are older
  let counted = 0, statusRequest;
  const refreshCounts = SK.debounce(() => loadStatus(true), 1200);
  SK.refreshCleanup = () => {
    counted++;
    C.at = 0;
    refreshCounts();
    $('.fr-list')?.refreshGroups?.();
  };
  const countHere = (kind, d) => { counted++; C.counts[kind] = Math.max(0, (C.counts[kind] || 0) + d); drawCounts(); };
  async function loadStatus(force = false) {
    if (!admin()) return null;
    if (!force && C.status && Date.now() - C.at < 30000) return C.status;
    if (statusRequest) return statusRequest;
    const was = counted;
    statusRequest = api('/api/admin/cleanup', { quiet: true }).catch(() => null)
      .then((st) => {
        if (!st) return C.status;
        if (was !== counted) { refreshCounts(); return C.status; }
        C.status = st;
        C.at = Date.now();
        // a kind with decisions still on their way keeps the count made here (each decision took one
        // off): the server's may or may not count them yet; once all are through it is taken anew
        const busy = new Set(pending.values());
        for (const k of Object.keys(KIND)) if ((!busy.has(k) && !S.leaving.size) || C.counts[k] == null) C.counts[k] = st.counts?.[k] || 0;
        drawCounts();
        return st;
      }).finally(() => { statusRequest = null; });
    return statusRequest;
  }

  // ---------------------------------------------------------------------------
  // the overview and the tabs
  // ---------------------------------------------------------------------------
  // place names from positions (geo.go): their own page, without a count (most differences are fine)
  const geoOn = () => !!S.config?.geo && S.config.geo !== 'off';
  SK.NAV_PARENT.ortegps = 'aufraeumen';
  // Every loading state and repaint replaces the strip. Keep the active
  // link in sight without scrolling the document or moving the grid.
  function revealTab() {
    const active = $('#view .cl-tabs .on:not([hidden])');
    if (!active) return;
    const bar = active.parentElement;
    const link = active.getBoundingClientRect(), box = bar.getBoundingClientRect();
    if (link.left < box.left || link.right > box.right)
      bar.scrollLeft += link.left - box.left - Math.max(0, (box.width - link.width) / 2);
  }
  addEventListener('resize', revealTab);
  // On direct entry the people/status requests may finish after the page.
  // Update only the links so a late response leaves the user's filters intact.
  SK.refreshFaceTabs = () => {
    const bar = $('#view .cl-tabs');
    if (!bar) return;
    let changed = false;
    for (const q of faceRounds) {
      const link = $(`[data-ctab="${q.key}"]`, bar);
      const hidden = !q.can();
      if (link && link.hidden !== hidden) { link.hidden = hidden; changed = true; }
    }
    if (changed) revealTab();
  };
  function tabs(cur) {
    const left = $('#view .cl-tabs')?.scrollLeft || 0;
    queueMicrotask(() => {
      const bar = $('#view .cl-tabs');
      if (bar) bar.scrollLeft = left;
      revealTab();
    });
    return `<nav class="cl-tabs" aria-label="${esc(t('Aufräumen'))}"><a href="#/aufraeumen" class="${cur === 'all' ? 'on' : ''}">${icon('broom')}<span>${esc(t('Übersicht'))}</span></a>${TABS.concat(faceTabs).map(([k, r, title, ic, can]) =>
    `<a href="#/${r}" data-ctab="${k}" class="${cur === k ? 'on' : ''}"${can && !can() ? ' hidden' : ''}>${icon(ic)}<span>${esc(t(title))}</span><em>${C.counts[k] ? num(C.counts[k]) : ''}</em></a>`).join('')}${geoOn()
    ? `<a href="#/ortegps" class="${cur === 'geo' ? 'on' : ''}">${icon('pin')}<span>${esc(t('Orte aus GPS'))}</span><em></em></a>` : ''}</nav>`;
  }
  const reviewButtons = (quick) => `<div class="cl-review">
    <button type="button" class="btn" data-steps title="${esc(t('Alle der Reihe nach entscheiden'))}">${icon('right')}<span>${esc(t('Schritt für Schritt'))}</span></button>
    <button type="button" class="btn primary" data-round title="${esc(t('Ein Dutzend auf einmal'))}">${icon('bolt')}<span>${esc(t(quick))}</span></button>
  </div>`;
  const onlyAdmins = (view, title) => {
    view.innerHTML = `<div class="empty">${icon('broom')}<h2>${esc(t(title))}</h2><p>${esc(t('Nur für Admins.'))}</p></div>`;
  };
  // what the picture check (orientation and documents) did so far
  const checkLine = (st) => {
    if (!st) return '';
    if (!st.on) return `<p class="cl-note">${icon('info')}<span>${esc(t('Ausrichtung und Dokumente prüft die KI der Bildbeschreibungen; sie ist ausgeschaltet (Einstellungen → KI).'))}</span></p>`;
    if (st.error && !st.pausedUntil) return `<p class="cl-note bad">${icon('warn')}<span>${esc(t('Bildprüfung angehalten'))}: ${esc(t(st.error))}</span></p>`;
    if (st.todo && st.done < st.todo) return `<div class="dp-scan">${SK.ring(st.done / st.todo)}<span>${esc(t('Bilder werden geprüft'))} · ${num(st.done)} / ${num(st.todo)}</span></div>`;
    return '';
  };

  SK.VIEWS.aufraeumen = async (view) => {
    if (!admin()) { onlyAdmins(view, 'Aufräumen'); return; }
    const draw = () => {
      const st = C.status;
      const card = (k, r, title, ic, hint, quick) => {
        const n = C.counts[k];
        if (n === 0 && (k === 'place' || k === 'dates')) return ''; // nothing approximate: no card
        return `<div class="cl-card"><a class="cl-card-main" href="#/${r}">${icon(ic)}<span class="qk-text"><b>${esc(t(title))}</b><small>${esc(t(hint))}</small></span>
          <em data-qn="${k}" class="qk-n${n === 0 ? ' none' : ''}">${n == null ? '' : n ? num(n) : '✓'}</em>${icon('right')}</a>
          ${n ? `<div class="cl-btns"><button type="button" class="btn" data-cround="${k}">${icon('bolt')}<span>${esc(t('Schnell prüfen'))}</span></button></div>` : ''}</div>`;
      };
      view.innerHTML = `<div class="head"><div><h1>${esc(t('Aufräumen'))}</h1><div class="sub">${esc(t('Was in der Sammlung wohl nicht so bleiben soll'))}</div></div></div>
        ${checkLine(st)}
        <div class="cl-cards">${card('dupes', 'duplikate', 'Duplikate', 'dupes', 'Pro Gruppe die beste Kopie auswählen')}
        ${Object.entries(KIND).map(([k, d]) => card(k, d.route, d.title, d.icon, st && k === 'small' ? t('Fotos unter {w} × {h} Pixeln, meist Vorschaubilder: löschen oder behalten', { w: st.smallW, h: st.smallH }) : d.hint)).join('')}
        <div class="cl-card"><a class="cl-card-main" href="#/virtuelleorte">${icon('pin')}<span class="qk-text"><b>${esc(t('Virtuelle Orte'))}</b><small>${esc(t(virtualHint))}</small></span><em></em>${icon('right')}</a></div>
        ${geoOn() ? `<div class="cl-card"><a class="cl-card-main" href="#/ortegps">${icon('pin')}<span class="qk-text"><b>${esc(t('Orte aus GPS'))}</b><small>${esc(t('Ortsnamen aus der GPS-Position übernehmen, vor allem für Fotos ohne Ort'))}</small></span>
          <em class="qk-n"></em>${icon('right')}</a></div>` : ''}
        ${speechOn() ? card('speech', 'sprachepruefen', 'Spracherkennung', 'text', speechHint) : ''}
        ${faceCards()}${badCard()}</div>`;
      for (const b of $$('[data-cround]', view)) b.onclick = () => (b.dataset.cround === 'dupes' ? SK.dupes?.round() : round(b.dataset.cround));
      for (const b of $$('[data-fround]', view)) b.onclick = () => SK.Quick.avail().find((q) => q.key === b.dataset.fround)?.run();
      for (const b of $$('[data-fjob]', view)) b.onclick = () => SK.faceJobs().find((j) => j.key === b.dataset.fjob)?.run();
    };
    // damaged videos (cut off recordings): only when there are any
    const badCard = () => {
      const n = S.items.filter((it) => it.bad).length;
      return n ? `<div class="cl-card"><a class="cl-card-main" href="#/beschaedigt">${icon('warn')}<span class="qk-text"><b>${esc(t('Beschädigte Videos'))}</b><small>${esc(t('Abgebrochene Aufnahmen, die kein Player zeigen kann: retten, woanders sichern oder löschen'))}</small></span>
          <em class="qk-n">${num(n)}</em>${icon('right')}</a></div>` : '';
    };
    // the faces: groups without a name and faces not approved, with their quick rounds; the face
    // jobs (matching names anew, looking again) on the second card
    const faceCards = () => {
      const qs = SK.Quick.avail(), name = qs.find((q) => q.key === 'name'), appr = qs.find((q) => q.key === 'approve');
      if (!name && !appr) return '';
      const jobs = SK.faceJobs();
      const fcard = (q, extra = '') => `<div class="cl-card"><a class="cl-card-main" href="#/${q.route}">${icon(q.icon === 'tag' ? 'face' : 'people')}<span class="qk-text"><b>${esc(t(faceTitles[q.key]))}</b><small>${esc(t(q.hint))}</small></span>
          <em class="qk-n" data-qn="${q.key}"></em>${icon('right')}</a>
          <div class="cl-btns"><button type="button" class="btn" data-fround="${q.key}">${icon('bolt')}<span>${esc(t(q.label))}</span></button>${extra}</div></div>`;
      return (name ? fcard(name) : '')
        + (appr ? fcard(appr,
          jobs.map((j) => `<button type="button" class="btn" data-fjob="${j.key}">${icon(j.icon)}<span>${esc(j.label)}</span></button>`).join('')) : '');
    };
    draw();
    await Promise.all([loadStatus(true), SK.dupes?.count(), S.people.length ? null : SK.loadPeople().catch(() => {})]);
    if (SK.route().view === 'aufraeumen' && view.isConnected) {
      draw();
      SK.Quick.refreshFaces();
    }
  };

  function bulkFaces(mode, selection, root) {
    const naming = mode === 'name', n = selection.length;
    const counts = new Map();
    for (const f of selection) if (f.name) counts.set(f.name, (counts.get(f.name) || 0) + 1);
    const names = [...new Set(S.people.map((p) => p.name).filter(Boolean))].sort((a, b) => a.localeCompare(b));
    const title = naming ? t('Auswahl gemeinsam benennen?') : t('Zuordnungen bestätigen?');
    const dlg = ui.dialog(title, naming ? `<div class="event-form">
      <b>${esc(SK.pl(n, 'Dieses Gesicht erhält den eingegebenen Namen.', 'Alle {n} angezeigten Gesichter erhalten denselben Namen.'))}</b>
      <label>${t('Name')}<input class="filter-in" list="fr-names" autocomplete="off" placeholder="${t('Name eingeben …')}"></label>
      <datalist id="fr-names">${names.map((name) => `<option value="${esc(name)}">`).join('')}</datalist>
      ${selection.some((f) => f.group > 1) ? `<p class="adm-text">${t('Weitere Gesichter der Gruppen erhalten diesen Namen als unbestätigten Vorschlag.')}</p>` : ''}
    </div>` : `<p class="adm-text">${esc(SK.pl(n, 'Der vorgeschlagene Name wird für dieses Gesicht bestätigt.', 'Für alle {n} angezeigten Gesichter wird der jeweils vorgeschlagene Name bestätigt.'))}</p>
      <div class="fr-names">${[...counts].map(([name, count]) => `<div><b>${esc(name)}</b><span>${num(count)}</span></div>`).join('')}</div>`);
    dlg.el.classList.add('fr-confirm');
    dlg.foot.innerHTML = `<button class="btn" data-x>${t('Abbrechen')}</button><span class="grow"></span>
      <button class="btn primary" data-apply>${t(naming ? 'Alle benennen' : 'Alle bestätigen')}</button>`;
    const input = $('input', dlg.body), apply = $('[data-apply]', dlg.foot);
    if (input) {
      input.oninput = () => {
        const name = input.value.trim();
        apply.disabled = !name || name === '-' || name === '~' || name.startsWith('!');
      };
      input.oninput();
      input.focus();
    } else $('[data-x]', dlg.foot).focus();
    apply.onclick = async () => {
      if (apply.disabled) return;
      if (!root.isConnected) { dlg.close(); toast(t('Die Auswahl hat sich geändert. Bitte erneut prüfen.')); return; }
      apply.disabled = true;
      if (input) input.disabled = true;
      for (const b of $$('.fr-bar button', root)) b.disabled = true;
      try {
        const result = await SK.post('/api/faces/quiz/apply', { mode, faces: selection, name: input?.value.trim() || '' });
        toast(SK.pl(result.n, naming ? '{n} Gesicht benannt' : '{n} Gesicht bestätigt', naming ? '{n} Gesichter benannt' : '{n} Gesichter bestätigt'));
        SK.loadPeople().catch(() => {});
        SK.loadItems(true).catch(() => {});
      } catch (e) {
        toast(e.message.startsWith('409 ') ? t('Die Auswahl hat sich geändert. Bitte erneut prüfen.') : t('Nicht gespeichert: {e}', { e: e.message }));
      } finally {
        if (dlg.el.isConnected) dlg.close();
        if (root.isConnected) SK.rerender();
      }
    };
  }

  // Face review lists keep their filters across the gallery reload after a
  // round. A click starts there and wraps once through that same selection.
  const { facePercent, scoreText } = SK;
  function scoreOptions(key) {
    const cuts = key === 'detection' ? [70, 80, 90, 95, 99] : [20, 30, 40, 50, 60, 70, 80, 90];
    return [['', t('Alle')], ...['<', '≥'].flatMap((op) => cuts.map((n) => [op + n, op + ' ' + scoreText(n / 100)])), ['missing', t('Ohne Wert')]];
  }
  function within(value, filter) {
    if (!filter) return true;
    if (filter === 'missing') return value == null;
    if (value == null) return false;
    value = facePercent(value);
    const cut = Number(filter.slice(1));
    return filter[0] === '<' ? value < cut : value >= cut;
  }
  for (const q of faceRounds) {
    const naming = q.key === 'name';
    let filters = {}, lastPerson = '';
    SK.VIEWS[q.route] = async (view) => {
      if (!SK.Account.need('user')) return;
      const title = faceTitles[q.key];
      view.innerHTML = `${admin() ? tabs(q.key) : `<a class="btn" href="#/schnell">${icon('left')}${t('Schnellrunden')}</a>`}
        <div class="head"><div><h1>${esc(t(title))}</h1><div class="sub">${esc(t(q.hint))}</div></div></div>
        <section class="fr-list">${SK.loading()}</section>`;
      const root = $('.fr-list', view);
      const loadFaces = async () => {
        const { faces } = await SK.reviewRead(() => api(`/api/faces/quiz/list?mode=${q.key}`));
        return faces.filter((f) => !S.leaving.has(f.item));
      };
      let faces;
      try {
        faces = await loadFaces();
      } catch {
        root.textContent = t('Nicht erreichbar');
        return;
      }
      if (!root.isConnected) return;
      if (!faces.length) {
        filters = {};
        root.innerHTML = `<div class="empty">${icon('check')}<h2>${t('Alles aufgeräumt')}</h2></div>`;
        return;
      }

      const label = (f) => f.name || (f.person ? t('Gruppe {id}', { id: f.person.replace(/^c-/, '').slice(-8) }) : t('Einzelgesicht'));
      const groups = new Map();
      for (const f of faces) {
        if (!f.person) continue;
        if (!groups.has(f.person)) groups.set(f.person, { title: label(f), count: 0 });
        groups.get(f.person).count += naming ? f.photos : 1;
      }
      const choices = [...groups].sort((a, b) => a[1].title.localeCompare(b[1].title, SK.LANG))
        .map(([id, g]) => [id, `${g.title} (${num(g.count)})`]);
      // Finishing one person must not silently expand the selection to everyone.
      if (lastPerson && filters.person && !groups.has(filters.person)) choices.unshift([filters.person, lastPerson + ' (0)']);
      const select = (name, title, opts) => `<label>${esc(t(title))}<select class="filter-in" name="${name}">${opts.map(([v, text]) =>
        `<option value="${esc(v)}">${esc(text)}</option>`).join('')}</select></label>`;
      const detection = t('Erkennung'), match = t('Ähnlichkeit');
      root.innerHTML = `<form class="fr-controls">
          <label>${naming ? t('Gruppe') : t('Name')}<input type="search" class="filter-in" name="query" placeholder="${naming ? t('Gruppe suchen …') : t('Person suchen …')}"></label>
          ${select('person', naming ? 'Gruppierung' : 'Person', [['', t('Alle')], ...(naming ? [['groups', t('Nur Gruppen')], ['single', t('Einzelne Gesichter')]] : []), ...choices])}
          ${select('detection', 'Erkennung', scoreOptions('detection'))}
          ${select('match', 'Ähnlichkeit', scoreOptions('match'))}
          ${select('order', 'Sortieren', [['', t('Standard')], ['detection', detection + ' ↑'], ['-detection', detection + ' ↓'], ['match', match + ' ↑'], ['-match', match + ' ↓']])}
          <button type="reset" class="btn">${icon('refresh')}${t('Zurücksetzen')}</button>
        </form>
        <div class="fr-bar"><strong aria-live="polite"></strong>
          <button class="btn" data-bulk disabled>${icon(naming ? 'tag' : 'check')}${t(naming ? 'Alle benennen' : 'Alle bestätigen')}</button>
          ${reviewButtons(q.label)}</div>
        <p class="cl-note">${icon('info')}${esc(t(naming ? 'Erkennung des gezeigten Gesichts und Ähnlichkeit mit der eigenen Gruppe. Einzelgesichter haben keinen Gruppenwert.' : 'Erkennung des Gesichts und Ähnlichkeit mit bestätigten Gesichtern der Person. Die Ähnlichkeit ist keine Wahrscheinlichkeit.'))}</p>
        <div class="fr-results"></div>`;
      const form = $('form', root), results = $('.fr-results', root);
      const start = $('[data-round]', root), steps = $('[data-steps]', root), bulk = $('[data-bulk]', root);
      for (const field of form.elements) {
        if (filters[field.name]) {
          field.value = filters[field.name];
          if (field.selectedIndex === -1) field.selectedIndex = 0;
        }
      }
      let shown;
      const card = (f, i) => `<button class="cl-th" data-i="${i}" type="button">
        <span class="cl-pic"><img loading="lazy" decoding="async" alt="" src="${esc(SK.faceURL(f.item, f.idx, f.v))}">${f.video ? icon('play') : ''}</span>
        <b>${esc(label(f))}</b>
        ${naming && f.person ? `<span>${SK.pl(f.photos, '{n} Foto', '{n} Fotos')}</span>` : ''}
        <span>${detection}<em>${scoreText(f.detection)}</em></span>
        <span>${match}<em>${scoreText(f.match)}</em></span></button>`;
      const draw = () => {
        filters = Object.fromEntries(new FormData(form));
        const { query, person, detection, match, order } = filters;
        if (groups.has(person)) lastPerson = groups.get(person).title;
        else if (!person || person === 'groups' || person === 'single') lastPerson = '';
        const needle = query.trim().toLowerCase();
        shown = faces.filter((f) =>
          (!needle || label(f).toLowerCase().includes(needle)) &&
          (!person || (person === 'single' ? !f.person : person === 'groups' ? !!f.person : f.person === person)) &&
          within(f.detection, detection) && within(f.match, match));
        if (order) {
          const key = order.replace(/^-/, ''), direction = order.startsWith('-') ? -1 : 1;
          shown.sort((a, b) => (a[key] == null) - (b[key] == null) || direction * (a[key] - b[key]));
        }
        $('strong', root).textContent = t('{n} von {total}', { n: num(shown.length), total: num(faces.length) });
        steps.disabled = start.disabled = !shown.length;
        const filtered = !!(needle || person || detection || match);
        bulk.disabled = !filtered || !shown.length;
        bulk.title = filtered ? '' : t('Zuerst mindestens einen Filter setzen');
        results.innerHTML = shown.length ? `<div class="cl-grid">${shown.map(card).join('')}</div>` : `<div class="empty">${t('Keine Treffer')}</div>`;
      };
      const options = new Map([...form.elements.person.options].map((o) => [o.value, o]));
      const updateGroup = (id, count) => {
        const group = groups.get(id);
        if (group.count === count) return;
        group.count = count;
        const option = options.get(id);
        if (option) option.textContent = `${group.title} (${num(count)})`;
      };
      root.skTrash = (gone) => {
        faces = faces.filter((f) => {
          if (!gone.has(f.item)) return true;
          if (f.person) updateGroup(f.person, naming ? 0 : groups.get(f.person).count - 1);
          return false;
        });
        draw();
      };
      // Once the server knows about a deletion, it can pick a different
      // representative for an unnamed group (and recount its other photos).
      if (naming && groups.size) root.refreshGroups = async () => {
        const fresh = await loadFaces().catch(() => null);
        if (!fresh || !root.isConnected) return;
        faces = fresh.filter((f) => !f.person || groups.has(f.person));
        const counts = new Map(faces.map((f) => [f.person, f.photos]));
        for (const id of groups.keys()) updateGroup(id, counts.get(id) || 0);
        draw();
      };
      const run = (i, continuous) => SK.Quiz.open(q.key, null, shown.slice(i).concat(shown.slice(0, i)), continuous);
      start.onclick = () => run(0, false);
      steps.onclick = () => run(0, true);
      bulk.onclick = () => { if (!bulk.disabled) bulkFaces(q.key, shown, root); };
      results.onclick = (e) => {
        const card = e.target.closest('[data-i]');
        if (card) run(+card.dataset.i, true);
      };
      bindFilters(form, draw);
      draw();
    };
  }

  // duplicates keep their page; the tabs come on top
  const dupView = SK.VIEWS.duplikate;
  if (dupView) {
    SK.VIEWS.duplikate = (view) => {
      if (view.classList.contains('cl-sub')) return dupView(view); // its own redraw
      view.innerHTML = `${tabs('dupes')}<div class="cl-sub"></div>`;
      loadStatus();
      return dupView($('.cl-sub', view));
    };
  }

  // ---------------------------------------------------------------------------
  // the pages of the checks
  // ---------------------------------------------------------------------------
  const L = {}; // kind -> the files found, as the server listed them
  // files whose decision is still on its way: not offered again meanwhile (turned twice …)
  // (id -> kind; also kept out of the counts: the server counts them until they are through)
  const pending = new Map();
  const paintReview = {};
  SK.cleanupTrash = (gone) => {
    // All cached lists, including rows outside the active filter or round.
    for (const [kind, items] of Object.entries(L)) {
      const left = items.filter((c) => !gone.has(c.id));
      if (left.length === items.length) continue;
      L[kind] = left;
      countHere(kind, left.length - items.length);
      paintReview[kind]?.();
    }
    $('.fr-list, .sp-results')?.skTrash?.(gone);
  };
  async function list(kind, current = () => true) {
    // those on their way when asking: the answer may still list them, also once they are done
    const was = new Set(pending.keys());
    const r = await SK.reviewRead(() => api(`/api/admin/cleanup/${kind}`));
    if (!current()) return null;
    L[kind] = (r.items || []).filter((c) => !S.leaving.has(c.id) && !pending.has(c.id) && !was.has(c.id));
    C.counts[kind] = L[kind].length;
    drawCounts();
    return L[kind];
  }
  const itemOf = (c) => S.byId.get(c.id);
  const thumb = (c) => { const it = itemOf(c); return it ? SK.thumbURL(it) : `/t/${c.id}/s.jpg`; };
  const large = (c) => { const it = itemOf(c); return it ? SK.largeURL(it) : `/t/${c.id}/m.jpg`; };
  const dims = (c) => (c.w ? `${c.w} × ${c.h}` : '');
  const turnLabel = (d) => ({ 90: t('90° nach rechts'), 180: t('auf den Kopf (180°)'), 270: t('90° nach links') }[d] || '');
  const docWhy = (w) => t({ document: 'Dokument', receipt: 'Beleg', invoice: 'Rechnung', letter: 'Brief', form: 'Formular', certificate: 'Urkunde',
    contract: 'Vertrag', ticket: 'Fahrkarte oder Ticket', scan: 'Scan', paper: 'Papier', page: 'Seite', 'id card': 'Ausweis', passport: 'Reisepass',
    manual: 'Anleitung', statement: 'Auszug', text: 'Viel Text' }[w] || w);
  // how far the photo of the same time is: "20 Min. danach"
  const nearWhen = (c) => {
    const s = Math.abs(c.nearDiff || 0), m = Math.round(s / 60);
    const d = m < 90 ? t('{n} Min.', { n: num(m) }) : t('{n} Std.', { n: num(Math.round(m / 6) / 10) });
    return t((c.nearDiff || 0) < 0 ? '{d} davor' : '{d} danach', { d });
  };
  const nearLine = (c) => [t('Foto {w}', { w: nearWhen(c) }), c.nearSame ? t('gleiche Kamera') : t('andere Kamera')].join(', ');
  const placeWhy = (c) => (c.from === 'near' ? t('aus Fotos derselben Zeit') : t('aus dem Ordnernamen beim Import'));
  const altWhy = (c) => (c.altFrom === 'gps' ? t('laut GPS') : t('laut Fotos derselben Zeit'));
  const dayTime = (ts) => `${SK.fmtDay(ts)} ${SK.fmtTime(ts)}`;
  const baseWhy = (c) => t(({ folder: 'Ordner', mtime: 'Änderungsdatum der Datei', name: 'Dateiname', exif: 'Kamera' })[c.baseSrc] || 'Bisheriges Datum');
  function dateReview(c) {
    const now = new Date();
    const today = new Date(now.getTime() - now.getTimezoneOffset() * 60000).toISOString().slice(0, 10);
    return `<div class="cl-sugg cl-date"><div>
      ${c.base ? `<small>${esc(t('Bei „Verwerfen“'))} · ${esc(baseWhy(c))} · ${esc(dayTime(c.base))}</small>` : ''}
      <b>${icon('cal')}<span data-preview aria-live="polite"></span></b>
      <div class="stamp-fields">
        <div><small data-day-source></small>${dateUI.field('date', 'Datum', `required data-min="1900-01-01" data-max="${today}"`)}</div>
        <div><small data-time-source></small>${dateUI.field('seconds', 'Uhrzeit', 'required')}</div>
      </div>
      <div class="date-more">${c.hints?.[0]?.refs?.slice(0, 2).map(picture).join('') || ''}
        <button type="button" class="btn" data-check-date ${itemOf(c)?.k === 2 ? 'disabled' : ''}>${icon('cal')}${esc(t('Vorschläge prüfen'))}${c.hints?.length > 1 ? ' · ' + num(c.hints.length) : ''}</button></div>
    </div></div>`;
  }

  const periods = {
    night: ['Nacht', '03:00'], morning: ['Vormittag', '09:00'],
    afternoon: ['Nachmittag', '15:00'], evening: ['Abend', '21:00'],
  };
  const dateSources = { stamp: 'Datumsstempel im Bild', near: 'Datum aus Nachbarfotos', frame: 'Ähnliche Aufnahme',
    scene: 'Ähnliche Szene', sequence: 'Erweiterte Bildfolge', faces: 'Jahr aus Gesichtern', period: 'Geschätzte Tageszeit',
    matches: 'Passende Gesichter', reference: 'Datum aus Foto', folder: 'Ordner', exif: 'Kamera', name: 'Dateiname', mtime: 'Ersatzdatum aus Dateiänderung' };
  const dateLabel = (h) => t(dateSources[h.source] || 'Datum');
  const isoTime = (ts) => new Date(ts * 1000).toISOString().slice(0, 19);
  const hintLabel = (h) => {
    if (h.month) return SK.fmtMonth(Date.UTC(h.year, h.month - 1, 1) / 1000);
    if (h.yearError) return t('Etwa {year} · ±{n} Jahre', { year: h.year, n: h.yearError });
    if (h.year) return t('Etwa {year}', { year: h.year });
    if (h.period) return t(periods[h.period][0]) + ' · ~' + periods[h.period][1];
    if (h.source === 'mtime' && h.clock) return SK.fmtDay(h.taken) + ' ' + isoTime(h.taken).slice(11);
    return h.clock ? dayTime(h.taken) : SK.fmtDay(h.taken);
  };
  const picture = (id) => `<a href="#/fotos%7C${encodeURIComponent(id)}" target="_blank" rel="noopener" title="${esc(t('Im Betrachter öffnen'))}">
    <img alt="${esc(t('Im Betrachter öffnen'))}" src="${esc(thumb({ id }))}"></a>`;

  // A separate draft means asynchronous results never change the editor
  // or save anything. Partial suggestions can be combined in either order.
  ui.dateChecks = async (id, value, initial, apply) => {
    const dlg = ui.dialog(t('Datum prüfen'), `<div class="date-check">
      <div class="date-target">${picture(id)}<div>${esc(t('Datum und Uhrzeit'))}${dateUI.pair()}</div></div>
      <small>${esc(t('Jahr und Tageszeit lassen sich einzeln übernehmen. Die übrigen Werte bleiben erhalten.'))}</small>
      <small role="status">${esc(t('Wird geladen …'))}</small>
      <button type="button" class="btn" data-vision hidden>${icon('spark')}${esc(t('Bild prüfen (KI)'))}</button>
      <small data-explain hidden>${esc(t('Prüft Stempel, Tageszeit und ggf. dasselbe Ereignis mit den eingerichteten Bilddiensten.'))}</small>
      <div class="date-options"></div><small data-face-note hidden>${esc(t('Für eine Jahresschätzung müssen bestätigte Gesichter auf mehreren datierten Fotos übereinstimmen.'))}</small></div>`);
    dlg.foot.innerHTML = `<button class="btn" data-x>${esc(t('Abbrechen'))}</button><button class="btn primary" data-apply>${esc(t('Übernehmen'))}</button>`;
    const draft = $('.dt-pair', dlg.body), list = $('.date-options', dlg.body), status = $('[role=status]', dlg.body);
    dateUI.setPair(draft, value);
    const run = $('[data-vision]', dlg.body), url = '/api/admin/date-check/' + encodeURIComponent(id);
    const hints = [], controller = new AbortController();
    new MutationObserver((_, mo) => {
      if (!dlg.el.isConnected) { mo.disconnect(); controller.abort(); }
    }).observe(document.body, { childList: true });
    let dayHint, timeHint;
    $('[data-apply]', dlg.foot).onclick = () => {
      const result = dateUI.getPair(draft);
      if (!result) return;
      apply(result, dayHint, timeHint);
      dlg.close();
    };
    draft.oninput = () => {
      dayHint = timeHint = undefined;
      for (const b of $$('button', list)) b.setAttribute('aria-pressed', 'false');
    };
    const showEvent = (row, event) => {
      let note = $('.date-event', row);
      if (!note) { note = document.createElement('small'); note.className = 'date-event'; row.append(note); }
      note.textContent = t('Erstes Foto') + ' · ' + t(({ yes: 'KI vermutet dasselbe Ereignis', no: 'KI vermutet ein anderes Ereignis', unsure: 'Ereignis unklar' })[event]);
    };
    const choose = (button, h) => {
      button.setAttribute('aria-pressed', 'false');
      button.skHint = h;
      button.onclick = () => {
        const [date, clock] = (dateUI.getPair(draft, false) || value).split('T');
        if (h.year) {
          const month = h.month || Number(date.slice(5, 7));
          const last = new Date(Date.UTC(h.year, month, 0)).getUTCDate();
          const day = Math.min(Number(date.slice(8)), last);
          dateUI.setPair(draft, isoTime(Date.UTC(h.year, month - 1, day) / 1000).slice(0, 11) + clock);
          dayHint = h;
        } else if (h.period) {
          dateUI.setPair(draft, date + 'T' + periods[h.period][1]);
          timeHint = h;
        } else {
          const iso = isoTime(h.taken);
          dateUI.setPair(draft, h.clock ? iso : iso.slice(0, 11) + clock);
          dayHint = h;
          if (h.clock) timeHint = h;
        }
        for (const b of $$('button', list)) b.setAttribute('aria-pressed', String(b.skHint === dayHint || b.skHint === timeHint));
      };
    };
    // Wizard hints arrive first. Enrich the same row when the full check
    // returns, preserving selections and horizontal scroll position.
    const addPhotos = (row, h) => {
      if (h.source === 'sequence') {
        if (!$('.date-refs', row) && h.refs?.length) row.insertAdjacentHTML('beforeend', `<div class="date-refs">${h.refs.map(picture).join('')}</div>`);
        return;
      }
      const photos = h.photos || h.refs?.map((id) => ({ id, taken: h.taken || S.byId.get(id)?.t })) || [];
      let strip = $('.date-refs', row);
      for (const photo of photos) {
        if (!photo.taken || photo.id === id) continue;
        if (!strip) {
          strip = document.createElement('div');
          strip.className = 'date-refs';
          strip.setAttribute('role', 'group');
          strip.setAttribute('aria-label', dateLabel(h));
          row.append(strip);
        }
        const old = [...strip.children].find((b) => b.dataset.ref === photo.id);
        if (old?.skHint.taken === photo.taken) continue;
        const b = old || document.createElement('button');
        b.type = 'button';
        b.dataset.ref = photo.id;
        const clock = h.source === 'near';
        const [date, time] = isoTime(photo.taken).split('T');
        b.title = clock ? t('Datum und Uhrzeit übernehmen: {date}', { date: SK.fmtDay(photo.taken) + ' ' + time })
          : t('Datum übernehmen: {date}', { date: SK.fmtDay(photo.taken) });
        b.setAttribute('aria-label', b.title);
        b.innerHTML = `<img loading="lazy" alt="" src="${esc(thumb(photo))}"><span>${esc(dateUI.dateText(date))}</span>${clock ? `<span>${esc(time)}</span>` : ''}`;
        choose(b, { source: 'reference', taken: photo.taken, clock });
        if (!old) strip.append(b);
      }
    };
    const add = (rows) => {
      for (const h of rows || []) {
        const index = hints.findIndex((b) => b.source === h.source && b.taken === h.taken && b.clock === h.clock && b.year === h.year && b.month === h.month && b.period === h.period && b.refs?.[0] === h.refs?.[0]);
        if (index >= 0) {
          const row = list.children[index];
          // A manual check may use looser folder constraints. Keep the
          // wizard's original neighbors when both estimates agree.
          if (h.source !== 'near' || !hints[index].photos?.length) addPhotos(row, h);
          if (h.event) showEvent(row, h.event);
          continue;
        }
        const row = document.createElement('div');
        if (h.source === 'matches') {
          row.innerHTML = `<b>${esc(dateLabel(h))}</b>`;
        } else {
          row.innerHTML = `<button type="button"><small>${esc(dateLabel(h))}</small><b>${esc(hintLabel(h))}</b></button>`;
          choose($('button', row), h);
        }
        addPhotos(row, h);
        if (h.yearError) {
          const note = document.createElement('small');
          note.textContent = t('Grobe Schätzung aus Veränderungen im Aussehen auf Fotos mit Kameradatum. Die Abweichung kann größer sein.');
          row.append(note);
        }
        if (h.event) showEvent(row, h.event);
        // Keep the optional file timestamp last as new image checks arrive.
        const fallback = hints.findIndex((b) => b.source === 'mtime');
        const pos = fallback < 0 ? hints.length : fallback;
        hints.splice(pos, 0, h);
        list.insertBefore(row, list.children.item(pos));
      }
    };
    add(initial);
    const request = (opts) => api(url, { signal: controller.signal, quiet: true, ...opts });
    try {
      const data = await request();
      add(data.hints);
      $('[data-face-note]', dlg.body).hidden = hints.some((h) => h.source === 'faces');
      status.textContent = hints.length ? '' : t('Keine Vorschläge');
      if (data.vision) run.hidden = $('[data-explain]', dlg.body).hidden = false;
    } catch { status.textContent = t('Nicht erreichbar'); }
    run.onclick = async () => {
      const i = hints.findIndex((h) => ['frame', 'scene'].includes(h.source) && h.refs?.length);
      run.disabled = true;
      status.textContent = t('Bild wird geprüft …');
      try {
        const r = await request({ method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ref: hints[i]?.refs[0] }) });
        add(r.hints);
        if (r.event && i >= 0) {
          const row = list.children[i];
          showEvent(row, r.event);
        }
        status.textContent = r.partial ? t('Einige Bildprüfungen sind fehlgeschlagen.') : t('Bild geprüft');
      } catch { status.textContent = t('Nicht erreichbar'); }
      finally { run.disabled = false; }
    };
  };

  function bindDateReview(el, c, fit) {
    const fields = $('.stamp-fields', el), date = $('[data-dt=date]', fields), time = $('[data-dt=seconds]', fields);
    const h = c.hints?.[0] || { source: c.stamp ? 'stamp' : 'near', taken: c.taken, clock: !c.stamp || c.clock };
    const iso = isoTime(h.taken);
    dateUI.write(date, iso.slice(0, 10));
    const clockHint = h.clock ? h : c.hints?.find((other) => other.clock && isoTime(other.taken).slice(0, 10) === iso.slice(0, 10));
    const period = c.hints?.find((other) => periods[other.period]);
    dateUI.write(time, clockHint ? isoTime(clockHint.taken).slice(11) : period ? periods[period.period][1] : c.modTime || '12:00');
    let initialDay = dateUI.read(date), initialTime = dateUI.read(time), daySource = dateLabel(h);
    const clockSource = (h) => h.source === 'stamp' ? t('Uhrzeit im Bild') : ['near', 'frame', 'scene'].includes(h.source) ? t('Geschätzte Uhrzeit') : dateLabel(h);
    let timeSource = clockHint ? clockSource(clockHint) : period ? dateLabel(period)
      : c.modTime ? t('Ersatzzeit aus Dateiänderung') : t('Standardzeit');
    if (c.agreed) $('[data-day-source]', fields).title = t('Beide Lesungen stimmen überein');
    fields.oninput = () => {
      const day = dateUI.read(date), clock = dateUI.read(time);
      $('[data-day-source]', fields).textContent = day === initialDay ? daySource : t('Datum');
      $('[data-time-source]', fields).textContent = clock === initialTime ? timeSource : t('Uhrzeit');
      $('[data-preview]', el).textContent = day && clock
        ? `${SK.fmtDay(Date.parse(day + 'T00:00:00Z') / 1000)} · ${clock}` : t('Datum und Uhrzeit prüfen');
      fit();
    };
    fields.oninput();
    $('[data-check-date]', el).onclick = () => {
      const current = dateUI.getPair(fields);
      if (!current) return;
      ui.dateChecks(c.id, current, c.hints, (value, day, clock) => {
        if (!fields.isConnected) return;
        dateUI.setPair(fields, value);
        if (day) { initialDay = dateUI.read(date); daySource = dateLabel(day); }
        if (clock) { initialTime = dateUI.read(time); timeSource = clockSource(clock); }
        fields.oninput();
      });
    };
  }

  const cardLine = (kind, c) => {
    if (kind === 'place') return c.from === 'near' ? `${icon('right')} ${esc(c.place)}` : `${esc(c.place)}${c.alt ? ` · ${esc(c.alt)}?` : ''}`;
    if (kind === 'dates') return esc(SK.fmtDay(c.taken));
    if (kind === 'orient') return esc(turnLabel(c.turn));
    if (kind === 'small') return `${esc(dims(c))} · ${esc(SK.fmtSize(c.size || 0))}`;
    return esc(docWhy(c.why));
  };

  // Free text matches partial names. Choosing a suggestion pins that person
  // by ID so similar names stay distinct, even across review rounds.
  const peopleField = () => `<div class="cl-people">
    <label for="cl-person">${t('Personen (eine oder mehrere)')}</label>
    <div class="cl-combo">
      <input id="cl-person" class="filter-in" type="search" name="personQuery" autocomplete="off"
        role="combobox" aria-controls="cl-options" aria-expanded="false" aria-autocomplete="list" placeholder="${esc(t('Person suchen …'))}">
      <button type="button" aria-label="${esc(t('Personen anzeigen'))}" tabindex="-1">${icon('down')}</button>
      <div id="cl-options" role="listbox" aria-label="${esc(t('Personen'))}" hidden></div>
    </div>
    <div class="cl-chosen"></div>
  </div>`;
  const loadNames = () => 'people' in S.peopleInfo ? null : SK.loadPeople({ quiet: true }).catch(() => null);
  const lower = (s) => (s || '').trim().toLowerCase();
  function bindPeople(form, items, saved, draw) {
    const field = $('.cl-people', form), input = $('#cl-person', field), list = $('#cl-options', field);
    const chosen = $('.cl-chosen', field), toggle = $('button', field);
    const ids = new Set(items.flatMap((c) => itemOf(c)?.pp || []));
    const people = S.people.filter((p) => p.name && ids.has(p.id)).sort((a, b) => a.name.localeCompare(b.name, SK.LANG));
    const selected = new Map(saved);
    let options = [], active = -1;
    const chips = () => {
      chosen.innerHTML = [...selected].map(([id, name]) =>
        `<button type="button" class="chip" data-remove="${esc(id)}">${esc(name)}${icon('x')}</button>`).join('');
    };
    const close = () => {
      list.hidden = true;
      input.setAttribute('aria-expanded', 'false');
      input.removeAttribute('aria-activedescendant');
      active = -1;
    };
    const open = () => {
      close();
      const q = lower(input.value);
      options = people.filter((p) => !selected.has(p.id) && lower(p.name).includes(q));
      list.innerHTML = options.map((p, i) => `<div role="option" aria-selected="false" id="cl-opt-${i}" data-opt="${i}">${esc(p.name)}</div>`).join('')
        || `<div>${t('Keine Treffer')}</div>`;
      list.hidden = false;
      input.setAttribute('aria-expanded', 'true');
    };
    const choose = (p) => {
      if (!p) return;
      selected.set(p.id, p.name);
      input.value = '';
      chips();
      input.focus();
      close();
      draw();
    };
    toggle.onmousedown = list.onmousedown = (e) => e.preventDefault();
    toggle.onclick = () => {
      const show = list.hidden;
      input.focus();
      if (show) open(); else close();
    };
    input.oninput = open;
    input.onclick = open;
    input.onblur = close;
    input.onkeydown = (e) => {
      if (e.key === 'Escape' && !list.hidden) { e.preventDefault(); e.stopPropagation(); close(); }
      if (e.key === 'Enter' && !list.hidden) {
        e.preventDefault();
        choose(options[Math.max(0, active)]);
      }
      if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
      e.preventDefault();
      if (list.hidden) open();
      if (!options.length) return;
      if (active >= 0) list.children[active].setAttribute('aria-selected', 'false');
      active = e.key === 'ArrowDown' ? (active + 1) % options.length : active <= 0 ? options.length - 1 : active - 1;
      const el = list.children[active];
      el.setAttribute('aria-selected', 'true');
      input.setAttribute('aria-activedescendant', el.id);
      el.scrollIntoView({ block: 'nearest' });
    };
    list.onclick = (e) => choose(options[e.target.dataset.opt]);
    chosen.onclick = (e) => {
      const b = e.target.closest('[data-remove]');
      if (b) { selected.delete(b.dataset.remove); chips(); draw(); }
    };
    form.addEventListener('reset', () => { selected.clear(); chips(); close(); });
    chips();
    return selected;
  }

  function peopleMatch({ personQuery, people }) {
    const q = lower(personQuery);
    if (!q && !people.size) return () => true;
    const ids = new Set(people.keys());
    if (q) for (const p of S.people) if (lower(p.name).includes(q)) ids.add(p.id);
    return (c) => itemOf(c)?.pp?.some((id) => ids.has(id));
  }

  function bindFilters(form, draw) {
    form.onsubmit = (e) => e.preventDefault();
    form.oninput = draw;
    form.onreset = (e) => {
      e.preventDefault();
      for (const field of form.elements) if (field.name) field.value = '';
      draw();
    };
  }

  // The proposed day and the date kept on rejection can have different sources.
  const yearOf = (c) => c.taken ? String(new Date(c.taken * 1000).getUTCFullYear()) : 'unknown';
  const proposals = (kind, c) => kind === 'dates' && c.hints?.length
    ? c.hints.map((h) => ({ source: h.source, year: h.year ? String(h.year) : yearOf(h.taken ? h : c) }))
    : [{ source: kind === 'dates' ? (c.stamp ? 'stamp' : 'near') : c.from, year: yearOf(c) }];
  const placesOf = (c) => [c.place, c.alt, ...(itemOf(c)?.vp || [])].filter(Boolean).map(SK.canonicalPlace);
  const sourceNames = { ...dateSources, stamp: 'Datumsstempel', near: 'Nachbarfotos', mtime: 'Änderungsdatum' };
  const sourceName = (key) => t(sourceNames[key] || 'Unbekannt');
  function reviewFilters(kind, items, saved) {
    const dates = kind === 'dates';
    const choices = items.flatMap((c) => proposals(kind, c));
    const select = (name, title, values, label, compare) => {
      // Keep an exhausted filter selected after a wizard closes.
      const keys = new Set(values);
      if (saved[name]) keys.add(saved[name]);
      const options = [...keys];
      if (compare) options.sort(compare);
      return `<label>${esc(t(title))}<select class="filter-in" name="${name}"><option value="">${esc(t('Alle'))}</option>${options.map((k) =>
        `<option value="${esc(k)}">${esc(label(k))}</option>`).join('')}</select></label>`;
    };
    return `<form class="cl-filters">
      ${select('source', 'Vorschlag aus', choices.map((h) => h.source), sourceName)}
      ${dates ? select('base', 'Bei „Verwerfen“', items.map((c) => c.baseSrc || 'unknown'), sourceName)
        : select('place', 'Ort', items.flatMap(placesOf), (k) => k, (a, b) => a.localeCompare(b, SK.LANG))}
      ${select('year', dates ? 'Vorgeschlagenes Jahr' : 'Jahr', choices.map((h) => h.year), (k) => k === 'unknown' ? t('Unbekannt') : k, (a, b) => (+b || 0) - (+a || 0))}
      <label>${esc(t('Suche'))}<input type="search" class="filter-in" name="query" placeholder="${esc(t(dates ? 'Datei oder Ordner' : 'Ort, Datei, Ordner'))}"></label>
      ${peopleField()}
      <strong aria-live="polite"></strong>
      <button type="reset" class="btn">${icon('refresh')}${esc(t('Zurücksetzen'))}</button>
      ${reviewButtons('Schnell prüfen')}
    </form>`;
  }

  function reviewMatch(kind, filters) {
    const { source, base, place, year, query } = filters;
    const byPerson = peopleMatch(filters);
    const needle = query.trim().toLowerCase();
    return (c) => byPerson(c) && proposals(kind, c).some((h) => (!source || h.source === source) && (!year || h.year === year))
      && (!base || (c.baseSrc || 'unknown') === base)
      && (!place || placesOf(c).includes(place))
      && (!needle || [c.root, c.album, c.name, c.place, c.alt, ...placesOf(c)].some((s) => s?.toLowerCase().includes(needle)));
  }

  for (const [kind, d] of Object.entries(KIND)) {
    let filters = {};
    SK.VIEWS[d.route] = async (view) => {
      if (!admin()) { onlyAdmins(view, d.title); return; }
      view.innerHTML = `${tabs(kind)}<div class="head"><div><h1>${esc(t(d.title))}</h1><div class="sub">${esc(t('Wird geladen …'))}</div></div></div>${SK.loading()}`;
      const gen = (view.clGen = (view.clGen || 0) + 1);
      const here = () => SK.route().view === d.route && view.isConnected && view.clGen === gen;
      let items;
      const filterable = kind === 'dates' || kind === 'place';
      const status = loadStatus();
      try {
        [items] = await Promise.all([list(kind), filterable && loadNames()]);
      } catch (e) {
        $('.sub', view).textContent = t('Nicht erreichbar');
        return;
      }
      if (!here()) return;
      const paint = (items, st) => {
        const hint = kind === 'small' && st ? t('Fotos unter {w} × {h} Pixeln, meist Vorschaubilder: löschen oder behalten', { w: st.smallW, h: st.smallH }) : t(d.hint);
        view.innerHTML = `${tabs(kind)}<div class="head"><div><h1>${esc(t(d.title))}</h1><div class="sub">${items.length && !filterable ? `${esc(SK.pl(items.length, '{n} Foto', '{n} Fotos'))} · ` : ''}${esc(hint)}</div></div>
            ${items.length && !filterable ? reviewButtons('Schnell prüfen') : ''}</div>
          ${kind === 'orient' || kind === 'docs' ? checkLine(st) : ''}
          ${kind === 'dates' ? '<a href="#/hintergrund" class="dp-scan" data-date-progress hidden></a>' : ''}
          ${kind === 'docs' && st && !st.docs ? `<p class="cl-note">${icon('info')}<span>${esc(t('Es sind keine Dokumenten-Ordner eingestellt.'))}</span></p>` : ''}
          ${items.length ? `${filterable ? reviewFilters(kind, items, filters) : ''}<div class="cl-grid"></div>`
            : `<div class="empty">${icon(d.icon)}<h2>${esc(t('Alles aufgeräumt'))}</h2><p>${esc(t(d.empty))}</p></div>`}`;
        if (kind === 'dates') SK.refreshDateProgress?.();
        if (!items.length) { filters = {}; return; }
        const form = $('.cl-filters', view), grid = $('.cl-grid', view);
        const steps = $('[data-steps]', view), quick = $('[data-round]', view);
        let shown = items, matches, people;
        const draw = () => {
          if (form) {
            filters = { ...Object.fromEntries(new FormData(form)), people };
            matches = reviewMatch(kind, filters);
            shown = items.filter(matches);
            $('strong', form).textContent = t('{n} von {total}', { n: num(shown.length), total: num(items.length) });
            steps.disabled = quick.disabled = !shown.length;
          }
          grid.innerHTML = shown.length ? shown.map((c, i) => `<button type="button" class="cl-th" data-i="${i}" title="${esc(c.name)}">
              <span class="cl-pic"><img loading="lazy" alt="" src="${thumb(c)}"${kind === 'orient' ? ` style="--turn:${c.turn}deg" class="turned"` : ''}></span>
              <span class="cl-line">${cardLine(kind, c)}</span></button>`).join('') : `<div class="empty">${esc(t('Keine Treffer'))}</div>`;
        };
        if (form) {
          for (const field of form.elements) if (filters[field.name]) field.value = filters[field.name];
          people = bindPeople(form, items, filters.people, draw);
          bindFilters(form, draw);
        }
        draw();
        steps.onclick = () => review(kind, shown, 0);
        quick.onclick = () => round(kind, matches);
        grid.onclick = (e) => {
          const b = e.target.closest('[data-i]');
          if (b) review(kind, shown, +b.dataset.i);
        };
      };
      const initial = C.status;
      paintReview[kind] = async (recheck = false) => {
        if (!here() || (recheck && full)) return;
        if (recheck) {
          // A confirmed date may change the interpolation for neighboring files.
          // Discard a slow refresh if the user has started another review.
          const version = counted, previous = L[kind];
          const current = () => here() && !full && counted === version && L[kind] === previous;
          const fresh = await list(kind, current).catch(() => null);
          if (!fresh || !here() || full || fresh !== L[kind] || JSON.stringify(previous) === JSON.stringify(fresh)) return;
        }
        const field = $('.cl-filters', view)?.contains(document.activeElement) ? document.activeElement : null;
        paint(L[kind], C.status);
        if (field?.name) {
          const next = $('.cl-filters', view)?.elements.namedItem(field.name);
          next?.focus({ preventScroll: true });
          if (next && field.type === 'search') next.setSelectionRange(field.selectionStart, field.selectionEnd);
        }
      };
      paint(L[kind], initial);
      await status;
      if (!here()) return;
      if (initial !== C.status && !full && ['small', 'orient', 'docs'].includes(kind)) paint(L[kind], C.status);
      // while the picture check works (a rescan for documents), what it finds comes into the list;
      // decisions on their way stay out (list), a decision open in front is not disturbed
      const checking = (st) => (kind === 'orient' || kind === 'docs') && st?.on && st.todo > 0 && st.done < st.todo;
      if (!checking(C.status)) return;
      const keyOf = (l, st) => JSON.stringify([l.map((c) => c.id), st?.done, st?.todo, st?.error]);
      let shown = keyOf(items, C.status);
      const tick = async () => {
        if (!here()) return;
        if (document.hidden || document.querySelector('.cl-full')) { setTimeout(tick, 20000); return; }
        let l;
        try { [l] = await Promise.all([list(kind), loadStatus(true)]); } catch { setTimeout(tick, 20000); return; }
        if (!here()) return;
        const k = keyOf(l, C.status);
        if (k !== shown) {
          shown = k;
          const y = window.scrollY;
          paint(l, C.status);
          window.scrollTo(0, y);
        }
        if (checking(C.status)) setTimeout(tick, 20000);
      };
      setTimeout(tick, 20000);
    };
  }

  // ---------------------------------------------------------------------------
  // Speech is a catalogue of recordings, not a backlog of decisions. In
  // particular, empty results and short transcripts can be worth revisiting.
  const speechStates = { text: 'Mit Text', empty: 'Ohne Text', failed: 'Fehlgeschlagen', waiting: 'Ausstehend', queued: 'In der Warteschlange' };
  const speechModels = (c) => c.model ? c.model.split(' + ') : [];
  function speechFilters(items, saved) {
    const select = (name, title, opts) => `<label>${t(title)}<select class="filter-in" name="${name}"><option value="">${t('Alle')}</option>${opts.map(([key, label]) =>
      `<option value="${esc(key)}">${esc(label)}</option>`).join('')}</select></label>`;
    const field = (name, title, type = 'date') => type === 'date'
      ? `<div class="dt-filter"><span>${t(title)}</span>${dateUI.field('date', title, `class="filter-in" name="${name}"`)}</div>`
      : `<label>${t(title)}<input type="number" class="filter-in" name="${name}" min="0" inputmode="numeric"></label>`;
    const models = new Set(items.flatMap(speechModels));
    if (saved.model) models.add(saved.model);
    const places = [...new Set(items.flatMap((c) => SK.placeNames(itemOf(c) || {})))].sort((a, b) => a.localeCompare(b, SK.LANG));
    return `<form class="cl-filters sp-filters">
      ${peopleField()}
      <label>${t('Ort')}<input type="search" class="filter-in" name="place" list="sp-places" autocomplete="off" placeholder="${t('Alle')}">
        <datalist id="sp-places">${places.map((p) => `<option value="${esc(p)}"></option>`).join('')}</datalist></label>
      ${select('model', 'Modell', [...models].sort().map((m) => [m, m]))}
      ${field('from', 'Aufnahme von')}${field('to', 'Aufnahme bis')}
      ${field('heardFrom', 'Transkribiert von')}${field('heardTo', 'Transkribiert bis')}
      ${select('state', 'Ergebnis', Object.entries(speechStates).map(([k, v]) => [k, t(v)]))}
      ${select('kind', 'Art', [['video', t('Video')], ['live', t('Live Photo')]])}
      ${field('minWords', 'Wörter ab', 'number')}${field('maxWords', 'Wörter bis', 'number')}
      <strong aria-live="polite"></strong>
      <button type="reset" class="btn">${icon('refresh')}${t('Zurücksetzen')}</button>
      <button type="button" class="btn" data-all></button>
      <button type="button" class="btn primary" data-retry>${icon('refresh')}<span></span></button>
    </form>`;
  }

  function speechMatch(f) {
    const byPerson = peopleMatch(f), place = lower(f.place);
    // Captures are wall-clock dates stored as UTC. Recognition times are real
    // instants, displayed in local time. Both end dates include the whole day.
    const start = f.heardFrom && new Date(f.heardFrom + 'T00:00:00');
    const end = f.heardTo && new Date(f.heardTo + 'T00:00:00');
    if (end) end.setDate(end.getDate() + 1);
    return (c) => {
      const it = itemOf(c);
      if (!it || !byPerson(c) || place && !SK.placeNames(it).some((name) => lower(name).includes(place))) return false;
      if (f.kind && (it.k === 2 ? 'video' : 'live') !== f.kind) return false;
      if (f.state && c.state !== f.state || f.model && !speechModels(c).includes(f.model)) return false;
      if (f.from || f.to) {
        const day = it.t && new Date(it.t * 1000).toISOString().slice(0, 10);
        if (!day || f.from && day < f.from || f.to && day > f.to) return false;
      }
      const done = c.state === 'text' || c.state === 'empty';
      if ((start || end || f.minWords || f.maxWords) && !done) return false;
      if ((start || end) && (!c.at || start && c.at * 1000 < start || end && c.at * 1000 >= end)) return false;
      return (!f.minWords || c.words >= +f.minWords) && (!f.maxWords || c.words <= +f.maxWords);
    };
  }

  function speechCard(c, checked) {
    const it = itemOf(c), queued = c.state === 'queued';
    if (!it) return ''; // removed since the list was loaded
    const when = c.at && new Date(c.at * 1000).toLocaleString(window.skLocale, { dateStyle: 'medium', timeStyle: 'short' });
    const details = [c.model, when].filter(Boolean).join(' · ');
    const stamp = [it.t && SK.fmtDay(it.t), it.p].filter(Boolean).join(' · ');
    return `<article class="cl-th sp-card">
      <label><input type="checkbox" value="${esc(c.id)}"${checked ? ' checked' : ''}${queued ? ' disabled' : ''}>
        <span class="cl-pic"><img loading="lazy" decoding="async" alt="" src="${thumb(c)}"></span>
        <span class="sp-copy"><b>${esc(c.name)}</b><span>${esc(stamp)}</span>
          <strong>${c.state === 'text' ? SK.pl(c.words, '{n} Wort', '{n} Wörter') : t(speechStates[c.state])}</strong>
          ${c.preview ? `<span class="sp-preview">${esc(c.preview)}</span>` : ''}
          <small>${esc(details)}</small></span>
      </label>${SK.reviewTab(c.id)}
    </article>`;
  }

  let speechSaved = {};
  SK.VIEWS.sprachepruefen = async (view) => {
    if (!admin()) { onlyAdmins(view, 'Spracherkennung'); return; }
    view.innerHTML = `${tabs('speech')}<div class="head sp-head"><div><h1>${t('Spracherkennung')}</h1>
      <div class="sub">${t(speechHint)}</div></div>
      <button type="button" class="btn icon" data-reload title="${t('Aktualisieren')}">${icon('refresh')}</button></div>
      <section class="sp-results">${SK.loading()}</section>`;
    const root = $('.sp-results', view), reload = $('[data-reload]', view);
    const selected = new Set();
    if (!speechOn()) { root.textContent = t('Spracherkennung ist ausgeschaltet'); reload.hidden = true; return; }
    async function load() {
      reload.disabled = true;
      let items;
      try {
        const [r] = await Promise.all([SK.reviewRead(() => api('/api/admin/cleanup/speech')), loadNames()]);
        items = r.items.filter((c) => itemOf(c));
      } catch {
        if (root.isConnected) { root.textContent = t('Nicht erreichbar'); reload.disabled = false; }
        return;
      }
      if (!root.isConnected) return;
      reload.disabled = false;
      root.innerHTML = speechFilters(items, speechSaved) + '<div class="sp-grid"></div><button class="btn sp-more" type="button"></button>';
      const form = $('form', root), grid = $('.sp-grid', root), more = $('.sp-more', root);
      const all = $('[data-all]', form), retry = $('[data-retry]', form);
      for (const field of form.elements) {
        const saved = speechSaved[field.name];
        if (saved) field.value = field.dataset.dt ? dateUI.dateText(saved) : saved;
      }
      let shown, eligible, limit;
      function actions() {
        $('strong', form).textContent = t('{n} von {total}', { n: num(shown.length), total: num(items.length) });
        all.textContent = t(selected.size ? 'Auswahl aufheben' : 'Alle auswählen');
        all.disabled = !eligible.length;
        retry.disabled = !selected.size || !form.checkValidity();
        $('span', retry).textContent = t('Neu anhören ({n})', { n: num(selected.size) });
      }
      function page() {
        const next = shown.slice(limit, limit + 60);
        grid.insertAdjacentHTML('beforeend', next.map((c) => speechCard(c, selected.has(c.id))).join(''));
        limit += next.length;
        more.hidden = limit >= shown.length;
        more.textContent = t('Mehr anzeigen');
      }
      function draw() {
        speechSaved = { ...Object.fromEntries(new FormData(form)), people };
        const filters = { ...speechSaved };
        for (const field of $$('[data-dt]', form)) {
          filters[field.name] = dateUI.read(field);
          if (filters[field.name]) speechSaved[field.name] = filters[field.name];
        }
        shown = form.checkValidity() ? items.filter(speechMatch(filters)) : [];
        eligible = shown.filter((c) => c.state !== 'queued').map((c) => c.id);
        // Never submit a hidden selection after changing the filters.
        const allowed = new Set(eligible);
        for (const id of selected) if (!allowed.has(id)) selected.delete(id);
        grid.innerHTML = shown.length ? '' : `<div class="empty">${t('Keine Treffer')}</div>`;
        limit = 0;
        page();
        actions();
      }
      const people = bindPeople(form, items, speechSaved.people, draw);
      bindFilters(form, draw);
      root.skTrash = (gone) => {
        items = items.filter((c) => !gone.has(c.id));
        draw();
      };
      more.onclick = page;
      grid.onchange = ({ target }) => {
        if (target.checked) selected.add(target.value); else selected.delete(target.value);
        actions();
      };
      all.onclick = () => {
        if (selected.size) selected.clear(); else for (const id of eligible) selected.add(id);
        for (const box of $$('input', grid)) box.checked = selected.has(box.value);
        actions();
      };
      retry.onclick = async () => {
        const ids = [...selected].filter((id) => S.byId.has(id));
        if (ids.length !== selected.size) { draw(); toast(t('Die Auswahl hat sich geändert. Bitte erneut prüfen.')); return; }
        if (!ids.length || !await ui.confirmDlg(t('Sprache für {n} Aufnahmen neu erkennen?', { n: num(ids.length) }),
          t('Die Tonspuren gehen sofort an den eingerichteten Dienst. Bisherige Texte werden ersetzt. Auch Videobeschreibungen können sich ändern.'),
          t('Neu anhören')) || !form.isConnected) return;
        reload.disabled = true;
        root.inert = true;
        // Bound each request and its undo record, even on large libraries.
        let changed = 0;
        for (let i = 0; i < ids.length; i += 500) {
          const batch = ids.slice(i, i + 500);
          const r = await ui.call('/api/admin/speech', { ids: batch });
          if (!r) break;
          changed += r.changed;
          for (const id of batch) selected.delete(id);
        }
        if (changed) toast(t('{n} von {total} zur Spracherkennung vorgemerkt', { n: num(changed), total: num(ids.length) }));
        root.inert = false;
        if (root.isConnected) await load();
      };
      draw();
    }
    reload.onclick = load;
    await load();
  };

  // ---------------------------------------------------------------------------
  // Manual, unlocated cities are already groups. Only additional rules
  // need saving. Clearing a rule leaves individual assignments in place.
  SK.VIEWS.virtuelleorte = async (view) => {
    const title = t('Virtuelle Orte');
    if (!admin()) { onlyAdmins(view, 'Virtuelle Orte'); return; }
    view.innerHTML = tabs('virtual') + SK.loading();
    const data = await api('/api/admin/virtual-places');
    if (SK.route().view !== 'virtuelleorte') return;
    const groups = data.places.filter((p) => p.virtual);
    const rules = new Map((data.rules || []).map((r) => [r.name, r]));
    const create = t('Neuer virtueller Ort');
    const merge = t('Zusammenführen'), rename = t('Umbenennen');
    view.innerHTML = `${tabs('virtual')}
      <div class="head"><div><h1>${esc(title)}</h1><div class="sub">${esc(t(virtualHint))}</div></div></div>
      <div class="vp-tools"><input type="search" class="filter-in" placeholder="${esc(t('Ort filtern …'))}">
        <button type="button" class="btn" data-merge ${groups.length < 2 ? 'disabled' : ''}>${icon('merge')}${esc(merge)}</button>
        <button type="button" class="btn primary" data-create aria-label="${esc(create)}">${icon('plus')}<span>${esc(create)}</span><span>${esc(t('Anlegen'))}</span></button></div>
      <p class="cl-note">${icon('info')}${esc(t('Ortsnamen ohne GPS erscheinen hier automatisch, auch aus Importen. Gleichnamige Orte zählen immer dazu.'))}</p>
      <div class="cl-cards vp-list"></div>`;
    const list = $('.vp-list', view), filter = $('.vp-tools input', view);
    const matches = (name, q) => {
      const rule = rules.get(name);
      return [name, ...(rule?.aliases || []), ...(rule?.sources || [])].some((s) => s.toLowerCase().includes(q));
    };
    const draw = () => {
      const q = filter.value.trim().toLowerCase();
      list.innerHTML = groups.map((p, i) => {
        if (!matches(p.name, q)) return '';
        const rule = rules.get(p.name);
        const details = [num(p.count), ...(rule?.aliases || []), ...(rule?.sources || []),
          ...(rule?.fences || []).map((f) => `${num(f.radiusKm)} km`)];
        return `<div class="cl-card vp-row"><button type="button" class="cl-card-main" data-group="${i}">${icon('edit')}
          <span class="qk-text"><b>${esc(p.name)}</b><small>${esc(details.join(' · '))}</small></span></button>
          ${p.count ? `<a class="btn" href="#/ort/${encodeURIComponent(p.name)}">${esc(t('Anzeigen'))}${icon('right')}</a>` : ''}</div>`;
      }).join('') || `<p class="muted">${esc(t('Keine Orte.'))}</p>`;
      for (const b of $$('[data-group]', list)) b.onclick = () => edit(groups[+b.dataset.group].name);
    };
    const submit = async (dlg, body) => {
      const buttons = $$('button', dlg.foot);
      if (buttons.some((b) => b.disabled)) return;
      buttons.forEach((b) => b.disabled = true);
      const r = await ui.call('/api/admin/virtual-places', body);
      buttons.forEach((b) => b.disabled = false);
      if (!r) return;
      dlg.close();
      await SK.loadItems();
      if (SK.route().view === 'virtuelleorte') SK.render();
    };
    const formerHint = t('Bisherige Namen gelten auch für künftige Importe. Die Originaldaten bleiben unverändert.');
    const renamePlace = (name) => {
      const dlg = ui.dialog(rename, `<form class="adm-form vp-form">
        <label class="adm-f"><span class="lbl">${esc(t('Neuer Name'))}</span><input name="city" required value="${esc(name)}"></label>
        <p class="adm-text">${esc(formerHint)}</p></form>`);
      const f = $('form', dlg.body);
      dlg.foot.innerHTML = `<span class="grow"></span><button class="btn primary" data-rename>${esc(rename)}</button>`;
      const save = $('[data-rename]', dlg.foot);
      const validate = () => { save.disabled = !f.city.value.trim() || f.city.value.trim() === name; };
      f.city.oninput = validate;
      validate();
      f.onsubmit = (e) => { e.preventDefault(); submit(dlg, { from: [name], name: f.city.value.trim() }); };
      save.onclick = () => f.requestSubmit();
      f.city.select();
    };
    const mergePlaces = () => {
      const dlg = ui.dialog(merge, `<div class="adm-form vp-form">
        <label class="adm-f"><span class="lbl">${esc(t('Mindestens zwei Orte auswählen'))}</span>
          <input type="search" placeholder="${esc(t('Ort filtern …'))}"></label>
        <div class="vp-sources">${groups.map((p, i) => `<label><input type="checkbox" value="${i}">${esc(p.name)} · ${num(p.count)}</label>`).join('')}</div>
        <label class="adm-f"><span class="lbl">${esc(t('Welcher Name bleibt?'))}</span><select disabled></select></label>
        <p class="adm-text">${esc(formerHint)}</p></div>`);
      const selected = new Set(), target = $('select', dlg.body);
      dlg.foot.innerHTML = `<span class="grow"></span><button class="btn primary" data-save disabled></button>`;
      const save = $('[data-save]', dlg.foot);
      const update = () => {
        const keep = target.value;
        target.replaceChildren(...[...selected].map((s) => new Option(s, s)));
        if (selected.has(keep)) target.value = keep;
        target.disabled = save.disabled = selected.size < 2;
        save.textContent = `${merge} (${num(selected.size)})`;
      };
      update();
      $('input[type=search]', dlg.body).oninput = (e) => {
        const q = e.target.value.trim().toLowerCase();
        for (const input of $$('.vp-sources input', dlg.body)) input.parentElement.hidden = !matches(groups[+input.value].name, q);
      };
      $('.vp-sources', dlg.body).onchange = (e) => {
        const name = groups[+e.target.value].name;
        if (e.target.checked) selected.add(name); else selected.delete(name);
        update();
      };
      save.onclick = async () => {
        const from = [...selected], name = target.value;
        const question = t('„{names}“ unter „{name}“ zusammenführen? Alle Zuordnungen und GPS-Bereiche bleiben erhalten. Dies lässt sich nicht rückgängig machen.',
          { names: from.join(', '), name });
        if (await ui.confirmDlg(merge, question, merge)) await submit(dlg, { from, name });
      };
    };
    const edit = (name = '') => {
      const rule = rules.get(name), aliases = rule?.aliases || [];
      const selected = new Set(rule?.sources || []);
      const fixed = new Set([name, ...aliases].map((s) => s.toLowerCase()));
      const known = [...new Set([...selected, ...(data.sources || [])])].filter((s) => !fixed.has(s.toLowerCase()));
      const dlg = ui.dialog(name || create, `<form class="adm-form vp-form">
        ${name ? `<button type="button" class="btn" data-rename>${icon('edit')}${esc(rename)}</button>` :
          `<label class="adm-f"><span class="lbl">${esc(t('Name'))}</span><input name="city" required></label>`}
        ${aliases.length ? `<div class="adm-f"><span class="lbl">${esc(t('Bisherige Namen'))}</span>${esc(aliases.join(' · '))}</div>` : ''}
        <div class="adm-f"><label class="lbl" for="vp-filter">${esc(t('Bekannte Orte'))}</label>
          <input id="vp-filter" type="search" placeholder="${esc(t('Ort filtern …'))}">
          <div class="vp-sources">${known.map((s, i) => `<label><input type="checkbox" value="${i}" ${selected.has(s) ? 'checked' : ''}>${esc(s)}</label>`).join('') || esc(t('Keine Orte.'))}</div></div>
        <button class="btn" type="button" data-add-area>${icon('plus')}${esc(t('GPS-Bereich hinzufügen'))}</button></form>`);
      const f = $('form', dlg.body), addArea = $('[data-add-area]', f);
      const canReset = rule && (!rule.renamed || rule.sources?.length || rule.fences?.length);
      dlg.foot.innerHTML = `${canReset ? `<button type="button" class="btn" data-reset>${esc(t('Zurücksetzen'))}</button>` : ''}
        <span class="grow"></span><button type="button" class="btn primary" data-save>${esc(t('Speichern'))}</button>`;
      let dirty = false;
      const renameButton = $('[data-rename]', f);
      if (renameButton) renameButton.onclick = async () => {
        if (dirty && !await ui.confirmDlg(rename, t('Ungespeicherte Änderungen verwerfen?'), t('Änderungen verwerfen'))) return;
        dlg.close();
        renamePlace(name);
      };
      $('#vp-filter', f).oninput = (e) => {
        const q = e.target.value.trim().toLowerCase();
        for (const el of $$('.vp-sources label', f)) el.hidden = !el.textContent.toLowerCase().includes(q);
      };
      $('.vp-sources', f).onchange = (e) => {
        dirty = true;
        const source = known[+e.target.value];
        if (e.target.checked) selected.add(source); else selected.delete(source);
      };
      const addFence = (fence) => {
        const area = document.createElement('div');
        area.className = 'adm-f vp-area';
        area.innerHTML = `<div class="adm-row2"><span class="lbl grow">${esc(t('GPS-Bereich'))}</span>
          <button type="button" class="btn ghost" data-remove>${esc(t('Entfernen'))}</button></div>
          <small class="muted">${esc(t('Auf der Karte den Mittelpunkt wählen oder Koordinaten eingeben.'))}</small>
          <div class="adm-map"></div>
          <div class="vp-coords">${[['lat', 'Breite', -90, 90], ['lon', 'Länge', -180, 180], ['radiusKm', 'Radius (km)', 0.001, 20040]].map(([key, label, min, max]) =>
            `<label>${esc(t(label))}<input type="number" step="any" min="${min}" max="${max}" name="${key}" required value="${fence?.[key] ?? (key === 'radiusKm' ? 5 : '')}"></label>`).join('')}</div>`;
        addArea.before(area);
        const [lat, lon, radius] = $$('input', area);
        const el = $('.adm-map', area);
        let map, circle;
        $('[data-remove]', area).onclick = () => { dirty = true; map?.remove(); area.remove(); };
        area.oninput = () => { dirty = true; };
        if (!window.L) { el.hidden = true; return; }
        map = window.L.map(el, { attributionControl: false }).setView([51.2, 10.4], 5);
        SK.tileLayer().addTo(map);
        const drawFence = () => {
          circle?.remove();
          if (![lat, lon, radius].every((x) => x.validity.valid)) return;
          circle = window.L.circle([+lat.value, +lon.value], { radius: 1000 * radius.value, color: '#e39816' }).addTo(map);
          map.fitBounds(circle.getBounds(), { padding: [10, 10], maxZoom: 16 });
        };
        map.on('click', (e) => {
          dirty = true;
          lat.value = e.latlng.lat.toFixed(5);
          lon.value = e.latlng.wrap().lng.toFixed(5);
          drawFence();
        });
        if (!fence) {
          const it = S.items.find((x) => x.la !== undefined && (x.vp?.includes(name) || selected.has(x.p)));
          if (it) map.setView([it.la, it.lo], 11);
        }
        area.onchange = drawFence;
        requestAnimationFrame(() => { if (area.isConnected) { map.invalidateSize(); drawFence(); } });
      };
      for (const fence of rule?.fences || []) addFence(fence);
      addArea.onclick = () => { dirty = true; addFence(); addArea.scrollIntoView({ block: 'nearest' }); };
      const save = async (reset) => {
        const city = name || f.city.value.trim();
        if (!reset && !f.reportValidity()) return;
        if (!city) { toast(t('Ortsname fehlt')); return; }
        if (!name && groups.some((p) => p.name.toLowerCase() === city.toLowerCase())) {
          toast(t('Dieser virtuelle Ort existiert bereits.')); return;
        }
        if (reset && !await ui.confirmDlg(name, t('Zusätzliche Orte und GPS-Bereiche entfernen? Bisherige Namen und einzelne Zuordnungen bleiben erhalten.'), t('Zurücksetzen'))) return;
        const fences = reset ? [] : $$('.vp-area', f).map((area) => Object.fromEntries($$('input', area).map((el) => [el.name, +el.value])));
        await submit(dlg, { name: city, reset, aliases, sources: [...selected], fences });
      };
      f.onsubmit = (e) => { e.preventDefault(); save(false); };
      $('[data-save]', dlg.foot).onclick = () => save(false);
      $('[data-reset]', dlg.foot)?.addEventListener('click', () => save(true));
    };
    filter.oninput = draw;
    $('[data-create]', view).onclick = () => edit();
    $('[data-merge]', view).onclick = mergePlaces;
    draw();
  };

  // places from positions: groups of files by their place name now and the one
  // of their position; taken over as a whole or picked out (an edit, undoable)
  // ---------------------------------------------------------------------------
  const GEO_STRIP = 8;
  // left out by hand and shown whole, by group (place now, place by GPS): kept when the page is drawn anew
  const geoOff = new Map(), geoOpen = new Set();
  const geoKey = (g) => `${g.place}\u0000${g.geo}\u0000${g.near ? 1 : 0}`;
  SK.VIEWS.ortegps = async (view) => {
    if (!admin()) { onlyAdmins(view, 'Orte aus GPS'); return; }
    const title = t('Orte aus GPS');
    view.innerHTML = `${tabs('geo')}<div class="head"><div><h1>${esc(title)}</h1><div class="sub">${esc(t('Wird geladen …'))}</div></div></div>${SK.loading()}`;
    let r;
    try {
      r = await api('/api/admin/geo/groups');
    } catch (e) {
      $('.sub', view).textContent = t('Nicht erreichbar');
      return;
    }
    if (SK.route().view !== 'ortegps' || !view.isConnected) return;
    const st = r.status || {};
    const groups = r.groups || [];
    const open = { has: (i) => geoOpen.has(geoKey(groups[i])), add: (i) => geoOpen.add(geoKey(groups[i])), delete: (i) => geoOpen.delete(geoKey(groups[i])) };
    const off = { get: (i) => geoOff.get(geoKey(groups[i])), has: (i) => geoOff.has(geoKey(groups[i])),
      set: (i, v) => geoOff.set(geoKey(groups[i]), v), delete: (i) => geoOff.delete(geoKey(groups[i])) };
    const idsOf = (i) => groups[i].ids.filter((id) => !off.get(i)?.has(id));
    const note = () => {
      if (st.mode === 'off') return `<p class="cl-note">${icon('info')}<span>${esc(t('Ortsnamen aus Positionen sind aus (Einstellungen → Orte).'))}</span></p>`;
      if (st.mode === 'offline' && !st.data) return `<p class="cl-note bad">${icon('warn')}<span>${esc(t('Die Ortsliste fehlt: unter Einstellungen → Orte laden.'))}</span></p>`;
      if (st.mode === 'offline' && st.loading) return `<p class="cl-note">${icon('info')}<span>${esc(t('Die Ortsliste wird geladen …'))}</span></p>`;
      if (st.error) return `<p class="cl-note bad">${icon('warn')}<span>${esc(t(st.error))}</span></p>`;
      if (st.mode === 'online' && S.status?.geoTodo && S.status.geoDone < S.status.geoTodo) {
        return `<p class="cl-note">${icon('info')}<span>${esc(t('Der Dienst wird noch gefragt: {d} von {n} Fotos haben einen Ortsnamen.', { d: num(S.status.geoDone), n: num(S.status.geoTodo) }))}</span></p>`;
      }
      return '';
    };
    const thumbOf = (id) => { const it = S.byId.get(id); return it ? SK.thumbURL(it) : `/t/${id}/s.jpg`; };
    const from = (g) => (g.place ? esc(g.place) : `<i>${esc(t('ohne Ort'))}</i>`);
    const group = (g, i) => {
      const whole = open.has(i);
      const ids = whole ? g.ids : g.ids.slice(0, GEO_STRIP);
      const n = idsOf(i).length;
      return `<section class="geo-g" data-g="${i}">
        <div class="geo-h"><span class="geo-names">${from(g)} ${icon('right')} <b>${esc(g.geo)}</b>${g.near ? ` <span class="muted">(${esc(t('ungefähr'))})</span>` : ''}</span>
          <span class="muted">${esc(SK.pl(g.ids.length, '{n} Foto', '{n} Fotos'))}</span>
          <span class="geo-btns">${g.ids.length > GEO_STRIP || whole ? `<button type="button" class="btn" data-gopen>${esc(whole ? t('Weniger') : t('Alle zeigen'))}</button>` : ''}
          <button type="button" class="btn primary" data-gapply ${n ? '' : 'disabled'}>${icon('check')}<span>${esc(t('Übernehmen'))}${n !== g.ids.length ? ` (${num(n)})` : ''}</span></button></span></div>
        <div class="${whole ? 'cl-grid' : 'geo-strip'}">${ids.map((id) => `<button type="button" class="cl-th${off.get(i)?.has(id) ? ' geo-off' : ''}" data-id="${esc(id)}" title="${esc(t('Antippen: auslassen oder wieder mitnehmen'))}">
          <span class="cl-pic"><img loading="lazy" alt="" src="${thumbOf(id)}"></span></button>`).join('')}
          ${!whole && g.ids.length > GEO_STRIP ? `<button type="button" class="cl-th geo-more" data-gopen><span class="cl-pic">+${num(g.ids.length - GEO_STRIP)}</span></button>` : ''}</div>
      </section>`;
    };
    const draw = () => {
      const none = groups.map((g, i) => [g, i]).filter(([g]) => g.ids.length && g.none && !g.near);
      const near = groups.map((g, i) => [g, i]).filter(([g]) => g.ids.length && g.near);
      const other = groups.map((g, i) => [g, i]).filter(([g]) => g.ids.length && !g.none);
      const files = (l) => l.reduce((s, [g]) => s + g.ids.length, 0);
      const y = window.scrollY;
      view.innerHTML = `<div class="geo-page">${tabs('geo')}<div class="head"><div><h1>${esc(title)}</h1><div class="sub">${esc(t('Ortsnamen aus der GPS-Position übernehmen. Antippen lässt ein Foto aus; Übernehmen ändert den Ort (rückgängig über den Verlauf) und sortiert die Dateien nach den Regeln ein.'))}</div></div>
          <div class="tools">${none.length > 1 ? `<button class="btn primary" data-gall>${icon('check')}<span>${esc(t('Alle ohne Ort übernehmen'))} (${num(files(none))})</span></button>` : ''}</div></div>
        ${note()}
        ${none.length ? `<h2 class="geo-sec">${esc(t('Ohne Ort'))} <span class="muted">${num(files(none))}</span></h2>${none.map(([g, i]) => group(g, i)).join('')}` : ''}
        ${near.length ? `<h2 class="geo-sec">${esc(t('Ohne Ort und ohne Position'))} <span class="muted">${num(files(near))}</span></h2>
          <p class="cl-note">${icon('info')}<span>${esc(t('Ungefähr: der Ort der Fotos, die zur selben Zeit entstanden sind (mit derselben Kamera bis 3 Stunden davor oder danach, mit einer anderen bis 1 Stunde).'))} <a class="link" href="#/ortepruefen">${esc(t('Einzeln prüfen'))}</a></span></p>
          ${near.map(([g, i]) => group(g, i)).join('')}` : ''}
        ${other.length ? `<h2 class="geo-sec">${esc(t('Anderer Ort als laut GPS'))} <span class="muted">${num(files(other))}</span></h2>
          <p class="cl-note">${icon('info')}<span>${esc(t('Oft stimmt beides: der Ordner nennt die Stadt, die Position den Nachbarort. Nur übernehmen, was wirklich besser ist.'))}</span></p>
          ${other.map(([g, i]) => group(g, i)).join('')}` : ''}
        ${!none.length && !near.length && !other.length ? `<div class="empty">${icon('pin')}<h2>${esc(t('Alles aufgeräumt'))}</h2><p>${esc(t('Alle Fotos mit Position haben den Ort, den die Position nennt.'))}</p></div>` : ''}</div>`;
      $('.geo-page', view).onclick = onClick;
      window.scrollTo(0, y);
    };
    let warnings = []; // of the edits (not written into the files, not filed …)
    const apply = async (i) => {
      const g = groups[i];
      const ids = idsOf(i);
      if (!ids.length) return 0;
      const res = await ui.call('/api/admin/edit', { ids, place: g.geo });
      if (!res) return 0;
      warnings.push(...(res.warnings || []));
      // what is left out stays in the group, still left out
      g.ids = g.ids.filter((id) => !ids.includes(id));
      open.delete(i);
      return ids.length;
    };
    const onClick = async (e) => {
      const sec = e.target.closest('[data-g]');
      if (e.target.closest('[data-gall]')) {
        const todo = groups.map((g, i) => i).filter((i) => groups[i].none && !groups[i].near && idsOf(i).length);
        const n = todo.reduce((s, i) => s + idsOf(i).length, 0);
        if (!(await ui.confirmDlg(t('Orte übernehmen'), t('{n} Fotos ohne Ort bekommen den Ort laut GPS. Fortfahren?', { n: num(n) }), t('Übernehmen')))) return;
        let done = 0;
        warnings = [];
        for (const i of todo) done += await apply(i);
        ui.report({ warnings }, t('{n} Fotos: Ort laut GPS übernommen', { n: num(done) }));
        draw();
        ui.refreshAfter();
        return;
      }
      if (!sec) return;
      const i = +sec.dataset.g;
      if (e.target.closest('[data-gopen]')) {
        if (open.has(i)) open.delete(i); else open.add(i);
        draw();
        return;
      }
      if (e.target.closest('[data-gapply]')) {
        const n = idsOf(i).length;
        warnings = [];
        if (await apply(i)) {
          ui.report({ warnings }, t('{n} Fotos: {p}', { n: num(n), p: groups[i].geo }));
          draw();
          ui.refreshAfter();
        }
        return;
      }
      const th = e.target.closest('[data-id]');
      if (th) {
        if (!off.has(i)) off.set(i, new Set());
        const s = off.get(i);
        if (s.has(th.dataset.id)) s.delete(th.dataset.id); else s.add(th.dataset.id);
        draw();
      }
    };
    draw();
  };

  // ---------------------------------------------------------------------------
  // deciding: in the background; the next file shows at once
  // ---------------------------------------------------------------------------
  // each decision is sent at once, not after the one before is through: the server queues the
  // work in the order it came, and decisions on different files do not wait for each other
  // (a rotation takes a small machine several seconds; waiting for it kept the decisions after
  // it unsent on the phone, while the counts still had them)
  const acts = new Set();
  const later = (fn) => {
    const p = Promise.resolve().then(fn);
    acts.add(p);
    p.catch(() => {}).finally(() => acts.delete(p));
    return p;
  };
  const allSettled = () => Promise.allSettled([...acts]);
  let reload = 0;
  const reloadSoon = () => {
    clearTimeout(reload);
    reload = setTimeout(async () => {
      try {
        await SK.loadItems(true);
        if (SK.Viewer.open_) return;
        if (SK.route().view === 'orte') $('#pc')?.skRefresh?.();
        else if (SK.route().view === 'ort' || (SK.galleryPage() && !SK.refreshGallery())) SK.rerender();
      } catch { /* the next status poll retries */ }
    }, 750);
  };

  // a change that went through for the file: else its warnings are shown and it counts as not done
  const applied = (r) => {
    if (!r || r.changed > 0) return r;
    ui.report(r, t('Nichts geändert'));
    return null;
  };
  // the history entry the queued work made (to undo it as recorded: a renamed file gets its name back)
  const historyOf = async (op, kind) => {
    const h = await api(`/api/admin/history?kind=${kind}&limit=30`).catch(() => null);
    return h?.changes?.find((c) => c.op === op && c.canUndo)?.id || '';
  };

  // what a decision does and how it is undone; null: nothing was done
  const ACTS = {
    async rotate(c, deg) {
      const r = applied(await ui.call('/api/admin/rotate', { ids: [c.id], deg }));
      return r && { undo: () => ui.call('/api/admin/rotate', { ids: [c.id], deg: 360 - deg }).then(applied) };
    },
    async keep(kind, c) {
      const r = await ui.call(`/api/admin/cleanup/${kind}/keep`, { ids: [c.id] });
      return r && { undo: () => ui.call(`/api/admin/cleanup/${kind}/keep`, { ids: [c.id], undo: true }) };
    },
    async trash(c) {
      // gone already (deleted as a duplicate meanwhile …): nothing left to do, nothing to undo
      const r0 = await ui.call('/api/trash/delete', { ids: [c.id] }, {
        quiet: (m) => m === 'keine Elemente', onAccepted: () => SK.reviewTrash([c.id]),
      });
      if (!r0 || r0.warnings?.length) SK.reviewRestored([c.id]);
      if (r0?.quiet || (r0?.ok && !r0.changed && !r0.warnings?.length)) return { undo: async () => ({ ok: true }) };
      const r = applied(r0);
      ui.trashCount();
      return r && { undo: () => ui.call('/api/trash/restore', { ids: r.entries || [] }).then((u) => { if (u) SK.reviewRestored([c.id]); ui.trashCount(); return applied(u); }) };
    },
    async move(c) {
      const r = applied(await ui.call('/api/admin/move', { ids: [c.id], root: c.root, dir: c.dir }));
      // its history entry now, while it is among the newest
      const hid = r?.op ? await historyOf(r.op, 'move') : '';
      // the filing rules (when they file after edits) take it where documents belong
      if (r?.ids?.[c.id]) await ui.call('/api/admin/cleanup/docs/file', { ids: [r.ids[c.id]] });
      return r && {
        async undo() {
          const id = hid || (r.op && await historyOf(r.op, 'move'));
          if (!id) { toast(t('Nicht mehr rückgängig zu machen')); return null; }
          return ui.call(`/api/admin/history/${encodeURIComponent(id)}/undo`, {}).then(applied);
        },
      };
    },
  };

  // The receipt is enough to cancel a queued edit or undo the
  // exact saved change. Don't wait for the background status poll.
  const editAct = async (c, body, entry) => {
    const handle = (op) => ({
      undo: () => ui.call(`/api/admin/edit/${encodeURIComponent(op)}/undo`, {}, { priority: true }),
    });
    const r = await ui.call('/api/admin/edit', { ids: [c.id], ...body }, {
      onAccepted: ({ op }) => { if (op) entry?.accepted(handle(op)); },
    });
    if (entry?.reverted || (entry?.backing && r?.changed === 0)) return null;
    return applied(r) && handle(r.op);
  };
  // the place: only while the file still has none, when it had none
  ACTS.place = (c, fields, entry) => editAct(c, { ...fields, noPlaceOnly: c.from === 'near' }, entry);
  // the date confirmed: kept as an edit (exact from now on, also when the photos around go)
  ACTS.date = (c, taken, entry) => editAct(c, { taken }, entry);

  // the files of a quick round: the first dozen, those put off for later last
  const putOff = new Map(); // id -> order put off
  let putN = 0;
  const roundOf = (items) => {
    const off = items.filter((c) => putOff.has(c.id)).sort((a, b) => putOff.get(a.id) - putOff.get(b.id));
    return [...items.filter((c) => !putOff.has(c.id)), ...off].slice(0, ROUND);
  };
  async function round(kind, matches = () => true) {
    if (!admin()) return;
    let items;
    try {
      items = await list(kind);
    } catch {
      toast(t('Nicht erreichbar'));
      return;
    }
    if (!items.length) { toast(t(KIND[kind].empty)); return; }
    const shown = items.filter(matches);
    if (!shown.length) { toast(t('Keine Treffer')); return; }
    review(kind, roundOf(shown), 0, { round: true, matches });
  }

  // ---------------------------------------------------------------------------
  // full screen: one file at a time
  // ---------------------------------------------------------------------------
  let full = null;
  function review(kind, items, at, { round: isRound = false, matches = () => true } = {}) {
    full?.close();
    const d = KIND[kind];
    const immediate = kind === 'place' || kind === 'dates';
    const previews = kind === 'dates' ? S.datePreviews : S.placePreviews;
    const previewDate = (id, date, settled = false) => {
      const it = S.byId.get(id);
      if (it) {
        Object.assign(it, date);
        S.items = S.items.slice().sort((a, b) => b.t - a.t);
      }
      const preview = { date, settled };
      previews.set(id, preview);
      return preview;
    };
    const el = document.createElement('div');
    el.className = 'quiz dp-full cl-full';
    el.setAttribute('role', 'dialog');
    el.setAttribute('aria-modal', 'true');
    document.body.appendChild(el);
    document.body.classList.add('locked');
    let ids = items.map((c) => c.id), pos = at, ended = false, turn = null, picked = 0, undoing = false;
    const byId = new Map(items.map((c) => [c.id, c]));
    // Pending choices are available on the very next photo, before the
    // edit queue settles. Only successful choices go into browser storage.
    const knownPlaces = kind === 'place' ? [...new Set(S.items.flatMap((it) => it.vp || []))].slice(0, 8) : [];
    const recent = () => [...new Set([...done.slice(-12).reverse().filter((e) => !e.failed).map((e) => e.place),
      ...ui.recentPlaces(), ...knownPlaces].map(SK.canonicalPlace))].filter(Boolean).slice(0, 8);
    const done = []; // { id, what, act, round } in order, for "back"
    let roundNo = 0; // another round starts afresh: what the one before still sends counts there only
    const stats = { rotate: 0, trash: 0, move: 0, place: 0, date: 0, keep: 0, later: 0 };
    const cur = () => byId.get(ids[pos]);
    const close = () => {
      el.remove();
      removeEventListener('keydown', onKey, true);
      removeEventListener('resize', onResize);
      full = null;
      document.body.classList.remove('locked');
      // All reviews can show the remaining rows before background work finishes.
      paintReview[kind]?.();
      if (kind !== 'place') allSettled().then(() => paintReview[kind]?.(true));
      refreshCounts();
    };
    SK.layer(el, close);
    const title = isRound ? t(d.quick) : t(d.title);
    const top = `<div class="qz-top">${SK.reviewBack('header')}<b>${esc(title)}</b><span class="qz-prog"></span>${SK.Busy.mark()}
      <button class="btn ghost icon qz-x" data-x title="${esc(t('Schließen (Esc)'))}">${icon('x')}</button></div>`;
    const end = () => {
      ended = true;
      const left = (L[kind] || []).filter((c) => matches(c) && !done.some((x) => x.id === c.id && x.what !== 'later' && !x.failed)).length;
      const parts = [stats.rotate && t('{n} gedreht', { n: num(stats.rotate) }), stats.trash && t('{n} gelöscht', { n: num(stats.trash) }),
        stats.move && t('{n} zu den Dokumenten', { n: num(stats.move) }), stats.place && t('{n} Orte übernommen', { n: num(stats.place) }),
        stats.date && t('{n} Daten gespeichert', { n: num(stats.date) }),
        stats.keep && t(kind === 'dates' ? '{n} Vorschläge verworfen' : '{n} bleiben so', { n: num(stats.keep) }),
        stats.later && t('{n} für später', { n: num(stats.later) })].filter(Boolean);
      el.innerHTML = `${top}<div class="qz-body"><div class="qz-end">${icon('check')}<h2>${esc(isRound ? t('Runde fertig') : t('Alle durchgesehen'))}</h2>
          <p>${esc(parts.join(' · ') || t('Nichts entschieden'))}</p>
          <div class="qz-endacts">${isRound ? `<button type="button" class="primary" data-again ${left ? '' : 'disabled'}>${icon('bolt')}<span>${esc(t('Noch eine Runde ({n})', { n: num(left) }))}</span></button>` : ''}
            <div class="qz-endrow">${SK.reviewBack('end')}<button type="button" data-x>${esc(t('Schließen'))}</button></div></div></div></div>`;
      bindControls();
      $('[data-again]', el)?.addEventListener('click', async (e) => {
        const btn = e.currentTarget;
        if (undoing || btn.disabled) return;
        // right away: the decisions still on their way are left out (pending), not waited for
        btn.disabled = true;
        let all;
        try { all = await list(kind); } catch { toast(t('Nicht erreichbar')); btn.disabled = false; return; }
        if (!el.isConnected || !ended || undoing) return;
        const next = roundOf(all.filter(matches));
        if (!next.length) { toast(t(all.length ? 'Keine Treffer' : d.empty)); close(); return; }
        for (const c of next) byId.set(c.id, c);
        ids = next.map((c) => c.id);
        pos = 0; ended = false;
        done.length = 0;
        roundNo++;
        trashed.clear();
        for (const k of Object.keys(stats)) stats[k] = 0;
        render();
      });
    };
    const trashed = new Set();
    el.skRestore = (returned) => {
      const back = [...returned].filter((id) => trashed.delete(id));
      if (!back.length) return;
      const resume = ended;
      if (resume) { pos = ids.length; ended = false; turn = null; }
      ids.push(...back);
      if (resume) render();
      else $('.qz-prog', el).textContent = `${num(pos + 1)} / ${num(ids.length)}`;
    };
    // Drop the item from both directions without resetting an edit on another item.
    el.skTrash = (gone) => {
      if (!ids.some((id) => gone.has(id))) return false;
      const current = ids[pos];
      if (!ended) for (const id of ids.slice(pos)) if (gone.has(id)) trashed.add(id);
      pos -= ids.slice(0, pos).filter((id) => gone.has(id)).length;
      ids = ids.filter((id) => !gone.has(id));
      for (let n = done.length - 1; n >= 0; n--) if (gone.has(done[n].id)) {
        delete done[n].candidate;
        done.splice(n, 1);
      }
      if (ended) { pos = ids.length; end(); return false; }
      if (gone.has(current)) {
        turn = null;
        if (pos >= ids.length) end(); else render();
        return true;
      }
      bindControls();
      $('.qz-prog', el).textContent = ids.length > 1 ? `${num(pos + 1)} / ${num(ids.length)}` : '';
      return false;
    };
    const bindControls = () => {
      for (const b of $$('[data-x]', el)) b.onclick = close;
      for (const back of $$('[data-back]', el)) {
        back.disabled = !done.length && !pos;
        back.onclick = stepBack;
      }
    };
    // orientation: the turn shown (0: as it is); null until the file is shown (its suggestion);
    // picked: the turn a tap on the picture brings back
    const next = () => {
      turn = null;
      if (pos + 1 < ids.length) { pos++; render(); } else end();
    };
    // Keep the full list, including items outside the active filter, in sync
    // with decisions across rounds. Restore the original position on Back or error.
    const restoreCandidate = (entry) => {
      if (!entry.candidate) return;
      if (!L[kind].some((c) => c.id === entry.candidate.id)) {
        L[kind].splice(entry.index, 0, entry.candidate);
      }
      paintReview[kind]?.();
    };
    // a decision: shown done at once, sent in the background
    const decide = (what, arg) => {
      const c = cur();
      if (!c || ended || undoing) return;
      const entry = { id: c.id, what, act: null, round: roundNo };
      if (kind === 'place') entry.place = what === 'place' ? arg.place : what === 'keep' && c.from === 'folder' ? c.place : '';
      done.push(entry);
      if (what === 'later') {
        putOff.set(c.id, ++putN);
        stats.later++;
      } else {
        stats[what]++;
        countHere(kind, -1);
        pending.set(c.id, kind);
        entry.index = L[kind].findIndex((it) => it.id === c.id);
        if (entry.index >= 0) entry.candidate = L[kind].splice(entry.index, 1)[0];
        if (immediate) {
          if (what === 'place' && arg.place !== undefined) {
            const it = previews.get(c.id) || itemOf(c) || {};
            entry.before = { p: it.p, vp: it.vp };
            // Retain other virtual memberships until the server recomputes them.
            entry.preview = { p: SK.canonicalPlace(arg.place), vp: it.vp?.filter((p) => p !== SK.canonicalPlace(it.p)) };
            previews.set(c.id, entry.preview);
          } else if (kind === 'dates' && itemOf(c) && (what === 'date' || c.base)) {
            const it = itemOf(c);
            entry.before = { t: it.t, ap: it.ap };
            const date = what === 'date' ? { t: Date.parse(arg + 'Z') / 1000, ap: false }
              : { t: c.base, ap: ['folder', 'mtime'].includes(c.baseSrc) };
            entry.preview = previewDate(c.id, date);
          }
        }
        if (what === 'place' || what === 'date') entry.receipt = new Promise((resolve) => { entry.accepted = resolve; });
        entry.act = later(async () => {
          const r = await (what === 'keep' ? ACTS.keep(kind, c) : what === 'rotate' || what === 'place' || what === 'date' ? ACTS[what](c, arg, entry) : ACTS[what](c)).catch(() => null);
          // A slow poll may finish after Back and even after a replacement decision.
          if (entry.reverted) return null;
          if (entry.preview) {
            if (r) entry.preview.settled = true;
            else if (previews.get(c.id) === entry.preview) {
              if (kind === 'dates') previewDate(c.id, entry.before, true);
              else previews.delete(c.id);
              reloadSoon();
            }
          }
          if (!r) { // it failed: the message said why; the summary of a round over says so too
            entry.failed = true;
            countHere(kind, 1);
            restoreCandidate(entry);
            if (entry.round === roundNo) {
              stats[what]--;
              if (ended && el.isConnected && !undoing) end();
            }
          }
          else if (what !== 'keep' || kind === 'dates') reloadSoon();
          if (r && entry.place) ui.rememberPlace(entry.place);
          pending.delete(c.id); // settled: the server's list says now
          if (!pending.size) refreshCounts(); // the counts as they are now (the quick menu, the sidebar)
          return r;
        });
      }
      next();
    };
    // back: the file before, its decision undone
    const stepBack = async () => {
      const e = done[done.length - 1];
      if (undoing) return;
      if (!e) {
        // A regular review can start at any thumbnail in the list.
        if (pos > 0) { pos--; ended = false; turn = null; render(); }
        return;
      }
      if (e.what === 'later') { putOff.delete(e.id); stats.later--; } else {
        undoing = true; // no new decision meanwhile
        if (immediate) {
          e.backing = true;
          render(byId.get(e.id));
        }
        // Track the whole undo, including a tap before the save receipt arrives.
        const u = await later(async () => {
          // Prefer the final result when both have settled. A skipped or
          // failed edit has no history entry and needs no server undo.
          const r = e.receipt ? await Promise.race([e.act, e.receipt]) : await e.act;
          return r ? r.undo() : { ok: true }; // a failed decision needs no undo
        }).catch(() => null);
        undoing = false;
        e.backing = false;
        if (!u) {
          if (immediate && el.isConnected) render();
          return;
        }
        e.reverted = true;
        pending.delete(e.id);
        if (!e.failed) { stats[e.what]--; countHere(kind, 1); reloadSoon(); loadStatus(true); }
        if (e.before && !e.failed) previews.delete(e.id);
        if (done.at(-1) !== e) {
          if (el.isConnected) render();
          return;
        }
        // filed again by the undo: the file has another id now
        // (one file: the only id the undo names; filing after the decision gave it one in between)
        const nids = Object.values(u?.ids || {});
        const nid = u?.ids?.[e.id] || (nids.length === 1 ? nids[0] : null);
        if (nid && nid !== e.id) {
          const c = byId.get(e.id);
          byId.delete(e.id);
          if (c) { c.id = nid; byId.set(nid, c); }
          ids = ids.map((x) => (x === e.id ? nid : x));
          if (e.candidate) e.candidate.id = nid;
          e.id = nid;
        }
        if (e.before && !e.failed) {
          if (kind === 'dates') previewDate(e.id, e.before, true);
          else previews.set(e.id, { ...e.before, settled: true });
        }
        if (!e.failed) restoreCandidate(e);
      }
      if (done.at(-1) !== e) return; // removed in the other tab while undo was pending
      done.pop();
      const i = ids.indexOf(e.id);
      if (i >= 0) pos = i;
      ended = false;
      turn = null;
      render();
    };
    // the picture as big as it goes, turned as chosen
    const fit = () => {
      const img = $('.cl-img', el), stage = $('.dp-stage', el);
      if (!img || !stage || !img.naturalWidth) return;
      const sw = stage.clientWidth, sh = stage.clientHeight;
      const side = (turn || 0) % 180 !== 0;
      const w = img.naturalWidth, h = img.naturalHeight;
      const s = Math.min(sw / (side ? h : w), sh / (side ? w : h));
      img.style.width = `${w * s}px`;
      img.style.height = `${h * s}px`;
      img.style.transform = `translate(-50%, -50%) rotate(${turn || 0}deg)`;
    };
    // the badge on the picture and the buttons: turned or as it is
    const showTurn = () => {
      for (const b of $$('[data-turn]', el)) {
        const on = +b.dataset.turn === turn;
        b.classList.toggle('on', on);
        b.setAttribute('aria-pressed', String(on));
      }
      const badge = $('.cl-badge', el);
      if (badge) {
        badge.textContent = turn ? t('gedreht') : t('unverändert');
        badge.classList.toggle('on', !!turn);
      }
      const yesB = $('[data-yes]', el);
      if (yesB && kind === 'orient') yesB.innerHTML = yesHTML();
      fit();
    };
    // the main button: orientation as the picture is shown (turned: turn it, as it is: keep it)
    const yesOf = (c = cur()) => kind === 'orient' ? (turn ? [t('Drehen'), 'rotate'] : [t('So lassen'), 'check'])
      : kind === 'small' ? [t('Löschen'), 'trash'] : kind === 'docs' ? [t('Dokument'), 'file']
        : kind === 'dates' ? [t('Speichern'), 'check']
          : kind === 'place' && c?.from === 'near' ? [t('Übernehmen'), 'pin'] : [t('Stimmt'), 'check'];
    const yesHTML = (c) => { const [l, ic] = yesOf(c); return `${icon(ic)}<span>${esc(l)}</span>`; };
    const render = (preview) => {
      if (ended && !preview) { end(); return; }
      const c = preview || cur();
      if (!c) { end(); return; }
      if (kind === 'orient' && turn === null) turn = picked = c.turn;
      const when = kind !== 'dates' && c.taken ? dayTime(c.taken) : '';
      // the turns: a toggle each (pressed again: as it is), right above the button that turns
      const turns = kind === 'orient' ? `<div class="cl-turnrow"><div class="cl-turns" role="group" aria-label="${esc(t('Drehen'))}">${[[270, 'rotl', '90° nach links', 'L'], [180, 'refresh', '180°', 'U'], [90, 'rotate', '90° nach rechts', 'R']].map(([deg, ic, l, key]) =>
        `<button type="button" data-turn="${deg}" class="${turn === deg ? 'on' : ''}" aria-pressed="${turn === deg}" title="${esc(t(l))} (${key})">${icon(ic)}${deg === c.turn ? `<em>${esc(t('Vorschlag'))}</em>` : ''}</button>`).join('')}</div></div>` : '';
      // orientation has no button of its own to keep it: the main one does as the picture shows
      const noLabel = { small: t('Behalten'), docs: t('Kein Dokument'), dates: t('Verwerfen'), place: t('Ohne Ort lassen') }[kind];
      const previous = kind === 'place' ? recent() : [];
      const placeActions = kind === 'place' ? `<div class="vp-recent"><small>${esc(t('Orte'))}</small>
        ${previous.map((name, i) => `<button type="button" class="chip" data-recent="${i}">${esc(name)}</button>`).join('') || '<span>–</span>'}
        </div><div class="cl-place-actions">
        <button type="button" data-alt ${c.alt ? '' : 'disabled'} title="${esc(c.alt ? t('{p} übernehmen', { p: c.alt }) + ' (A)' : t('Keine Alternative'))}">${icon('pin')}<span>${esc(c.alt || t('Keine Alternative'))}</span></button>
        <button type="button" data-change-place>${icon('edit')}${esc(t('Ort ändern'))}</button>
      </div>` : '';
      // places and dates: what is suggested, and where from; the photo of the same time beside it
      const nearPic = c.nearId ? `<img class="cl-nearpic" alt="" src="${(() => { const it = S.byId.get(c.nearId); return it ? SK.thumbURL(it) : `/t/${c.nearId}/s.jpg`; })()}" title="${esc(nearLine(c))}">` : '';
      const sugg = kind === 'place' ? `<div class="cl-sugg">${nearPic}<div>
          <b class="cl-place">${icon('pin')} ${esc(c.place)}</b>
          <small>${esc(placeWhy(c))}${c.from === 'near' ? ` · ${esc(nearLine(c))}` : ''}</small>
          ${c.alt ? `<small>${esc(altWhy(c))}: <b>${esc(c.alt)}</b>${c.altFrom === 'near' ? ` · ${esc(nearLine(c))}` : ''}</small>` : ''}</div></div>`
        : kind === 'dates' ? dateReview(c) : '';
      el.innerHTML = `${top}
        <div class="dp-stage cl-stage${kind === 'orient' ? ' cl-toggle' : ''}" title="${esc(kind === 'orient' ? t('Antippen: gedreht oder unverändert zeigen') : t('Im Betrachter öffnen (O)'))}"><img class="cl-img" alt="" draggable="false">
          ${SK.reviewTab(c.id)}
          ${kind === 'orient' ? `<span class="cl-badge${turn ? ' on' : ''}">${esc(turn ? t('gedreht') : t('unverändert'))}</span>
            <button type="button" class="cl-open" data-open title="${esc(t('Im Betrachter öffnen (O)'))}">${icon('expand')}</button>` : ''}
          <div class="dp-info"><div class="grow"><b>${[dims(c) && `<span>${esc(dims(c))}</span>`, kind === 'small' && esc(SK.fmtSize(c.size || 0)),
            kind === 'docs' && `<span class="cl-why">${esc(docWhy(c.why))}</span>`].filter(Boolean).join('<i>·</i>')}</b>
            <small>${esc([when, c.album, c.name].filter(Boolean).join(' · '))}</small></div></div></div>
        <div class="dp-qacts">${turns}${sugg}${kind === 'docs' ? `<span class="dp-sum">${esc(t('Nach {d}', { d: `${c.root}/${c.dir}` }))}</span>` : ''}
          ${placeActions}
          <div class="dp-qbtns ${kind}">${SK.reviewBack('actions')}
          ${kind === 'docs' ? `<button type="button" data-del title="${esc(t('In den Papierkorb (Entf)'))}">${icon('trash')}</button>` : ''}
          ${noLabel ? `<button type="button" data-keep ${kind === 'place' && c.from !== 'near' ? 'disabled' : ''} title="${esc(noLabel)} (K)">${esc(noLabel)}</button>` : ''}
          <button type="button" data-later title="${esc(t('Später entscheiden'))} (→)">${esc(t('Später'))}</button>
          <button type="button" class="primary" data-yes title="${esc(yesOf(c)[0])} (Enter)">${yesHTML(c)}</button></div></div>`;
      bindControls();
      $('.qz-prog', el).textContent = ids.length > 1 ? `${num(pos + 1)} / ${num(ids.length)}` : '';
      if (preview) {
        $('.qz-prog', el).textContent = t('Wird rückgängig gemacht …');
        $('.qz-prog', el).setAttribute('role', 'status');
        for (const b of $$('button:not([data-x]), input', el)) b.disabled = true;
      }
      if (kind === 'dates') bindDateReview(el, c, fit);
      $('[data-change-place]', el)?.addEventListener('click', () => {
        ui.editPlace(c, (fields) => {
          if (el.isConnected && cur() === c) decide('place', fields);
        });
      });
      const img = $('.cl-img', el);
      img.onload = fit;
      const upcoming = byId.get(ids[pos + 1]);
      if (upcoming) SK.warmImage(thumb(upcoming));
      SK.progressive(img, thumb(c), large(c), () => {
        if (upcoming && !ended && cur() === c) SK.warmImage(large(upcoming));
      });
      if (img.complete) fit();
      $('.dp-stage', el).onclick = (e) => {
        if (preview || e.target.closest('.review-tab')) return;
        if (e.target.closest('[data-open]') || kind !== 'orient') { openViewer(); return; }
        setTurn(turn ? 0 : picked || c.turn); // a tap: turned as picked, or as it is
      };
      for (const b of $$('[data-turn]', el)) b.onclick = () => setTurn(+b.dataset.turn);
      const keepB = $('[data-keep]', el), delB = $('[data-del]', el);
      if (keepB) keepB.onclick = () => decide('keep');
      if (delB) delB.onclick = () => decide('trash');
      for (const b of $$('[data-recent]', el)) b.onclick = () => decide('place', { place: previous[+b.dataset.recent] });
      const altB = $('[data-alt]', el);
      if (altB) altB.onclick = () => decide('place', { place: c.alt });
      $('[data-later]', el).onclick = () => decide('later');
      $('[data-yes]', el).onclick = yes;
    };
    const yes = () => {
      if (kind === 'orient') { if (turn) decide('rotate', turn); else decide('keep'); }
      else if (kind === 'place') { const c = cur(); if (c?.from === 'near') decide('place', { place: c.place }); else decide('keep'); } // the folder's place: confirmed
      else if (kind === 'dates') {
        const value = dateUI.getPair($('.stamp-fields', el));
        if (value) decide('date', value.length === 16 ? value + ':00' : value);
      }
      else decide(kind === 'small' ? 'trash' : 'move');
    };
    // a turn button pressed again (or a tap on the picture): shown as it is
    const setTurn = (deg) => {
      turn = deg === turn ? 0 : deg;
      if (turn) picked = turn;
      showTurn();
    };
    const openViewer = () => {
      const it = itemOf(cur() || {});
      if (it) SK.Viewer.open([it], 0);
    };
    const onResize = () => fit();
    const onKey = (e) => {
      if (!el.isConnected) { removeEventListener('keydown', onKey, true); removeEventListener('resize', onResize); return; }
      if (SK.Viewer.open_ || $('.dt-picker[open]') || $('.adm-dlg') || $('.adm-menu') || SK.isTyping(e.target)) return;
      if (e.key === 'Escape') close();
      else if (undoing) return;
      else if (e.key === 'ArrowLeft' || e.key === 'z' || e.key === 'Z') stepBack();
      else if (ended) return;
      else if (e.key === 'Enter' && !e.target.closest?.('button, a')) yes();
      else if (e.key === 'k' || e.key === 'K') { if (kind === 'orient') decide('keep'); else $('[data-keep]', el)?.click(); }
      else if ((e.key === 'a' || e.key === 'A') && kind === 'place') $('[data-alt]', el).click();
      else if (e.key === 'ArrowRight') decide('later');
      else if (kind === 'docs' && e.key === 'Delete') decide('trash');
      else if (e.key === 'o' || e.key === 'O') openViewer();
      else if (kind === 'orient' && /^[lLrRuU]$/.test(e.key)) setTurn({ l: 270, r: 90, u: 180 }[e.key.toLowerCase()]);
      else return;
      e.preventDefault();
      e.stopPropagation();
    };
    addEventListener('keydown', onKey, true);
    addEventListener('resize', onResize);
    full = { close };
    render();
  }

  // ---------------------------------------------------------------------------
  // quick rounds and the sidebar
  // ---------------------------------------------------------------------------
  const aiOn = () => S.config?.ai === 'on';
  SK.Quick.add({ key: 'dupes', order: 30, icon: 'dupes', label: 'Duplikate prüfen', hint: 'Pro Gruppe die beste Kopie auswählen',
    can: () => admin() && S.status?.dupeMode !== 'off', run: () => SK.dupes?.round(), count: () => SK.dupes?.count() ?? Promise.resolve(null) });
  for (const [k, d] of Object.entries(KIND)) {
    SK.Quick.add({ key: k, order: d.order, icon: d.icon, label: d.quick, hint: d.hint,
      can: () => admin() && (k === 'small' || aiOn() || (k === 'docs' && S.config?.ocr && S.config.ocr !== 'off') || C.counts[k] > 0),
      run: () => round(k), count: async () => { await loadStatus(); return C.counts[k] ?? null; } });
  }

  const anchor = $('#nav a[data-v="papierkorb"]') || $('#nav a[data-v="favoriten"]');
  anchor?.insertAdjacentHTML('afterend',
    `<a href="#/aufraeumen" data-v="aufraeumen" data-need="admin">${icon('broom')}<span>${esc(t('Aufräumen'))}</span><em class="count" id="cleanCount"></em></a>`);
  new MutationObserver(() => { if (admin()) loadStatus(true); }).observe(document.body, { attributes: true, attributeFilter: ['data-role'] });
  setInterval(() => { if (admin() && !document.hidden) loadStatus(true); }, 120000);
})();
