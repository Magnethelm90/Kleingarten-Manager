#!/usr/bin/env node
// Bedient die Oberfläche wie ein Mensch und prüft, ob das Richtige gespeichert und angezeigt wird: tippen, speichern,
// Doppelklick, Fehler beim Hochladen, Seitenwechsel nach einer Buchung, altes Jahr, Anzeigegröße. Ergänzt
// oberflaeche-pruefen.cjs, das die Seiten nur öffnet und ansieht.
// Aufruf aus dem Projektordner: node scripts/bedienung-pruefen.cjs [Teil des Namens]
// KM_PROGRAMM=<Datei> nimmt ein fertig gebautes Programm (z. B. eine ältere Fassung zum Vergleich).
// Braucht Playwright mit Chromium. Endet mit Code 1, wenn etwas nicht stimmt. Neue Fehler aus der Oberfläche: hier einen
// Fall ergänzen, der ohne die Korrektur scheitert.
'use strict';
const { chromium } = require('playwright');
const { spawn, execFileSync } = require('child_process');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');

const projekt = path.resolve(__dirname, '..');
const nur = process.argv[2] || '';
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'km-bedienung-'));
const faelle = [];
const fall = (name, fn) => faelle.push({ name, fn });
const gleich = (ist, soll, was) => assert.deepStrictEqual(ist, soll, `${was}: ${JSON.stringify(ist)} statt ${JSON.stringify(soll)}`);
const pause = (ms) => new Promise((r) => { setTimeout(r, ms); });

