#!/usr/bin/env node
// Prüft die Oberfläche im Browser: startet das Programm mit einem frischen Datenordner und Beispieldaten, öffnet
// jede Seite aus dem Menü mit allen Reitern und Unterseiten (aktuelles Jahr und Vorjahr) bei 1366 px und 390 px und
// meldet:
//   - »null«, »undefined«, »NaN«, »Infinity« oder »[object …]« und Rohdaten wie »2026-12-27« im sichtbaren Text
//     (auch in eingeklappten Karten),
//   - JavaScript-Fehler und Fehlermeldungen in der Konsole,
//   - Serverantworten ab 500 und unerwartete 4xx-Antworten,
//   - Seiten, die breiter als der Bildschirm sind (außer dem Lageplan am Handy).
// Aufruf aus dem Projektordner: node scripts/oberflaeche-pruefen.cjs [--leer] [--bild ORDNER]
// --leer: ohne Beispieldaten (frisch eingerichteter, leerer Verein).
// Braucht Playwright mit Chromium (in der Entwicklungsumgebung vorinstalliert). Endet mit Code 1, wenn etwas auffällt.
'use strict';
const { chromium } = require('playwright');
const { spawn, execFileSync } = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');

const projekt = path.resolve(__dirname, '..');
const ohneBeispiele = process.argv.includes('--leer');
const bildOrdner = process.argv.includes('--bild') ? process.argv[process.argv.indexOf('--bild') + 1] : '';
const port = 18000 + Math.floor(Math.random() * 2000);
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'km-ui-'));
const programm = path.join(tmp, 'km');
const daten = path.join(tmp, 'daten');
fs.mkdirSync(daten);

// Reiter-Leisten (Unterseiten) und runde Filterknöpfe im Seiteninhalt
const LEISTEN = '#app .reiter, #app .subtabs';
const funde = [];
const melde = (wo, was) => { funde.push(`${wo}: ${was}`); console.log(`  ! ${wo}: ${was}`); };

