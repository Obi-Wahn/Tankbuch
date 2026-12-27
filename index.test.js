// Testet das Einlesen und die Berechnungen aus index.html mit erfundenen Daten.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const page = fs.readFileSync(path.join(__dirname, 'index.html'), 'utf8');
const from = page.indexOf('/* ---------- Backup lesen');
const to = page.indexOf('/* ---------- Diagramme');
assert.ok(from > 0 && to > from, 'Abschnitte in index.html nicht gefunden');
const { load, stats, consumption } = new Function(page.slice(from, to) + ';return { load, stats, consumption }')();

// Eine Tankung: Kilometerstand, Menge und bei Bedarf weitere Spalten.
const fill = (odo, fuel, more = {}) => ({ odo, fuel, full: 1, cost: 10, con: '', missed: 0, excl: 0, ...more });
function car(dist, vol, con, fills) {
  const rows = fills.map((f, i) => [`2024-01-${String(i + 1).padStart(2, '0')} 10:00`, f.odo, f.fuel, f.full, f.cost, f.con, f.missed, f.excl]);
  const lines = [['## Vehicle'], ['Name'], ['Demo'], ['## Log'],
    ['Data', `Odo (${dist})`, `Fuel (${vol})`, 'Full', 'Price (optional)', `${con} (optional)`, 'Missed', 'ExcludeDistance'], ...rows];
  return load({ id: 'x', csv: lines.map(r => r.map(v => `"${v}"`).join(',')).join('\n') + '\n' });
}
const average = c => consumption(c, c.fills);
const near = (got, want) => assert.ok(got != null && Math.abs(got - want) < 1e-9, `${got} statt ${want}`);

test('l/100 km: Volltankungen nach Strecke gewichtet', () => {
  const c = car('km', 'litres', 'l/100km', [fill(0, 40), fill(100, 10), fill(1000, 45)]);
  assert.equal(c.con, 'l/100 km');
  assert.deepEqual(c.fills.map(f => f.con), [null, 10, 5]);
  near(average(c), 5.5);
});

test('mehrere Teiltankungen zählen zur nächsten Volltankung', () => {
  const c = car('km', 'litres', 'l/100km', [fill(0, 40), fill(300, 20, { full: 0 }), fill(600, 15, { full: 0 }), fill(1000, 25)]);
  assert.deepEqual(c.fills.map(f => f.con), [null, null, null, 6]);
  near(average(c), 6);
});

test('ausgelassene Tankung zählt nicht mit', () => {
  const c = car('km', 'litres', 'l/100km', [fill(0, 40), fill(500, 30), fill(2000, 30, { missed: 1 }), fill(2500, 40)]);
  assert.equal(c.fills[2].dist, null);
  assert.equal(c.fills[2].con, null);
  near(average(c), 7);
});

test('ausgenommene Strecke wird abgezogen', () => {
  near(average(car('km', 'litres', 'l/100km', [fill(0, 40), fill(600, 30, { excl: 100 })])), 6);
});

test('fehlende Kosten verfälschen die Kosten je 100 km nicht', () => {
  const c = car('km', 'litres', 'l/100km', [fill(0, 40), fill(500, 30, { cost: '' }), fill(1000, 30, { cost: 50 })]);
  near(average(c), 6);
  near(stats(c.fills).per100, 10);
});

test('km/l bleibt km/l, auch bei Kilometern und Litern', () => {
  const c = car('km', 'litres', 'km/l', [fill(0, 40), fill(100, 10, { con: 10 }), fill(1000, 45, { con: 20 })]);
  assert.equal(c.con, 'km/l');
  assert.deepEqual(c.fills.map(f => f.con), [null, 10, 20]);
  near(average(c), 1000 / 55);
});

test('km/l wird berechnet, wenn der Wert im Backup fehlt', () => {
  assert.equal(car('km', 'litres', 'km/l', [fill(0, 40), fill(500, 25)]).fills[1].con, 20);
});

test('mpg mit Gallonen und Teiltankung', () => {
  const c = car('mi', 'us gallons', 'mpg', [fill(0, 10), fill(100, 10, { con: 10 }), fill(900, 40, { full: 0 }), fill(1000, 5, { con: 20 })]);
  assert.equal(c.con, 'mpg');
  near(average(c), 1000 / 55);
});

test('mpg mit Litern nutzt die Werte aus dem Backup', () => {
  // 100 Meilen mit 10 mpg und 900 Meilen mit 20 mpg, getankt in Litern
  near(average(car('mi', 'litres', 'mpg', [fill(0, 40), fill(100, 45.46, { con: 10 }), fill(1000, 204.57, { con: 20 })])), 1000 / 55);
});

test('ohne zweite Volltankung gibt es keinen Durchschnitt', () => {
  for (const con of ['l/100km', 'km/l', 'mpg']) assert.equal(average(car('km', 'litres', con, [fill(0, 40)])), null);
});
