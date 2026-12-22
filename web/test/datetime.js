// Run with node web/test/datetime.js. No browser or external dependencies.
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

function load(language, browser) {
  const context = vm.createContext({
    localStorage: { getItem: () => language },
    navigator: { language: browser },
    document: { documentElement: { dataset: {} }, addEventListener() {} },
    window: {},
  });
  for (const file of ['i18n.js', 'datetime.js']) {
    vm.runInContext(fs.readFileSync(`${__dirname}/../${file}`, 'utf8'), context);
  }
  return context.window;
}

assert.equal(load(null, 'de-AT').skLocale, 'de-DE');
assert.equal(load(null, 'en-US').skLocale, 'en-GB');
for (const [language, browser, expected] of [['de', 'en-US', '29.02.2024'], ['en', 'de-DE', '29/02/2024']]) {
  const { skDates: dates, skLocale } = load(language, browser);
  assert.equal(skLocale, language === 'de' ? 'de-DE' : 'en-GB');
  assert.equal(dates.dateText('2024-02-29T23:59'), expected + ' 23:59');
  assert.equal(dates.parseDate('29022024'), '2024-02-29');
  assert.equal(dates.parseDate('2023-02-29'), '');
  assert.equal(dates.parseDate('31.04.2024'), '');
  assert.doesNotMatch(dates.field('date', 'Datum'), /placeholder|type="date"/);

  const field = (dt) => ({ dataset: { dt }, required: true, setCustomValidity(message) { this.error = message; } });
  const day = field('date'), time = field('seconds');
  const pair = { querySelectorAll: () => [day, time] };
  dates.setPair(pair, '2024-02-29T23:59:37');
  assert.equal(day.value, expected);
  assert.equal(dates.getPair(pair), '2024-02-29T23:59:37');
  time.value = '0000';
  assert.equal(dates.getPair(pair), '2024-02-29T00:00');
  time.value = '24:00';
  assert.equal(dates.getPair(pair, false), '');
  assert.ok(time.error);
  day.dataset.max = '2024-02-28';
  assert.equal(dates.read(day), '');
  assert.ok(day.error);
}