// Wartet, bis fn im Browser etwas Wahres liefert.
const warte = (p, fn, arg) => p.waitForFunction(fn, arg, { timeout: 6000 });
const knopf = (p, text) => p.locator('dialog[open]').last().locator('.dfoot button', { hasText: text }).first();
const geh = (p, x) => p.evaluate((ziel) => navGeh(ziel), x);
const PNG = { name: 'beleg.png', mimeType: 'image/png', buffer: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64') };

fall('Zahlen: deutsche Schreibweise', async (p) => {
  const r = await p.evaluate(() => ['1.234', '1.234,5', '-1.234', '1.234.567', '0.035', '12.5', '2,5', '1234', '191.53'].map(parseNum));
  gleich(r, [1234, 1234.5, -1234, 1234567, 0.035, 12.5, 2.5, 1234, 191.53], 'gelesene Zahlen');
});

fall('Garten ohne Strom: Zählerstand wird gespeichert', async (p) => {
  const id = await p.evaluate(async () => {
    const x = S.state.paechter[0];
    await api('PUT', '/api/admin/paechter/' + x.id, { ...x, ohneStrom: true });
    S.tab = 'eingabe'; S.eingabeMode = 'schnell'; S.quickId = x.id; await reload();
    return x.id;
  });
  await p.fill('[data-f=wasserAkt]', '999');
  await p.press('[data-f=wasserAkt]', 'Enter');
  await pause(500);
  gleich(await p.evaluate(async (i) => (await api('GET', '/api/state')).ablesungen[i].wasserAkt, id), 999, 'Wasserstand');
});

fall('Übersicht zeigt den Kassenbestand nach einer Ausgabe', async (p) => {
  await geh(p, { tab: 'uebersicht' });
  await warte(p, () => S.dashKasse);
  await p.evaluate(async () => { await api('POST', '/api/admin/ausgaben', { datum: todayIso(), beschreibung: 'Test', betrag: 100, kategorie: 'Sonstiges' }); await navGeh({ tab: 'zahlungen' }); await navGeh({ tab: 'uebersicht' }); });
  await pause(800);
  const r = await p.evaluate(async () => [S.dashKasse.kassenbestand, (await api('GET', '/api/admin/kassenbericht')).kassenbestand]);
  gleich(r[0], r[1], 'Kassenbestand');
});

fall('Kassenbericht und Kassenprüfung kennen neue Buchungen', async (p) => {
  await geh(p, { admin: 'kassenbericht' });
  await warte(p, () => S.kasse && S.pruefung);
  await p.evaluate(async () => { await navGeh({ tab: 'zahlungen' }); await api('POST', '/api/admin/ausgaben', { datum: todayIso(), beschreibung: 'Test 2', betrag: 50, kategorie: 'Sonstiges' }); await navGeh({ admin: 'kassenbericht' }); });
  await pause(800);
  const soll = await p.evaluate(async () => (await api('GET', '/api/admin/kassenbericht')).kassenbestand);
  gleich(await p.evaluate(() => S.kasse.kassenbestand), soll, 'Kassenbericht');
  // im Kassenbericht selbst gebucht: die Prüfung daneben muss mitziehen
  await p.click('button:has-text("+ Ausgabe erfassen")');
  const felder = p.locator('dialog[open] .dbody input[type=text]');
  await felder.nth(0).fill('Test 3');
  await felder.nth(2).fill('1.000');
  await knopf(p, /^Speichern$/).click();
  await pause(900);
  gleich(await p.evaluate(() => S.kasse.kassenbestand), Math.round((soll - 1000) * 100) / 100, 'Kassenbericht nach Ausgabe über 1.000');
  gleich(await p.evaluate(() => S.pruefung.kassenbestand), Math.round((soll - 1000) * 100) / 100, 'Kassenprüfung');
});

fall('Kassenbericht lädt bei einem Fehler nicht endlos', async (p) => {
  let n = 0;
  await p.route('**/api/admin/kassenbericht*', (r) => { n++; r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"Test"}' }); });
  await p.evaluate(() => { S.kasse = null; });
  await geh(p, { admin: 'kassenbericht' });
  await pause(1200);
  await p.unroute('**/api/admin/kassenbericht*');
  assert(n >= 1 && n < 6, `${n} Anfragen in gut einer Sekunde`);
});

fall('Ausgabe: scheitert der Beleg, wird nicht doppelt gebucht', async (p) => {
  await geh(p, { admin: 'kassenbericht' });
  await p.waitForSelector('button:has-text("+ Ausgabe erfassen")');
  await p.click('button:has-text("+ Ausgabe erfassen")');
  const felder = p.locator('dialog[open] .dbody input[type=text]');
  await felder.nth(0).fill('Einmalig');
  await felder.nth(2).fill('12,50');
  await p.setInputFiles('dialog[open] input[type=file]', PNG);
  await p.route('**/beleg?*', (r) => r.abort());
  await knopf(p, /^Speichern$/).click();
  await pause(500);
  await p.unroute('**/beleg?*');
  await knopf(p, /^Speichern$/).click();
  await pause(700);
  const l = await p.evaluate(async () => (await api('GET', '/api/admin/kassenbericht')).ausgaben.filter((x) => x.beschreibung === 'Einmalig').map((x) => (x.belege || []).length));
  gleich(l, [1], 'Ausgaben (Belege je Eintrag)');
});

fall('Mangel: scheitert das Foto, entsteht kein zweiter Mangel', async (p) => {
  await geh(p, { admin: 'maengel' });
  await p.click('button:has-text("+ Mangel eintragen")');
  await p.locator('dialog[open] .dbody input[type=text]').first().fill(await p.evaluate(() => S.state.paechter.find((x) => x.gartennr).gartennr));
  await p.locator('dialog[open] textarea').fill('Nur einmal');
  await p.setInputFiles('dialog[open] input[type=file]', PNG);
  await p.route('**/foto', (r) => r.abort());
  await knopf(p, /^Speichern$/).click();
  await pause(500);
  await p.unroute('**/foto');
  await knopf(p, /^Speichern$/).click();
  await pause(700);
  gleich(await p.evaluate(async () => (await api('GET', '/api/admin/maengel')).filter((x) => x.beschreibung === 'Nur einmal').map((x) => !!x.foto)), [true], 'Mängel (Foto)');
});

fall('Doppelklick auf »Speichern« speichert nur einmal', async (p) => {
  await geh(p, { admin: 'verwaltung' });
  await p.click('button:has-text("+ Beschluss")');
  await p.locator('dialog[open] input[type=text]').first().fill('Doppelt?');
  await knopf(p, 'Speichern').evaluate((b) => { b.click(); b.click(); });
  await pause(700);
  gleich(await p.evaluate(async () => (await api('GET', '/api/admin/beschluesse')).filter((x) => x.titel === 'Doppelt?').length), 1, 'Beschlüsse');
});

fall('Suche im Rechnungsarchiv nimmt mehr als einen Buchstaben an', async (p) => {
  await p.evaluate(async () => { S.invTab = 'archiv'; await navGeh({ tab: 'rechnungen' }); });
  await p.click('input[placeholder^="Suche über alle"]');
  await p.keyboard.type('Muster', { delay: 50 });
  await pause(300);
  gleich(await p.inputValue('input[placeholder^="Suche über alle"]'), 'Muster', 'Suchfeld');
});

fall('Lageplan: Garten folgt der Maus auch bei großer Anzeige', async (p) => {
  await p.evaluate(async () => { zoomSetzen(1.5); await navGeh({ tab: 'lageplan' }); });
  await p.click('button:has-text("bearbeiten"), button:has-text("anordnen")');
  await pause(200);
  const k = p.locator('.lagekarte .kachel').first();
  const a = await k.boundingBox();
  await p.mouse.move(a.x + 10, a.y + a.height / 2);
  await p.mouse.down();
  await p.mouse.move(a.x + 130, a.y + a.height / 2, { steps: 5 });
  const b = await k.boundingBox();
  await p.mouse.up();
  await p.evaluate(() => { S.lageEntwurf = null; zoomSetzen(1); render(); });
  assert(Math.abs(b.x - a.x - 120) <= 16, `Maus 120 Pixel, Garten ${b.x - a.x}`);
});

fall('Große Anzeige: Menü, Dialoge und »Mehr« bleiben im Fenster', async (p) => {
  await p.evaluate(async () => { zoomSetzen(1.5); await navGeh({ admin: 'paechter' }); });
  await pause(300);
  const seite = await p.evaluate(() => document.querySelector('aside.sidebar').getBoundingClientRect().bottom);
  assert(seite <= 902, `Menü endet bei ${seite} von 900`);
  await p.locator('.mehr-knopf').first().click();
  const m = await p.evaluate(() => { const k = document.querySelector('.mehr.offen .mehr-knopf').getBoundingClientRect(), l = document.querySelector('.mehr.offen .mehr-liste').getBoundingClientRect(); return [Math.round(l.right - k.right), Math.round(Math.min(Math.abs(l.top - k.bottom), Math.abs(k.top - l.bottom)))]; });
  assert(Math.abs(m[0]) <= 3 && m[1] <= 8, `»Mehr« steht ${m[0]}/${m[1]} Pixel neben dem Knopf`);
  await p.evaluate(() => { modal('Lang', h('div', null, Array.from({ length: 80 }, (_, i) => h('p', null, 'Zeile ' + i))), [{ label: 'Zu', value: 1 }]); });
  await pause(300);
  const d = await p.evaluate(() => { const g = document.querySelector('dialog[open]'); return [g.querySelector('.dfoot').getBoundingClientRect().bottom, g.getBoundingClientRect().bottom]; });
  assert(d[0] <= d[1] + 2 && d[1] <= 900, `Dialogfuß bei ${d[0]}, Dialog bis ${d[1]}`);
  await p.evaluate(() => zoomSetzen(1));
});

fall('»Gut lesbar«: zweite Tabellenkopfzeile verdeckt die erste nicht', async (p) => {
  await p.evaluate(async () => { document.documentElement.classList.add('gutlesbar'); S.eingabeMode = 'tabelle'; await navGeh({ tab: 'eingabe' }); });
  const r = await p.evaluate(() => [document.querySelector('thead tr.group th').offsetHeight, parseFloat(getComputedStyle(document.querySelector('thead tr.sub th')).top)]);
  assert(Math.abs(r[0] - r[1]) <= 2, `Gruppenzeile ${r[0]} hoch, Unterzeile beginnt bei ${r[1]}`);
});

fall('Leere Listen haben eine richtige Überschrift', async (p) => {
  await p.evaluate(async () => { for (const w of await api('GET', '/api/admin/wartungsplan')) await api('DELETE', '/api/admin/wartungsplan/' + w.id); S.invSeite = 'wartung'; await navGeh({ admin: 'inventar' }); });
  await warte(p, () => S.inventar);
  gleich(await p.locator('#app .leer b, #app .leer h3, #app .leer h4').first().innerText(), 'Noch keine Pflegearbeiten', 'Überschrift Pflegeplan');
});

fall('Wahl: ein Kandidat mit leerer zweiter Zeile', async (p) => {
  await p.evaluate(async () => { S.verwSeite = 'aemter'; await navGeh({ admin: 'verwaltung' }); });
  await p.click('button:has-text("Wahl durchführen")');
  await p.locator('dialog[open] input[list=amt-vorschlaege-w]').fill('Testamt');
  await p.locator('.wahl-zeile input[type=text]').first().fill('Erika Muster');
  await p.locator('.wahl-zeile input[type=number]').first().fill('20');
  await p.locator('dialog[open] .field', { hasText: 'Nein-Stimmen' }).last().locator('input').fill('5');
  await knopf(p, 'Auszählen').click();
  await pause(600);
  gleich(await p.locator('dialog[open] .dhead').last().innerText(), 'Gewählt: Erika Muster', 'Ergebnis');
});

fall('Arbeitsstunden nachtragen mit Komma', async (p) => {
  await geh(p, { admin: 'berichte' });
  const vor = await p.evaluate(async () => (await api('GET', `/api/admin/stundenkonto?year=${S.state.currentYear}`)).zeilen[0].ist);
  await p.evaluate(() => { stundenkontoDialog(S.state.currentYear); });
  await p.locator('dialog[open] button:has-text("+ Stunden")').first().click();
  await p.locator('dialog[open]').last().locator('input').fill('2,5');
  await knopf(p, 'Eintragen').click();
  await pause(600);
  gleich(await p.evaluate(async () => (await api('GET', `/api/admin/stundenkonto?year=${S.state.currentYear}`)).zeilen[0].ist), vor + 2.5, 'Stunden');
});

fall('Jahreszahlen: schneller Wechsel zeigt den letzten Reiter', async (p) => {
  await p.route('**/api/admin/jahresmeldung*', async (r) => { await pause(500); await r.continue(); });
  await p.evaluate(() => { jahreszahlenDialog(S.state.currentYear); });
  await p.locator('dialog[open] button', { hasText: 'Jahresmeldung' }).first().click();
  await p.locator('dialog[open] button', { hasText: 'Statistik' }).first().click();
  await pause(1200);
  await p.unroute('**/api/admin/jahresmeldung*');
  assert(/hat sich der Verein über die Jahre/.test(await p.locator('.jz-inhalt').innerText()), 'Statistik erwartet');
});

fall('Cockpit: »Schwund ansehen« öffnet die Karte', async (p) => {
  await p.evaluate(() => zielOeffnen('admin:kassenbericht:schwund'));
  await warte(p, () => document.getElementById('kb-schwund'));
  gleich(await p.evaluate(() => document.getElementById('kb-schwund').open), true, 'Karte offen');
});

fall('Tabellendruck: Haken »Geprüft« bleibt sichtbar', async (p) => {
  await geh(p, { admin: 'kassenbericht' });
  await p.waitForSelector('table .tab-druck, .tab-druck', { state: 'attached' });
  const r = await p.evaluate(async () => {
    const a = S.kasse.ausgaben[0];
    await api('PUT', `/api/admin/ausgaben/${a.id}/geprueft?year=${S.kasseYear}`, { geprueft: true });
    await refreshKasse(); await new Promise((z) => { setTimeout(z, 400); });
    let text = ''; window.print = () => { text = document.getElementById('druckflaeche').innerText; };
    const t = [...document.querySelectorAll('#app main table')].find((x) => /Geprüft/.test(x.tHead ? x.tHead.innerText : ''));
    t._druck.click();
    return text;
  });
  assert(/✓/.test(r), 'kein Haken im Ausdruck');
});

fall('Zahlungen: Ratenplan und Lastschrift werden nicht wie gewöhnliche Rückstände gemahnt', async (p) => {
  await geh(p, { tab: 'zahlungen' });
  const r = await p.evaluate(async () => {
    if (!(S.state.archive || []).some((e) => e.status === 'gueltig')) { await api('POST', '/api/invoices/issue', {}); await reload(); }
    const offen = S.state.archive.filter((e) => e.status === 'gueltig' && e.gesamt > 100 && payOpen(e) === payTotal(e)).slice(0, 3);
    if (offen.length < 3) throw new Error('zu wenige offene Rechnungen');
    for (const e of S.state.archive) if (!offen.includes(e)) e.faellig = isoInTagen(30);
    const [spaeter, rate, last] = offen;
    spaeter.ratenplan = [{ faellig: isoInTagen(10), betrag: 40 }, { faellig: isoInTagen(40), betrag: payTotal(spaeter) - 40 }];
    rate.ratenplan = [{ faellig: isoInTagen(-10), betrag: 40 }, { faellig: isoInTagen(40), betrag: payTotal(rate) - 40 }];
    for (const e of [spaeter, rate]) e.faellig = ratenFaellig(e);
    last.faellig = isoInTagen(-3); last.einzug = true;
    S.payFilter = 'offen'; render();
    const zeile = (e) => [...document.querySelectorAll('main table tbody tr')].find((t) => t.innerText.includes(e.nummer));
    const alle = [...document.querySelectorAll('button')].find((b) => /^Alle überfälligen/.test(b.innerText));
    alle.click();
    return { gesperrt: zeile(spaeter).querySelector('input').disabled, gewaehlt: [...S.mahnSel].join(), rate: rate.id, lastschrift: zeile(last).innerText,
      karten: [...document.querySelectorAll('.card.stat')].find((k) => /Überfällig/.test(k.innerText)).innerText, soll: eur(40 + payOpen(last)) };
  });
  gleich(r.gesperrt, true, 'Haken bei noch nicht fälliger Rate gesperrt');
  gleich(r.gewaehlt, r.rate, 'nur die überfällige Rate ausgewählt');
  assert(/per Lastschrift/.test(r.lastschrift), 'Hinweis »per Lastschrift« fehlt');
  assert(r.karten.includes(r.soll), `Überfällig: ${r.karten} statt ${r.soll}`);
  await p.locator('button', { hasText: 'Mahn-Vorschlag' }).click();
  const zeilen = await p.locator('dialog[open] tbody tr').evaluateAll((l) => l.map((t) => [t.querySelector('input').checked, t.innerText]));
  gleich(zeilen.length, 2, 'Zeilen im Vorschlag');
  gleich(zeilen.filter((z) => z[0]).length, 1, 'angehakt');
  assert(zeilen.some((z) => !z[0] && /per Lastschrift eingezogen/.test(z[1])), 'Lastschrift nicht erklärt');
});

fall('Mahnung fragt nach, wenn per Lastschrift eingezogen wird', async (p) => {
  await geh(p, { tab: 'zahlungen' });
  await p.evaluate(async () => {
    if (!(S.state.archive || []).some((e) => e.status === 'gueltig')) { await api('POST', '/api/invoices/issue', {}); await reload(); }
    const [a, b] = S.state.archive.filter((e) => e.status === 'gueltig' && e.gesamt > 100 && payOpen(e) === payTotal(e));
    a.einzug = true; window.namen = [a.name, b.name];
    mahnungErzeugen([a.id, b.id]);
  });
  await p.waitForSelector('dialog[open]');
  const text = await p.locator('dialog[open]').innerText();
  assert(/Lastschrift statt Mahnung/.test(text) && text.includes(await p.evaluate(() => window.namen[0])), `Nachfrage fehlt: ${text}`);
  await knopf(p, 'Ohne Lastschrift mahnen (1)').click();
  await warte(p, () => /Es entstehen: 1 ×/.test((document.querySelector('dialog[open]') || {}).innerText || ''));
});

fall('Lastschrift-Lauf: Rechnung mit Bitte um Überweisung nur nach Bestätigung', async (p) => {
  await p.evaluate(async () => {
    if (!(S.state.archive || []).some((e) => e.status === 'gueltig')) { await api('POST', '/api/invoices/issue', {}); await reload(); }
    await api('PUT', '/api/admin/settings', { ...S.state.settings, iban: 'DE89370400440532013000' });
    await api('PUT', '/api/admin/sepa/einstellungen', { glaeubigerId: 'DE98ZZZ09999999999', faelligkeitstag: 1 });
    const e = S.state.archive.find((x) => x.status === 'gueltig' && x.gesamt > 100 && payOpen(x) === payTotal(x) && !(x.mahnungen || []).length);
    await api('POST', '/api/admin/sepa/mandate', { paechterId: S.state.paechter.find((x) => x.mitgliedsnr === e.mitgliedsnr).id, iban: 'DE02120300000000202051', unterschrieben: todayIso(), monatsbetrag: 0, rechnungen: true });
    await reload(); S.sepaArt = 'rechnungen'; window.nr = e.nummer;
  });
  await geh(p, { admin: 'sepa' });
  await p.locator('main button', { hasText: /^Vorschau$/ }).click();
  await p.waitForSelector('text=Noch nicht dabei');
  assert((await p.locator('main').innerText()).includes('bitte überweisen'), 'Grund fehlt');
  gleich(await p.locator('main button', { hasText: 'Lauf erstellen' }).count(), 0, 'Lauf ohne Bestätigung möglich');
  await p.locator('label', { hasText: 'Auch Rechnungen einziehen' }).locator('input').click();
  await p.waitForSelector('main button:has-text("Lauf erstellen")');
  if (process.env.KM_BILD) await p.screenshot({ path: process.env.KM_BILD });
  await p.locator('main button', { hasText: 'Lauf erstellen' }).click();
  await knopf(p, 'Erstellen').click();
  await warte(p, () => S.state.archive.some((x) => x.nummer === window.nr && x.status === 'gueltig' && x.bezahltAm));
  await p.locator('main button', { hasText: /^Vorschau$/ }).click();
  await warte(p, () => S.sepaVorschau);
  gleich(await p.evaluate(() => S.sepaVorschau.auchUeberweisung), false, 'Bestätigung gilt nur für einen Lauf');
});

fall('Lastschrift-Lauf: Haken ohne geladene Vorschau erstellt nicht mehr als gezeigt', async (p) => {
  await p.evaluate(async () => {
    if (!(S.state.archive || []).some((e) => e.status === 'gueltig')) { await api('POST', '/api/invoices/issue', {}); await reload(); }
    await api('PUT', '/api/admin/settings', { ...S.state.settings, iban: 'DE89370400440532013000' });
    await api('PUT', '/api/admin/sepa/einstellungen', { glaeubigerId: 'DE98ZZZ09999999999', faelligkeitstag: 1 });
    const offen = S.state.archive.filter((x) => x.status === 'gueltig' && x.gesamt > 50 && payOpen(x) === payTotal(x) && !(x.mahnungen || []).length).slice(-2);
    const ids = offen.map((e) => S.state.paechter.find((x) => x.mitgliedsnr === e.mitgliedsnr).id);
    const mandat = (paechterId) => api('POST', '/api/admin/sepa/mandate', { paechterId, iban: 'DE02120300000000202051', unterschrieben: todayIso(), monatsbetrag: 0, rechnungen: true });
    await mandat(ids[0]);
    await api('POST', '/api/invoices/issue', { ids: [ids[0]], replace: true }); // kündigt den Einzug an
    await mandat(ids[1]);
    await reload(); S.sepaArt = 'rechnungen';
    window.vorher = (await api('GET', '/api/admin/sepa')).laeufe.length;
  });
  await geh(p, { admin: 'sepa' });
  await p.locator('main button', { hasText: /^Vorschau$/ }).click();
  await p.waitForSelector('main button:has-text("Lauf erstellen")');
  const gezeigt = await p.evaluate(() => S.sepaVorschau.posten.length);
  await p.route('**/sepa/vorschau*auchUeberweisung=1*', (r) => r.abort());
  await p.locator('label', { hasText: 'Auch Rechnungen einziehen' }).locator('input').click();
  await p.waitForTimeout(400);
  await p.locator('main button', { hasText: 'Lauf erstellen' }).click();
  await knopf(p, 'Erstellen').click();
  await warte(p, async () => (await api('GET', '/api/admin/sepa')).laeufe.length > window.vorher);
  gleich(await p.evaluate(async () => (await api('GET', '/api/admin/sepa')).laeufe[0].posten.length), gezeigt, 'mehr eingezogen als gezeigt');
});

// Ab hier mit zwei Jahren (macht den Jahreswechsel; deshalb am Ende)
const jahreswechsel = (p) => p.evaluate(async () => { if (S.state.years.length < 2) { await api('POST', '/api/admin/jahreswechsel'); S.year = null; await reload(); } });

fall('Einstellungen zeigen das laufende Jahr und behalten Eingaben', async (p) => {
  await jahreswechsel(p);
  await p.evaluate(async () => { S.tab = 'zahlungen'; S.year = Math.min(...S.state.years); await reload(); S.tab = 'admin'; S.adminTab = 'einstellungen'; render(); });
  await warte(p, () => S.state.year === S.state.currentYear);
  await p.waitForSelector('#es-preise');
  const feld = p.locator('#es-preise .field', { has: p.locator('label', { hasText: /^Preis je m³$/ }) }).locator('input');
  await feld.fill('9,99');
  await p.evaluate(() => { document.getElementById('es-bereiche').open = true; });
  await p.locator('#es-bereiche label.bereich', { hasText: 'Jubiläen' }).locator('input').click();
  await pause(600);
  gleich(await p.locator('#es-preise .field', { has: p.locator('label', { hasText: /^Preis je m³$/ }) }).locator('input').inputValue(), '9,99', 'eingetippter Preis');
  await p.locator('#es-bereiche label.bereich', { hasText: 'Jubiläen' }).locator('input').click();
  await pause(400);
});

fall('Pächterwechsel nimmt die Stände aus dem laufenden Jahr', async (p) => {
  await jahreswechsel(p);
  await p.evaluate(async () => { S.tab = 'zahlungen'; S.year = Math.min(...S.state.years); await reload(); });
  const r = await p.evaluate(async () => {
    if (S.state.year === S.state.currentYear) throw new Error('altes Jahr nicht eingestellt');
    const alt = S.state.paechter.find((x) => x.gartennr);
    const soll = (await api('GET', `/api/state?year=${S.state.currentYear}`));
    const q = soll.paechter.find((x) => x.id === alt.id && !soll.issued[alt.id]) || soll.paechter.find((x) => x.gartennr && !soll.issued[x.id] && soll.ablesungen[x.id]);
    paechterwechselDialog(q);
    return { jahr: soll.currentYear };
  });
  await p.waitForSelector('dialog[open]');
  gleich(await p.evaluate(() => S.state.year), r.jahr, 'Jahr im Dialog');
  await knopf(p, 'Abbrechen').click();
});

async function main() {
  let programm = process.env.KM_PROGRAMM;
  if (!programm) {
    programm = path.join(tmp, 'km');
    execFileSync('go', ['build', '-o', programm, '.'], { cwd: projekt, stdio: 'inherit' });
  }
  const daten = path.join(tmp, 'daten');
  fs.mkdirSync(daten);
  const port = 21000 + Math.floor(Math.random() * 5000);
  const server = spawn(path.resolve(programm), ['-data', daten, '-no-browser', '-port', String(port)], { stdio: 'ignore' });
  const basis = `http://127.0.0.1:${port}`;
  for (let i = 0; i < 100; i++) {
    try { if ((await fetch(basis + '/api/state')).ok) break; } catch { /* startet noch */ }
    await pause(100);
  }
  const browser = await chromium.launch();
  let schlecht = 0;
  try {
    const ctx = await browser.newContext({ viewport: { width: 1366, height: 900 }, locale: 'de-DE' });
    const vor = await ctx.newPage();
    await vor.goto(basis + '/');
    await vor.evaluate(async () => { await api('POST', '/api/admin/beispieldaten'); await api('POST', '/api/tutorial'); });
    await vor.close();
    for (const f of faelle.filter((x) => x.name.includes(nur))) {
      const p = await ctx.newPage();
      const js = [];
      p.on('pageerror', (e) => js.push(e.message));
      try {
        await p.goto(basis + '/');
        await warte(p, () => S.state);
        await pause(400);
        await p.evaluate(() => document.querySelectorAll('dialog[open]').forEach((d) => d.close()));
        p.setDefaultTimeout(6000);
        await f.fn(p);
        if (js.length) throw new Error('JS-Fehler: ' + js.join(' | '));
        console.log(`  ok  ${f.name}`);
      } catch (e) {
        schlecht++;
        console.log(`  !!  ${f.name}\n      ${String(e.message).split('\n').slice(0, 3).join('\n      ')}`);
      }
      await p.close();
    }
  } finally {
    await browser.close();
    server.kill();
    fs.rmSync(tmp, { recursive: true, force: true });
  }
  console.log(schlecht ? `\n${schlecht} Fälle fehlgeschlagen.` : '\nAlles in Ordnung.');
  process.exit(schlecht ? 1 : 0);
}

main().catch((e) => { console.error(e); process.exit(2); });
