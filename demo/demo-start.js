/* Start der Online-Demo: Service Worker anmelden, das Programm (WebAssembly) laden, Anfragen des Service Workers
   beantworten und danach die gewohnte Oberfläche starten. Die Liste der Oberflächen-Skripte setzt das Bauskript
   (scripts/demo-bauen.sh) in window.DEMO_SKRIPTE. */
(function () {
  'use strict';
  const RELEASES = 'https://github.com/Magnethelm90/Kleingarten-Manager/releases/latest';

  const lade = document.createElement('div');
  lade.id = 'demo-laden';
  lade.setAttribute('role', 'status');
  lade.style.cssText = 'position:fixed;inset:0;display:flex;align-items:center;justify-content:center;background:#f4f6f1;z-index:9999;font:16px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;color:#1f2a1f;padding:16px';
  const kasten = document.createElement('div');
  kasten.style.cssText = 'max-width:440px;text-align:center';
  const titel = document.createElement('div');
  titel.style.cssText = 'font-weight:600;font-size:1.15rem;margin-bottom:6px';
  titel.textContent = 'Kleingarten-Manager – Online-Demo';
  const text = document.createElement('div');
  text.style.cssText = 'color:#55604f;margin-bottom:14px';
  text.textContent = 'Das Programm wird im Browser gestartet. Das dauert beim ersten Mal einige Sekunden.';
  const balken = document.createElement('div');
  balken.style.cssText = 'height:6px;background:#dfe5d8;border-radius:3px;overflow:hidden';
  const fuellung = document.createElement('div');
  fuellung.style.cssText = 'height:100%;width:3%;background:#2e6b3a;transition:width .2s';
  balken.append(fuellung);
  const stand = document.createElement('div');
  stand.style.cssText = 'color:#55604f;font-size:.85rem;margin-top:8px';
  kasten.append(titel, text, balken, stand);
  lade.append(kasten);
  document.body.append(lade);

  const fehler = (meldung) => {
    titel.textContent = 'Die Demo konnte nicht starten';
    text.textContent = meldung;
    balken.remove();
    stand.textContent = '';
    const a = document.createElement('a');
    a.href = RELEASES;
    a.textContent = 'Programm herunterladen';
    stand.append(a);
  };
  window.kmFehler = (m) => fehler(String(m));

  function leiste() {
    const l = document.createElement('div');
    l.id = 'demo-leiste';
    l.style.cssText = 'position:fixed;left:0;right:0;bottom:0;z-index:50;display:flex;gap:10px;align-items:center;justify-content:center;flex-wrap:wrap;padding:6px 16px;background:#1f3b26;color:#e8efe4;font:13px/1.4 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif';
    const t = document.createElement('span');
    t.textContent = 'Online-Demo mit einem erfundenen Verein. Nichts wird gespeichert, Neuladen setzt alles zurück.';
    const a = document.createElement('a');
    a.href = RELEASES;
    a.textContent = 'Programm herunterladen';
    a.style.cssText = 'color:#fff;font-weight:600';
    const zu = document.createElement('button');
    zu.type = 'button';
    zu.textContent = '×';
    zu.setAttribute('aria-label', 'Hinweis schließen');
    zu.style.cssText = 'background:none;border:0;color:#e8efe4;font-size:18px;line-height:1;cursor:pointer;padding:0 4px';
    zu.onclick = () => { l.remove(); document.body.style.paddingBottom = ''; };
    l.append(t, a, zu);
    document.body.append(l);
    document.body.style.paddingBottom = l.offsetHeight + 'px';
  }

  async function wasmLaden() {
    const antwort = await fetch('km.wasm');
    if (!antwort.ok) throw new Error('Das Programm ließ sich nicht laden (' + antwort.status + ').');
    // komprimiert ausgeliefert nennt Content-Length die gepackte Größe, gezählt wird aber entpackt
    const gesamt = antwort.headers.get('Content-Encoding') ? 0 : Number(antwort.headers.get('Content-Length')) || 0;
    const leser = antwort.body && antwort.body.getReader ? antwort.body.getReader() : null;
    if (!leser) return antwort.arrayBuffer();
    const teile = [];
    let geladen = 0;
    for (;;) {
      const { done, value } = await leser.read();
      if (done) break;
      teile.push(value);
      geladen += value.length;
      const mb = (geladen / 1048576).toFixed(1).replace('.', ',');
      stand.textContent = gesamt ? mb + ' von ' + (gesamt / 1048576).toFixed(1).replace('.', ',') + ' MB' : mb + ' MB';
      fuellung.style.width = (gesamt ? Math.min(95, 3 + (geladen / gesamt) * 90) : Math.min(90, 3 + geladen / 280000)) + '%';
    }
    const alles = new Uint8Array(geladen);
    let pos = 0;
    for (const t of teile) { alles.set(t, pos); pos += t.length; }
    return alles.buffer;
  }

  function skriptLaden(src) {
    return new Promise((fertig, abbruch) => {
      const s = document.createElement('script');
      s.src = src;
      s.onload = fertig;
      s.onerror = () => abbruch(new Error('Datei ' + src + ' fehlt.'));
      document.body.append(s);
    });
  }

  async function start() {
    if (!('serviceWorker' in navigator) || !window.WebAssembly) {
      throw new Error('Dein Browser unterstützt die Demo nicht (Service Worker und WebAssembly werden gebraucht). Bitte einen aktuellen Firefox, Chrome, Edge oder Safari verwenden. Im privaten Fenster von Firefox klappt es nicht.');
    }
    await navigator.serviceWorker.register('sw.js');
    const anmeldung = await navigator.serviceWorker.ready;
    if (!navigator.serviceWorker.controller) {
      await new Promise((fertig, abbruch) => {
        navigator.serviceWorker.addEventListener('controllerchange', fertig, { once: true });
        anmeldung.active.postMessage({ typ: 'uebernehmen' });
        setTimeout(() => abbruch(new Error('Der Browser hat die Demo nicht freigegeben. Bitte die Seite normal neu laden.')), 15000);
      });
    }
    const bereit = new Promise((fertig) => { window.kmBereit = fertig; });
    const go = new Go();
    const { instance } = await WebAssembly.instantiate(await wasmLaden(), go.importObject);
    go.run(instance);
    await bereit;

    // Anfragen, die der Service Worker abgefangen hat, an das Programm geben
    navigator.serviceWorker.addEventListener('message', async (m) => {
      if (!m.data || m.data.typ !== 'anfrage' || !m.ports[0]) return;
      try {
        const a = await window.kmAnfrage(m.data.methode, m.data.pfad, m.data.kopf, m.data.inhalt);
        m.ports[0].postMessage(a, [a.inhalt.buffer]);
      } catch (e) {
        m.ports[0].postMessage({ status: 500, kopf: { 'Content-Type': 'application/json' }, inhalt: new TextEncoder().encode(JSON.stringify({ error: String(e) })) });
      }
    });
    navigator.serviceWorker.startMessages();
    const melden = () => { const c = navigator.serviceWorker.controller; if (c) c.postMessage({ typ: 'programm' }); };
    melden();
    // erneut melden, wenn der Service Worker wechselt und sobald dieser Tab bedient wird (mehrere Demo-Tabs offen)
    navigator.serviceWorker.addEventListener('controllerchange', melden);
    for (const ereignis of ['focus', 'pointerdown', 'keydown']) window.addEventListener(ereignis, melden, true);

    fuellung.style.width = '100%';
    for (const s of window.DEMO_SKRIPTE || []) await skriptLaden(s);
    lade.remove();
    leiste();
  }

  start().catch((e) => fehler(e && e.message ? e.message : String(e)));
})();
