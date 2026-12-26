/* Playback and import are independent. The connection test only proposes
   playback changes. Nothing takes effect until the settings are saved. */
'use strict';
(() => {
  const t = window.skT;
  const rate = (mbps) => mbps >= 1000 ? window.skFixed(mbps / 1000, 1) + ' Gbit/s' : mbps ? window.skFixed(mbps, mbps < 1 ? 2 : 1) + ' Mbit/s' : '–';
  const defaults = { codec: '', edge: 0, crf: 0, speed: '', kbps: 0 };
  const ids = ['auto', 'saver', 'wifi', 'hd'];
  const imports = [
    ['Automatisch', defaults],
    ['Hohe Qualität', { ...defaults, crf: 18, speed: 'fast' }],
    ['Kompakt', { ...defaults, edge: 1920, crf: 25, speed: 'fast' }],
  ];
  const value = (p, key) => p[key] === 'h264' ? '' : p[key];
  const same = (p, q) => Object.keys(defaults).every((key) => value(p, key) === value(q, key));
  const glyph = (path) => `<svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="${path}"/></svg>`;
  const gauge = glyph('M3 18a10 10 0 1 1 18 0H3ZM12 14l4-5');
  const tick = glyph('m5 12 4 4L19 6');

  // Reserve half the measured throughput for Wi-Fi fluctuations, bursts and audio.
  function recommend(r) {
    const budget = Math.min(r.network, r.read || Infinity) / 2;
    const slow = r.status === 'timeout' || r.speed > 0 && r.speed < 1.15;
    const hd = budget >= 3.5 && r.speed >= 2 && Math.max(r.width, r.height) >= 1280;
    const preset = slow || budget < 1.8 ? 1 : hd ? 3 : 2;
    const tips = [];
    if (r.status === 'empty') tips.push(t('Kein Video ab 3 Sekunden gefunden. Nur die Verbindung wurde gemessen.'));
    if (r.status === 'timeout') tips.push(t('Lesen oder Kodieren dauerte länger als 15 Sekunden.'));
    if (r.status === 'read') tips.push(t('Video nicht lesbar. Nur die Verbindung wurde gemessen.'));
    if (r.status === 'ffmpeg') tips.push(t('Kodierung fehlgeschlagen. FFmpeg und Codec prüfen.'));
    if (budget < 0.8) tips.push(t('Auch die kleinste Kopie kann stocken. Verbindung und Speicher prüfen.'));
    else if (r.source > budget) tips.push(t('Das Original braucht viel Bandbreite. Auch für direkt spielbare Videos Kopien bevorzugen.'));
    if (slow || r.read && r.read < r.source * 1.5) tips.push(t('Kopien vorab erzeugen und möglichst lokal speichern.'));
    if (!tips.length) tips.push(t('Mit Reserve für Schwankungen im Netzwerk.'));
    return { preset, message: tips.join(' ') };
  }

  window.skVideoSettings = (el, C, S, { dis, lockNote, validate }) => {
    const media = C.media, imp = C.library.import;
    const presets = ids.map((id) => [window.skPresetName(id), S.videoPresets[id]]);
    const multi = () => !!media.presets?.length;
    const fallbackOnly = () => !!media.adaptive && !multi();
    const fallbackLock = dis('media.adaptive_fallback');
    const multiLock = dis('media.presets') || dis('media.adaptive') || (!media.transcode && dis('media.transcode'));
    const check = (key, on, title, note) => `<label class="check"><input type="checkbox" data-toggle="${key}" ${on ? 'checked' : ''} ${dis(key)}>
      <span><b>${t(title)}</b><br><span class="muted">${t(note)}</span></span></label>${lockNote(key)}`;
    el.innerHTML = `<section class="card vp" id="video-play">
      <h2>${t('Videowiedergabe')}</h2>
      ${check('media.transcode', media.transcode, 'Kopien für den Browser', 'Für nicht unterstützte Videos. Originale bleiben unverändert.')}
      <label class="check"><input type="checkbox" data-multi ${multi() ? 'checked' : ''} ${multiLock}>
        <span><b>${t('Mehrere Profile anbieten')}</b><br><span class="muted">${t('Mindestens zwei Profile wählen. Die Auswahl im Player wird für jedes Video auf diesem Gerät gespeichert.')}</span></span></label>${lockNote('media.presets')}
      <div data-editor></div>
      <div class="vp-test">
        <div class="vp-line"><b>${gauge}${t('Verbindung und Leistung')}</b><button type="button" class="btn" data-run>${t('Jetzt testen')}</button></div>
        <div class="muted small">${t('Lädt 2 MiB auf dieses Gerät. Der Server liest ein Video und kodiert 3 Sekunden zur Probe. Keine Änderungen an Dateien.')}</div>
        <div data-results role="status"></div>
      </div>
      <div data-prefer>${check('media.prefer_copy', media.prefer_copy, 'Kopien bevorzugen', 'Auch direkt spielbare Videos über das gewählte Profil streamen. Hilft bei schwachem WLAN.')}</div>
      <div data-fixed>${check('media.prepare_h264', media.prepare_h264, 'Kopien vorab erzeugen', 'Im Zeitfenster „Videos optimieren“. Spart Wartezeit und ermöglicht sofortiges Spulen.')}
      <div data-space class="vp-notice">${t('Beide Optionen zusammen erzeugen Kopien aller Videos. Zusätzlichen Cache-Speicher einplanen.')}</div>
      <small class="muted">${t('Nach einem Profilwechsel werden neue Kopien erstellt. Alte können weiter Platz belegen.')}</small></div>
    </section>
    <section class="card vp" id="video-import">
      <h2>${t('Videos beim Import')}</h2>
      ${check('library.import.reencode', imp.reencode, 'Videos platzsparend neu kodieren', 'Nur geeignete Videos aus dem Import-Ordner, etwa Motion JPEG oder DV. Gilt auch für frühere Importe.')}
      <div class="vp-notice">${t('Eine kleinere, geprüfte MP4 ersetzt das Original. Qualitätsverlust ist dauerhaft. Bereits umgewandelte Dateien bleiben unverändert.')}</div>
      ${!imp.dir ? `<p class="muted small">${t('Erst mit einem Import-Ordner unter „Fotos“ aktiv.')}</p>` : ''}
      <div data-editor></div>
    </section>`;
    const $ = (selector) => el.querySelector(selector);
    const results = $('[data-results]'), run = $('[data-run]');
    let controller;
    const toggles = [...el.querySelectorAll('[data-toggle]')];
    const presetLock = (key) => Object.keys(defaults).some((k) => dis(key + '.' + k)) ? 'disabled' : '';
    const sync = () => {
      $('[data-multi]').disabled = !!(multiLock || presetLock('media.playback'));
      for (const box of toggles) {
        const key = box.dataset.toggle;
        if (key === 'media.prepare_h264' || key === 'media.prefer_copy') box.disabled = !media.transcode || !!dis(key);
      }
      $('[data-prefer]').hidden = fallbackOnly() && !['', 'auto'].includes(media.adaptive_fallback || '');
      $('[data-fixed]').hidden = fallbackOnly();
      $('[data-space]').textContent = t(multi() ? 'Für jedes gewählte Profil werden Kopien vorab erstellt. Das braucht mehr Speicher und Rechenzeit.' : 'Beide Optionen zusammen erzeugen Kopien aller Videos. Zusätzlichen Cache-Speicher einplanen.');
      $('[data-space]').hidden = !(media.transcode && (multi() || media.prefer_copy) && media.prepare_h264);
    };
    for (const box of toggles) box.onchange = () => {
      const key = box.dataset.toggle;
      if (key === 'library.import.reencode') imp.reencode = box.checked;
      else media[key.slice(6)] = box.checked;
      sync();
    };
    sync();

    function editor(play) {
      const root = $(play ? '#video-play [data-editor]' : '#video-import [data-editor]');
      const key = play ? 'media.playback' : 'library.import.encoding';
      const profile = play ? media.playback : imp.encoding;
      const choices = play ? presets : imports;
      const adaptive = play ? `<button type="button" data-custom hidden>
          <b>${t('Eigenes Profil')}${tick}</b><small></small><small></small></button>
        <button type="button" data-adaptive ${dis('media.adaptive') || (!media.transcode && dis('media.transcode'))}>
          <b>${t('Adaptiv')}${tick}</b><small>${t('Je nach Verbindung')}</small><small>HLS · H.264</small></button>` : '';
      const autoEdge = play ? S.pi ? 960 : 1920 : 0;
      const edge = (n) => n ? n + ' px' : t('Original');
      const bitrate = (k) => k ? rate(k / 1000) : t('Ohne Limit');
      const crf = play && S.pi ? 26 : 23;
      const option = (name, label, values, show = String) => {
        const selected = value(profile, name);
        if (!values.includes(selected)) values.push(selected);
        return `<label class="field"><span>${t(label)}</span><select data-opt="${name}" ${dis(key + '.' + name)}>
          ${values.map((v) => `<option value="${v}" ${selected === v ? 'selected' : ''}>${show(v)}</option>`).join('')}</select>${lockNote(key + '.' + name)}</label>`;
      };
      root.innerHTML = `<div class="vp-presets">${choices.map(([label, p], i) => `<button type="button" data-preset="${i}" ${presetLock(key) || (play && media.adaptive && dis('media.adaptive'))}>
        <b>${t(label)}${tick}</b><small>${edge(p.edge || autoEdge)}</small><small>${p.kbps ? bitrate(p.kbps) : i ? 'CRF ' + p.crf : t('Gerätestandard')}</small></button>`).join('')}${adaptive}</div>
        ${play ? `<div data-choice hidden>
          <label class="vp-line"><b>${t('Standardprofil')}</b><select data-default></select></label>
          <p class="muted small">${t('Feste Profile verwenden immer eine Kopie. „Automatisch“ bevorzugt das Original, sofern „Kopien bevorzugen“ aus ist.')}</p>
        </div><div data-ladder class="vp-notice">
          <label class="vp-line"><b>${t('Maximale Auflösung')}</b>
            <select data-ceiling ${dis('media.adaptive')}>${[640, 960, 1280, 1920].map((n) => `<option value="${n}">${edge(n)}</option>`).join('')}</select>
          </label>
          <div data-levels></div>
          <p>${t('Bereitet mehrere Qualitätsstufen im Zeitfenster „Videos optimieren“ vor. Die Wiedergabe passt sich automatisch an.')}</p>
          <small>${t('Zusätzlicher Cache pro Stunde, abhängig vom Video. Live Photos behalten ihr bisheriges Profil.')}</small>
        </div>${lockNote('media.adaptive')}
        <div data-fallback-row>
          <label class="vp-line"><b>${t('Ersatzprofil')}</b>
            <select data-fallback ${fallbackLock}>
              <option value="">${t('Original / eigenes Profil')}</option>
              ${[...ids, 'custom'].map((id) => `<option value="${id}">${window.skPresetName(id)}</option>`).join('')}
            </select>
          </label>
          <p class="muted small">${t('Wird verwendet, solange die adaptive Wiedergabe nicht bereit ist oder ausfällt.')}</p>
          <div class="small" data-fallback-info></div>${lockNote('media.adaptive_fallback')}
        </div>` : ''}
        <details><summary><span>${t('Anpassen')}</span><small></small></summary>
        <div class="vp-options">
          ${option('codec', 'Format', ['', 'hevc'], (v) => v === 'hevc' ? 'MP4 · HEVC' : 'MP4 · H.264')}
          ${option('edge', 'Lange Seite', [0, 480, 640, 854, 960, 1280, 1920, 2560, 3840], (v) => v ? edge(v) : play ? t('Auto') + ' · ' + edge(autoEdge) : edge(0))}
          ${option('crf', 'Qualität (CRF)', [0, ...Array.from({ length: 22 }, (_, i) => i + 14)], (v) => v || t('Auto') + (play || !S.pi ? ' · ' + crf : ''))}
          ${option('kbps', 'Videobitrate', [0, 350, 650, 1000, 1600, 2400, 3200, 5000, 8000, 12000, 20000, 35000], bitrate)}
          ${option('speed', 'Kodiertempo', ['', 'ultrafast', 'superfast', 'veryfast', 'faster', 'fast', 'medium'], (v) => v || t('Automatisch'))}
        </div><small class="muted">${t('Kleinere CRF-Werte verbessern die Qualität. Die Bitrate begrenzt den Datenbedarf. Schnelleres Kodieren entlastet den Server, braucht aber meist mehr Platz.')}</small>
        </details><div class="vp-notice" data-hevc>${t('HEVC benötigt libx265 und viel Rechenzeit. Browser ohne HEVC erhalten eine separate H.264-Kopie.')}</div>${lockNote(key)}`;
      const update = () => {
        if (play) {
          const active = !!media.adaptive;
          const selected = media.presets || [];
          const custom = root.querySelector('[data-custom]');
          custom.hidden = !multi();
          custom.querySelector('small').textContent = edge(profile.edge || autoEdge);
          custom.lastElementChild.textContent = profile.codec === 'hevc' ? 'MP4 · HEVC' : 'MP4 · H.264';
          root.querySelector('[data-choice]').hidden = !multi();
          const primary = root.querySelector('[data-default]');
          primary.replaceChildren(...selected.map((id) => new Option(window.skPresetName(id), id)));
          primary.disabled = !!multiLock || selected.length < 2;
          const current = active ? 'adaptive' : ids.find((id) => same(profile, S.videoPresets[id]));
          for (const b of root.querySelectorAll('.vp-presets button')) {
            const id = b.hasAttribute('data-adaptive') ? 'adaptive' : b.hasAttribute('data-custom') ? 'custom' : ids[b.dataset.preset];
            const on = multi() ? selected.includes(id) : id === current;
            b.setAttribute('aria-pressed', on);
            if (multi()) b.disabled = !!multiLock || (on && selected.length === 1);
            else b.disabled = id === 'adaptive' ? !!(dis('media.adaptive') || (!media.transcode && dis('media.transcode'))) : !!(presetLock(key) || active && dis('media.adaptive'));
          }
          root.querySelector('[data-ladder]').hidden = !active;
          const fallback = media.adaptive_fallback || '';
          root.querySelector('[data-fallback-row]').hidden = !active;
          root.querySelector('[data-fallback]').value = fallback;
          const fixed = S.videoPresets[fallback];
          const info = root.querySelector('[data-fallback-info]');
          if (fixed?.kbps) info.textContent = `H.264 · ${edge(fixed.edge)} · ${bitrate(fixed.kbps)}`;
          else if (fallback === 'custom') info.textContent = '';
          else if (fallback === 'auto') info.textContent = media.prefer_copy ? t('Gerätestandard') : t('Wenn möglich das Original, sonst Gerätestandard.');
          else info.textContent = media.prefer_copy ? t('Eigenes Profil') : t('Wenn möglich das Original, sonst das eigene Profil.');
          root.querySelector('[data-ceiling]').value = media.adaptive || 960;
          const levels = [[426, 300], [640, 650], [960, 1600], [1280, 3200], [1920, 6000]].filter(([n]) => n <= media.adaptive);
          const mb = (96 + levels.reduce((total, [, k]) => total + k, 0)) * 0.45;
          root.querySelector('[data-levels]').textContent = levels.map(([n]) => n).join(' / ') + ' px · ~' + window.skFixed(mb / 1000, 1) + ' GB/h';
          const useCustom = selected.includes('custom') || (active && (!fallback || fallback === 'custom'));
          root.querySelector('summary span').textContent = t(useCustom ? 'Eigenes Profil' : 'Anpassen');
          root.querySelector('details').hidden = (multi() || active) && !useCustom;
        }
        if (!play) {
          for (const b of root.querySelectorAll('[data-preset]')) b.setAttribute('aria-pressed', same(profile, choices[b.dataset.preset][1]));
        }
        for (const field of root.querySelectorAll('[data-opt]')) field.value = value(profile, field.dataset.opt);
        root.querySelector('[data-hevc]').hidden = profile.codec !== 'hevc' || root.querySelector('details').hidden;
        const hardware = !play && S.pi && profile.codec !== 'hevc' && !profile.edge && !profile.kbps && !profile.speed && !profile.crf;
        root.querySelector('summary small').textContent = [profile.codec === 'hevc' ? 'HEVC' : 'H.264', edge(profile.edge || autoEdge),
          hardware ? t('Pi-Hardware bevorzugt') : 'CRF ' + (profile.crf || crf), profile.kbps ? bitrate(profile.kbps) : ''].filter(Boolean).join(' · ');
      };
      const change = (newValues) => {
        Object.assign(profile, newValues);
        if (play) { controller?.abort(); results.replaceChildren(); sync(); }
        update();
        validate();
      };
      const togglePreset = (id) => {
        const list = media.presets;
        media.presets = list.includes(id) ? list.filter((v) => v !== id) : [...list, id];
        media.adaptive = media.presets.includes('adaptive') ? media.adaptive || 960 : 0;
        change({});
      };
      if (play) {
        $('[data-toggle="media.prefer_copy"]').addEventListener('change', update);
        const enable = (ceiling) => {
          media.adaptive = ceiling;
          if (!media.transcode && !dis('media.transcode')) {
            media.transcode = true;
            $('[data-toggle="media.transcode"]').checked = true;
          }
          change({});
        };
        $('[data-multi]').onchange = (e) => {
          if (e.target.checked) {
            const current = ids.find((id) => same(profile, S.videoPresets[id])) || 'custom';
            media.presets = [media.adaptive ? 'adaptive' : current];
            enable(media.adaptive);
          } else {
            const [id] = media.presets;
            media.presets = [];
            if (id !== 'adaptive') media.adaptive = 0;
            change(S.videoPresets[id] || {});
          }
        };
        root.querySelector('[data-default]').onchange = ({ target }) => {
          media.presets = [target.value, ...media.presets.filter((id) => id !== target.value)];
          change({});
        };
        root.querySelector('[data-fallback]').onchange = ({ target }) => {
          media.adaptive_fallback = target.value;
          change({});
        };
        root.querySelector('[data-custom]').onclick = () => togglePreset('custom');
        root.querySelector('[data-adaptive]').onclick = () => multi() ? togglePreset('adaptive') : enable(media.adaptive || 960);
        root.querySelector('[data-ceiling]').onchange = (e) => enable(Number(e.target.value));
      }
      for (const b of root.querySelectorAll('[data-preset]')) b.onclick = () => {
        if (play && multi()) return togglePreset(ids[b.dataset.preset]);
        if (play) media.adaptive = 0;
        change(choices[b.dataset.preset][1]);
      };
      for (const field of root.querySelectorAll('[data-opt]')) field.onchange = () => {
        const k = field.dataset.opt;
        change({ [k]: typeof defaults[k] === 'number' ? +field.value : field.value });
      };
      update();
      return change;
    }
    const changePlayback = editor(true);
    editor(false);

    const display = (r) => {
      const { preset, message } = recommend(r);
      const [name, profile] = presets[preset];
      const selected = multi() ? media.presets.includes(ids[preset]) :
        fallbackOnly() ? media.adaptive_fallback === ids[preset] : same(profile, media.playback);
      const locked = multi() ? multiLock : fallbackOnly() ? fallbackLock : presetLock('media.playback');
      const metrics = [['Verbindung', rate(r.network)], ['Lesen', rate(r.read)], ['Kodierung', r.speed ? window.skFixed(r.speed, 2) + '×' : '–']];
      results.innerHTML = `<div class="vp-metrics">${metrics.map(([label, value]) => `<div><small>${t(label)}</small><b>${value}</b></div>`).join('')}</div>
        ${r.width ? `<p class="muted small">${r.width} × ${r.height} · ${t('Original')} ${rate(r.source)} · ${t('Kopie')} ${rate(r.encoded)}<br>${t('1× entspricht Echtzeit. Kurztest mit einem Video, Lesewerte können durch den Cache höher ausfallen.')}</p>` : ''}
        <div class="vp-line"><b>${t(fallbackOnly() ? 'Ersatzprofil' : 'Empfehlung')} · ${t(name)}</b>
          ${selected ? `<span class="good">${tick}${t('Ausgewählt')}</span>` :
            `<button type="button" class="btn primary" data-apply ${locked}>${t('Profil wählen')}</button>`}</div>
        <div class="small">${message}</div>`;
      const apply = $('[data-apply]');
      if (apply) apply.onclick = () => {
        if (multi()) media.presets.push(ids[preset]);
        else if (fallbackOnly()) media.adaptive_fallback = ids[preset];
        changePlayback(multi() || media.adaptive ? {} : profile);
        results.textContent = media.transcode ? t('Profil ausgewählt. Zum Aktivieren speichern.') : t('Profil ausgewählt. Browser-Kopien einschalten und speichern.');
      };
    };

    run.onclick = async () => {
      if (controller) { controller.abort(); return; }
      controller = new AbortController();
      const { signal } = controller;
      const watch = new MutationObserver(() => { if (!run.isConnected) controller?.abort(); });
      watch.observe(el, { childList: true });
      run.textContent = t('Abbrechen');
      results.textContent = t('Verbindung wird gemessen …');
      const timer = setTimeout(() => controller?.abort('timeout'), 35000);
      try {
        const start = performance.now();
        const response = await fetch('/api/setup/video/network', { method: 'POST', signal, cache: 'no-store' });
        if (!response.ok) throw Error();
        const bytes = (await response.arrayBuffer()).byteLength;
        if (bytes !== 2 * 1024 * 1024) throw Error();
        const network = bytes * 8 / 1000 / Math.max(1, performance.now() - start);
        results.textContent = rate(network) + ' · ' + t('Lesen und Kodieren werden getestet …');
        const primary = media.presets?.[0];
        const sample = media.adaptive && (!primary || primary === 'adaptive') ? media.adaptive_fallback : primary;
        const test = await fetch('/api/setup/video/test', { method: 'POST', signal,
          headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(S.videoPresets[sample] || media.playback) });
        if (test.status === 409) { results.textContent = t('Ein Test läuft bereits.'); return; }
        if (!test.ok) throw Error();
        const data = await test.json();
        if (!signal.aborted) display({ ...data, network });
      } catch {
        results.textContent = signal.aborted && signal.reason !== 'timeout' ? '' : t('Test fehlgeschlagen. Verbindung prüfen und erneut versuchen.');
      } finally {
        clearTimeout(timer);
        watch.disconnect();
        controller = null;
        run.textContent = t('Jetzt testen');
      }
    };
  };
})();
