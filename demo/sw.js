/* Service Worker der Online-Demo: Er fängt jede Anfrage der Oberfläche an »api/…« ab (auch Vorschau-Rahmen,
   Bilder und Downloads) und reicht sie an das Programm weiter, das als WebAssembly im Browser-Tab läuft
   (demo-start.js, kmAnfrage). Alles andere lädt der Browser wie gewohnt von der Webseite. */
'use strict';

const BASIS = new URL('./', self.registration.scope).pathname; // z. B. /Kleingarten-Manager/demo/
const OHNE_INHALT = new Set([101, 204, 205, 304]);
let programm = null; // zuletzt bedienter Tab, in dem das Programm läuft

self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()));
self.addEventListener('message', (e) => {
  if (!e.data) return;
  if (e.data.typ === 'programm' && e.source) programm = e.source.id;
  // Nach hartem Neuladen (Strg+Umschalt+R) hat der Tab keinen Service Worker: wieder übernehmen
  if (e.data.typ === 'uebernehmen') e.waitUntil(self.clients.claim());
});

self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url);
  if (url.origin !== self.location.origin || !url.pathname.startsWith(BASIS + 'api/')) return;
  e.respondWith(weiterleiten(e, url));
});

// Tab mit dem Programm finden: der anfragende Tab selbst, sonst (Vorschau-Rahmen, neues Fenster) der zuletzt bediente –
// so sieht jeder Tab seine eigenen Daten –, notfalls irgendein Demo-Tab.
async function programmTab(e) {
  const istDemo = (c) => c && c.type === 'window' && new URL(c.url).pathname.startsWith(BASIS) && !new URL(c.url).pathname.startsWith(BASIS + 'api/');
  if (e.clientId) {
    const c = await self.clients.get(e.clientId);
    if (istDemo(c) && c.frameType === 'top-level') return c;
  }
  if (programm) {
    const c = await self.clients.get(programm);
    if (c) return c;
  }
  const alle = await self.clients.matchAll({ type: 'window' });
  return alle.find((c) => istDemo(c) && c.frameType !== 'nested') || null;
}

function antwortJSON(status, text) {
  return new Response(JSON.stringify({ error: text }), { status, headers: { 'Content-Type': 'application/json; charset=utf-8' } });
}

async function weiterleiten(e, url) {
  const tab = await programmTab(e);
  if (!tab) return antwortJSON(503, 'Die Demo ist nicht mehr geladen. Bitte die Seite neu laden.');
  const methode = e.request.method;
  const inhalt = methode === 'GET' || methode === 'HEAD' ? null : new Uint8Array(await e.request.arrayBuffer());
  const kopf = {};
  e.request.headers.forEach((v, k) => { kopf[k] = v; });
  const pfad = '/' + url.pathname.slice(BASIS.length) + url.search;
  const kanal = new MessageChannel();
  const antwort = new Promise((fertig) => { kanal.port1.onmessage = (m) => fertig(m.data); });
  tab.postMessage({ typ: 'anfrage', methode, pfad, kopf, inhalt }, [kanal.port2]);
  const a = await Promise.race([antwort, new Promise((f) => setTimeout(() => f(null), 120000))]);
  if (!a) return antwortJSON(504, 'Die Demo antwortet nicht. Bitte die Seite neu laden.');
  return new Response(OHNE_INHALT.has(a.status) ? null : a.inhalt, { status: a.status, headers: a.kopf });
}