async function main() {
  console.log('Programm bauen …');
  execFileSync('go', ['build', '-o', programm, '.'], { cwd: projekt, stdio: 'inherit' });
  const server = spawn(programm, ['-data', daten, '-no-browser', '-port', String(port)], { stdio: ['ignore', 'pipe', 'pipe'] });
  let serverLog = '';
  server.stdout.on('data', (d) => { serverLog += d; });
  server.stderr.on('data', (d) => { serverLog += d; });
  const basis = `http://127.0.0.1:${port}`;
  for (let i = 0; i < 100; i++) {
    try { if ((await fetch(basis + '/api/state')).ok) break; } catch { /* startet noch */ }
    await new Promise((r) => setTimeout(r, 100));
  }
  const browser = await chromium.launch();
  try {
    for (const breite of [1366, 390]) {
      const ctx = await browser.newContext({ viewport: { width: breite, height: breite > 500 ? 900 : 844 }, locale: 'de-DE' });
      const page = await ctx.newPage();
      let wo = 'Start';
      let offen = 0;
      page.on('request', () => { offen++; });
      page.on('requestfinished', () => { offen--; });
      page.on('requestfailed', (r) => { offen--; if (!/aborted/i.test(r.failure()?.errorText || '')) melde(wo, `Anfrage gescheitert: ${r.url()} ${r.failure()?.errorText}`); });
      page.on('pageerror', (e) => melde(wo, `JS-Fehler: ${e.message}`));
      page.on('console', (m) => { if (m.type() === 'error' && !/Failed to load resource/.test(m.text())) melde(wo, `Konsole: ${m.text()}`); });
      page.on('response', (r) => {
        const s = r.status();
        // 401/403/404 sind auf manchen Seiten erwartbar (z. B. kein Logo, kein Update-Check); ab 500 ist es ein Fehler
        if (s >= 500 || s === 400) melde(wo, `HTTP ${s} ${r.request().method()} ${r.url().replace(basis, '')}`);
      });
      const ruhig = async () => {
        // warten, bis 400 ms lang keine Anfrage mehr läuft und nichts mehr neu gezeichnet wird
        let still = 0;
        for (let i = 0; i < 100 && still < 4; i++) {
          await page.waitForTimeout(100);
          still = offen <= 0 ? still + 1 : 0;
        }
      };
      await page.goto(basis + '/');
      await ruhig();
      if (breite === 1366 && !ohneBeispiele) {
        await page.evaluate(async () => { await api('POST', '/api/admin/beispieldaten'); });
      }
      await page.evaluate(() => { try { localStorage.clear(); } catch { /* egal */ } });
      await page.goto(basis + '/');
      await ruhig();
      // Einführung und Willkommensdialoge schließen
      await page.evaluate(() => document.querySelectorAll('dialog[open]').forEach((d) => d.close()));

      const pruefen = async (name) => {
        wo = `${breite}px ${name}`;
        await ruhig();
        const r = await page.evaluate(() => {
          document.querySelectorAll('details').forEach((d) => { d.open = true; });
          const text = (document.getElementById('app') || document.body).innerText;
          const treffer = text.match(/.{0,40}(\bnull\b|\bundefined\b|\bNaN\b|Infinity|\[object [A-Za-z]+\]|\b20\d\d-\d\d-\d\d).{0,40}/g) || [];
          return { treffer, breit: document.documentElement.scrollWidth, fenster: window.innerWidth, laenge: text.length, lageplan: S.tab === 'lageplan' };
        });
        for (const t of r.treffer) melde(wo, `Text: »${t.trim()}«`);
        if (r.breit > r.fenster + 1 && !(r.lageplan && breite < 500)) melde(wo, `Seite ${r.breit}px breit bei ${r.fenster}px Fenster`);
        if (r.laenge < 40) melde(wo, `Seite fast leer (${r.laenge} Zeichen)`);
        if (bildOrdner) {
          fs.mkdirSync(bildOrdner, { recursive: true });
          await page.screenshot({ path: path.join(bildOrdner, `${breite}-${name.replace(/[^\wäöüÄÖÜß-]+/g, '_')}.png`), fullPage: true });
        }
        await page.evaluate(() => document.querySelectorAll('dialog[open]').forEach((d) => d.close()));
      };

      const ziele = await page.evaluate(() => NAV.flatMap((g) => g.items.flatMap((it) => (it.reiter || [it])
        .filter((y) => navSichtbar(y, S.state)).map((y) => ({ x: y.admin ? { admin: y.admin } : { tab: y.tab }, name: navLabel(y) })))));
      let seiten = 0;
      for (const z of ziele) {
        for (const vorjahr of [false, true]) {
          const name = z.name + (vorjahr ? ' (Vorjahr)' : '');
          const ok = await page.evaluate(async ({ x, vorjahr }) => {
            await navGeh(x);
            if (!vorjahr) return true;
            if (S.tab === 'admin' || S.tab === 'uebersicht' || S.tab === 'termine' || S.tab === 'lageplan') return false;
            const j = S.state.years.filter((y) => y < S.state.currentYear);
            if (!j.length) return false;
            S.year = Math.max(...j);
            await reload();
            return true;
          }, { x: z.x, vorjahr });
          if (!ok) continue;
          await pruefen(name);
          seiten++;
          // Unterseiten und Filter: alle Reiter-Leisten im Inhalt durchklicken (die Menü-Reiter sind schon besucht)
          const leisten = await page.locator(LEISTEN).count();
          for (let l = 0; l < leisten; l++) {
            const knoepfe = page.locator(LEISTEN).nth(l).locator('button');
            const n = await knoepfe.count();
            for (let k = 0; k < n; k++) {
              const b = page.locator(LEISTEN).nth(l).locator('button').nth(k);
              if (!(await b.count()) || (await b.getAttribute('aria-selected')) === 'true') continue;
              const label = (await b.innerText()).trim();
              const istMenue = await page.evaluate((t) => NAV.some((g) => g.items.some((it) => (it.reiter || []).some((y) => navLabel(y) === t))), label);
              if (istMenue) continue;
              await b.click();
              await pruefen(`${name} › ${label}`);
              seiten++;
            }
          }
        }
      }
      console.log(`${breite}px: ${seiten} Seiten geprüft`);
      await ctx.close();
    }
  } finally {
    await browser.close();
    server.kill();
    if (/panic|Interner Fehler/.test(serverLog)) melde('Server', serverLog.split('\n').filter((z) => /panic|Interner Fehler/.test(z)).slice(0, 5).join(' | '));
    fs.rmSync(tmp, { recursive: true, force: true });
  }
  if (funde.length) {
    console.log(`\n${funde.length} Auffälligkeiten.`);
    process.exit(1);
  }
  console.log('\nOhne Befund.');
}

main().catch((e) => { console.error(e); process.exit(2); });
