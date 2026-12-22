/* Capture dates and schedules are wall-clock values. Keep their ISO form
   at the API boundary and use the selected language for editing, including
   the picker (native date/time controls can ignore the page language). */
'use strict';
(() => {
  const t = window.skT, locale = window.skLocale;
  const sep = window.skLang === 'de' ? '.' : '/';
  const pad = (n) => String(n).padStart(2, '0');
  const dateText = (iso) => iso.replace(/^(\d{4})-(\d\d)-(\d\d)(?:[ T]|$)/, (_, y, m, d) =>
    [d, m, y].join(sep) + (iso.length > 10 ? ' ' : ''));

  // Also accept pasted ISO dates and digits alone on numeric keyboards.
  function parseDate(value) {
    const s = value.trim();
    const parts = /^(\d{1,2})[./](\d{1,2})[./](\d{4})$/.exec(s) || /^(\d\d)(\d\d)(\d{4})$/.exec(s);
    const iso = parts ? `${parts[3]}-${pad(parts[2])}-${pad(parts[1])}` : s;
    if (!/^(?!0000)\d{4}-\d\d-\d\d$/.test(iso)) return '';
    const ms = Date.parse(iso + 'T00:00:00Z');
    return Number.isFinite(ms) && new Date(ms).toISOString().startsWith(iso) ? iso : '';
  }
  function parseTime(value, seconds) {
    const s = value.trim();
    const m = /^(\d{1,2}):(\d\d)(?::(\d\d))?$/.exec(s) || /^(\d{1,2})(\d\d)(\d\d)?$/.exec(s);
    if (!m || +m[1] > 23 || +m[2] > 59 || m[3] && (!seconds || +m[3] > 59)) return '';
    return pad(m[1]) + ':' + m[2] + (m[3] && m[3] !== '00' ? ':' + m[3] : '');
  }

  function field(kind, label, attrs = '') {
    const date = kind === 'date';
    const glyph = date ? '<rect x="3" y="5" width="18" height="16" rx="3"/><path d="M7 3v4m10-4v4M3 10h18"/>'
      : '<circle cx="12" cy="12" r="9"/><path d="M12 6v6l4 2"/>';
    const title = t(date ? 'Datum wählen' : 'Uhrzeit wählen');
    return `<span class="dt-field"><input type="text" inputmode="numeric" autocomplete="off" data-dt="${kind}"
      aria-label="${t(label)}" title="${date ? t('TT.MM.JJJJ') : kind === 'seconds' ? 'HH:MM:SS' : 'HH:MM'}" ${attrs}>
      <button type="button" aria-haspopup="dialog" aria-label="${title}" title="${title}"${/\bdisabled\b/.test(attrs) ? ' disabled' : ''}>
        <svg class="i" viewBox="0 0 24 24" aria-hidden="true">${glyph}</svg></button></span>`;
  }
  const inRange = (el, iso) => (!el.dataset.min || iso >= el.dataset.min) && (!el.dataset.max || iso <= el.dataset.max);
  function read(el) {
    const day = el.dataset.dt === 'date';
    const iso = day ? parseDate(el.value) : parseTime(el.value, el.dataset.dt === 'seconds');
    const invalid = !iso || !inRange(el, iso);
    el.setCustomValidity(invalid && (el.value || el.required) ? t(day ? 'Datum prüfen' : 'Uhrzeit prüfen') + ' (' + el.title + ')' : '');
    return invalid ? '' : iso;
  }
  function write(el, iso) {
    el.value = el.dataset.dt === 'date' ? dateText(iso) : iso;
    if (el.dataset.dt === 'seconds' && iso.length === 5) el.value += ':00';
    read(el);
  }
  const pair = (seconds = true) => `<div class="dt-pair">${field('date', 'Datum', 'required')}${field(seconds ? 'seconds' : 'time', 'Uhrzeit', 'required')}</div>`;
  function setPair(root, iso) {
    const [day, time] = iso.split('T');
    const fields = root.querySelectorAll('[data-dt]');
    write(fields[0], day || '');
    write(fields[1], time || '');
  }
  function getPair(root, report = true) {
    const fields = root.querySelectorAll('[data-dt]');
    const day = read(fields[0]), time = read(fields[1]);
    if (day && time) return day + 'T' + time;
    if (report) fields[day ? 1 : 0].reportValidity();
    return '';
  }

  function calendar(box, input, value, pick) {
    const today = new Date();
    const localDay = [today.getFullYear(), pad(today.getMonth() + 1), pad(today.getDate())].join('-');
    const [year, month] = (value || localDay).split('-');
    const months = new Intl.DateTimeFormat(locale, { month: 'long', timeZone: 'UTC' });
    const weekdays = new Intl.DateTimeFormat(locale, { weekday: 'short', timeZone: 'UTC' });
    const sequence = (n, fn) => Array.from({ length: n }, (_, i) => fn(i)).join('');
    box.innerHTML = `<div class="dt-nav">
      <button type="button" class="btn icon" aria-label="${t('Voriger Monat')}">‹</button>
      <select aria-label="${t('Monat')}">${sequence(12, (i) => `<option>${months.format(Date.UTC(2024, i, 1))}</option>`)}</select>
      <input type="text" inputmode="numeric" aria-label="${t('Jahr')}" maxlength="4" value="${year}">
      <button type="button" class="btn icon" aria-label="${t('Nächster Monat')}">›</button></div>
      <div class="dt-days">${sequence(7, (i) => `<small>${weekdays.format(Date.UTC(2024, 0, i + 1))}</small>`)}</div>
      <div class="dt-days" aria-live="polite"></div>`;
    const mon = box.querySelector('select'), y = box.querySelector('input'), days = box.lastElementChild;
    mon.selectedIndex = month - 1;
    const render = () => {
      days.replaceChildren();
      if (!/^\d{4}$/.test(y.value) || +y.value === 0) return;
      const prefix = y.value + '-' + pad(mon.selectedIndex + 1) + '-';
      const first = new Date(prefix + '01T00:00:00Z');
      const start = (first.getUTCDay() + 6) % 7;
      first.setUTCMonth(mon.selectedIndex + 1, 0);
      days.innerHTML = sequence(first.getUTCDate(), (i) => {
        const iso = prefix + pad(i + 1);
        return `<button type="button" data-day="${iso}" aria-label="${dateText(iso)}" aria-pressed="${iso === value}"
          ${i ? '' : 'style="grid-column:' + (start + 1) + '"'} ${iso === localDay ? 'aria-current="date"' : ''}
          ${inRange(input, iso) ? '' : 'disabled'}>${i + 1}</button>`;
      });
    };
    const shift = (step) => {
      const m = mon.selectedIndex + step;
      const next = +y.value + Math.floor(m / 12);
      if (!Number.isInteger(next) || next < 1 || next > 9999) return;
      mon.selectedIndex = (m + 12) % 12;
      y.value = String(next).padStart(4, '0');
      render();
    };
    days.onclick = (e) => { if (e.target.dataset.day) pick(e.target.dataset.day); };
    box.querySelector('button').onclick = () => shift(-1);
    box.querySelector('button:last-child').onclick = () => shift(1);
    y.oninput = mon.onchange = render;
    render();
  }

  function clock(box, seconds, value, pick) {
    const parts = (value || '12:00').split(':');
    const labels = ['Stunde', 'Minute', 'Sekunde'].slice(0, seconds ? 3 : 2);
    box.innerHTML = `<div class="dt-clock">${labels.map((label, i) =>
      `<label>${t(label)}<select>${Array.from({ length: i ? 60 : 24 }, (_, n) =>
        `<option${pad(n) === (parts[i] || '00') ? ' selected' : ''}>${pad(n)}</option>`).join('')}</select></label>`).join('')}</div>
      <button type="button" class="btn primary">${t('Übernehmen')}</button>`;
    box.querySelector('button').onclick = () => pick(Array.from(box.querySelectorAll('select'), (el) => el.value).join(':'));
  }

  function show(button) {
    const input = button.previousElementSibling;
    if (input.disabled) return;
    const dlg = document.createElement('dialog');
    dlg.className = 'dt-picker';
    dlg.setAttribute('aria-label', button.title);
    dlg.innerHTML = `<header><b>${button.title}</b><button type="button" class="btn ghost icon" aria-label="${t('Schließen')}">×</button></header><div></div>`;
    const pick = (iso) => {
      write(input, iso);
      dlg.close();
      input.dispatchEvent(new Event('input', { bubbles: true }));
      input.dispatchEvent(new Event('change', { bubbles: true }));
    };
    const value = read(input);
    if (input.dataset.dt === 'date') calendar(dlg.lastElementChild, input, value, pick);
    else clock(dlg.lastElementChild, input.dataset.dt === 'seconds', value, pick);
    dlg.onkeydown = (e) => e.stopPropagation();
    dlg.querySelector('header button').onclick = () => dlg.close();
    dlg.onclose = () => dlg.remove();
    document.body.append(dlg);
    dlg.showModal();
  }
  document.addEventListener('click', (e) => {
    const b = e.target.closest('.dt-field button');
    if (b) show(b);
  });
  document.addEventListener('input', (e) => {
    if (e.target.matches?.('input[data-dt]')) read(e.target);
  }, true);
  document.addEventListener('blur', (e) => {
    if (!e.target.matches?.('input[data-dt]')) return;
    const iso = read(e.target);
    if (iso) write(e.target, iso);
  }, true);
  window.skDates = { field, pair, read, write, getPair, setPair, dateText, parseDate };
})();
