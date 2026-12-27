'use strict';
/* Kleingarten-Manager – Oberfläche, Teil: Übersicht (Aufgaben, Vereinsjahr, Besichtigungen) und Start. Gemeinsamer Gültigkeitsbereich mit den anderen Dateien (siehe index.html für die Reihenfolge). */

// ------------------------------------------------------------------ Übersicht: Was steht an?

async function loadAufgaben() {
  if (S.aufgabenLoading) return;
  S.aufgabenLoading = true;
  try {
    const alle = await api('GET', '/api/admin/aufgaben?alle=1');
    S.aufgaben = alle.filter((x) => !x.zurueckBis);
    S.aufgabenZurueck = alle.filter((x) => x.zurueckBis);
  } catch (e) { S.aufgaben = []; S.aufgabenZurueck = []; }
  S.aufgabenLoading = false;
  render();
}

// Ziel aus Cockpit oder Vereinsjahr öffnen: admin:<bereich>[:<unterseite>] oder tab:<reiter>[:eichung]
async function zielOeffnen(ziel) {
  const [art, wohin, unter] = ziel.split(':');
  if (art === 'admin') adminTabWaehlen(wohin); else S.tab = wohin;
  if (wohin === 'inventar') S.invSeite = unter || 'schluessel';
  if (wohin === 'verwaltung') S.verwSeite = unter || 'beschluesse';
  if (wohin === 'kassenbericht') S.kasseNurOhneBeleg = unter === 'ohnebeleg';
  if (wohin === 'kassenbericht' && unter === 'schwund') { S.kasseYear = S.state.currentYear; S.esOffen = S.esOffen || new Set(); S.esOffen.add('kb-schwund'); }
  if (wohin === 'maengel') S.maengelSeite = unter || 'maengel';
  if (wohin === 'einstellungen' && unter) { S.esOffen = S.esOffen || new Set(); S.esOffen.add('es-' + unter); }
  if (wohin === 'uebersicht') uebersichtAuffrischen();
  if (ohneJahresauswahl() && S.state.year !== S.state.currentYear) { S.year = S.state.currentYear; await reload(); } else render();
  window.scrollTo(0, 0);
  if (wohin === 'einstellungen' && unter) { const el = document.getElementById('es-' + unter); if (el) el.scrollIntoView({ block: 'start' }); }
  if (unter === 'eichung') eichungDialog();
  // Der Kassenbericht lädt erst: warten, bis die Karte da ist (höchstens fünf Sekunden)
  if (unter === 'schwund') {
    for (let n = 0; n < 50 && S.adminTab === 'kassenbericht'; n++) {
      const el = document.getElementById('kb-schwund');
      if (el && S.schwund && S.pruefung) { el.scrollIntoView({ block: 'start' }); break; }
      await new Promise((r) => { setTimeout(r, 100); });
    }
  }
}

// ------------------------------------------------------------------ Übersicht: Vereinsjahr

function vereinsjahrKarte(st, istAdmin) {
  if (!istAdmin || st.leer) return null;
  const jahr = S.vjJahr || new Date().getFullYear();
  if (!S.vj || S.vj.jahr !== jahr) {
    if (!S.vjLaedt) {
      S.vjLaedt = true;
      api('GET', `/api/admin/vereinsjahr?jahr=${jahr}`).then((d) => { S.vj = d; }).catch(() => { S.vj = { jahr, fehler: true }; })
        .finally(() => { S.vjLaedt = false; render(); });
    }
    return null;
  }
  const d = S.vj;
  if (d.fehler) return null;
  const heuteJahr = Number(d.heute.slice(0, 4)), heuteMonat = Number(d.heute.slice(5, 7));
  const vergangen = (m) => d.jahr < heuteJahr || (d.jahr === heuteJahr && m < heuteMonat);
  const sel = S.vjMonat || (d.jahr === heuteJahr ? heuteMonat : 1);
  const monat = d.monate[sel - 1];
  const alle = d.monate.flatMap((m) => m.punkte), fertig = alle.filter((p) => p.erledigt).length;
  const haken = async (p, an) => {
    try { S.vj = await api('PUT', '/api/admin/vereinsjahr', { jahr: d.jahr, key: p.key, erledigt: an }); render(); } catch (e) { handleErr(e); }
  };
  const jahrWechseln = (n) => { S.vjJahr = d.jahr + n; S.vjMonat = null; render(); };
  return h('div', { class: 'vereinsjahr' },
    h('div', { class: 'fs-kopf' },
      h('b', null, h('button', { class: 'linkbtn', 'aria-label': 'Vorjahr', onclick: () => jahrWechseln(-1) }, '‹'), ` ${d.jahr} `,
        h('button', { class: 'linkbtn', 'aria-label': 'Folgejahr', onclick: () => jahrWechseln(1) }, '›')),
      h('span', { class: 'hint' }, `${fertig} von ${alle.length} erledigt`)),
    h('div', { class: 'vj-monate', role: 'tablist' }, d.monate.map((m) => {
      const offen = m.punkte.filter((p) => !p.erledigt).length;
      const zustand = !m.punkte.length ? '' : offen === 0 ? ' fertig' : vergangen(m.monat) ? ' rueckstand' : '';
      return h('button', { class: 'vj-monat' + zustand + (m.monat === sel ? ' an' : '') + (d.jahr === heuteJahr && m.monat === heuteMonat ? ' jetzt' : ''),
        role: 'tab', 'aria-selected': m.monat === sel ? 'true' : 'false', title: `${MONATE[m.monat - 1]}: ${m.punkte.length ? (offen ? `${offen} offen` : 'alles erledigt') : 'nichts Besonderes'}`,
        onclick: () => { S.vjMonat = m.monat; render(); } }, h('span', null, MONATE[m.monat - 1].slice(0, 3)), h('i', null));
    })),
    h('div', { class: 'vj-inhalt' },
      h('h4', null, MONATE[sel - 1]),
      monat.punkte.length ? h('ul', { class: 'vj-liste' }, monat.punkte.map((p) => {
        const cb = h('input', { type: 'checkbox', checked: p.erledigt, disabled: p.erkannt, 'aria-label': `${p.titel} erledigt` });
        cb.addEventListener('change', () => haken(p, cb.checked));
        return h('li', { class: p.erledigt ? 'erledigt' : '' },
          h('label', { class: 'vj-haken', title: p.erkannt ? 'Vom Programm erkannt' : 'Von Hand abhaken' }, cb),
          h('div', { class: 'vj-text' }, h('b', null, p.titel), p.erkannt ? h('span', { class: 'badge ok', style: 'margin-left:6px' }, 'erledigt') : null, h('div', { class: 'hint' }, p.text)),
          h('button', { class: 'btn small', onclick: () => zielOeffnen(p.ziel) }, p.knopf + ' →'));
      })) : h('p', { class: 'hint' }, 'In diesem Monat steht nichts Besonderes an.'),
      h('div', { class: 'toolbar' }, h('button', { class: 'btn small', title: 'Neuen Termin in diesem Monat eintragen', onclick: async () => {
        const mm = String(sel).padStart(2, '0'), tag = d.jahr === heuteJahr && sel === heuteMonat ? d.heute : `${d.jahr}-${mm}-01`;
        if (await terminDialog({ datum: tag })) { S.vj = null; await reload(); }
      } }, `+ Termin im ${MONATE[sel - 1]}`)),
      monat.termine.length ? h('div', { class: 'vj-termine' }, h('span', { class: 'hint' }, 'Termine: '),
        monat.termine.map((t, i) => [i ? ' · ' : '', h('span', null, `${deDate(t.datum).slice(0, 6)} ${t.titel}`)])) : null));
}

const AUFGABE_ICON = { err: 'warnung', warn: 'uhr', info: 'bericht' };

// Eine Karte, zwei Sichten: was jetzt ansteht (Fristen, Zahlungen, Warnungen) und der Fahrplan durchs Vereinsjahr.
function anstehendKarte(st, istAdmin) {
  if (!istAdmin || st.leer) return null;
  const jahr = S.ueberSeite === 'jahr';
  const inhalt = jahr ? vereinsjahrKarte(st, istAdmin) : cockpitKarte(st, istAdmin);
  const n = S.aufgaben ? S.aufgaben.length : 0;
  return h('div', { class: 'card anstehend' },
    h('div', { class: 'subtabs' },
      h('button', { class: jahr ? '' : 'active', onclick: () => { S.ueberSeite = 'jetzt'; render(); } }, 'Was steht an?', n ? h('span', { class: 'zahl' }, String(n)) : null),
      h('button', { class: jahr ? 'active' : '', onclick: () => { S.ueberSeite = 'jahr'; render(); } }, 'Vereinsjahr')),
    inhalt || h('p', { class: 'hint', style: 'margin:0' }, 'Wird geladen …'));
}

const COCKPIT_BEREICHE = [['geld', 'Geld und Rechnungen'], ['anlage', 'Anlage und Gärten'], ['verein', 'Verein und Termine']];
function cockpitBereich(ziel) {
  const w = (ziel || '').split(':')[1] || '';
  if (['zahlungen', 'rechnungen', 'vorauszahlung', 'lastschrift', 'kassenbericht', 'haushalt', 'spenden', 'eingabe', 'berichte', 'kasse'].includes(w)) return 'geld';
  if (['inventar', 'maengel', 'bauten', 'lageplan', 'paechter', 'warteliste', 'kuendigungen', 'jubilaeen'].includes(w)) return 'anlage';
  return 'verein';
}

function cockpitKarte(st, istAdmin) {
  if (!istAdmin || st.leer) return null;
  if (S.aufgaben == null) { if (!S.aufgabenLoading) loadAufgaben(); return null; }
  const geh = zielOeffnen;
  if (!S.aufgaben.length) {
    return h('div', { class: 'cockpit-leer' }, h('span', { class: 'cockpit-ico ok' }, icon('fertig', 20)),
      h('div', null, h('b', null, 'Gerade steht nichts an'), h('div', { class: 'hint' }, 'Termine, Fristen, Zahlungen und Spenden sind im grünen Bereich.'),
        (S.aufgabenZurueck || []).length ? h('div', { class: 'hint' }, `${anz(S.aufgabenZurueck.length, 'Hinweis ist', 'Hinweise sind')} zurückgestellt.`) : null));
  }
  const l = S.aufgaben;
  const zurueck = async (a, tage) => {
    try { await api('POST', '/api/admin/aufgaben/zurueckstellen', { schluessel: a.schluessel, tage }); S.aufgaben = null; render(); } catch (e) { handleErr(e); }
  };
  const zeile = (a) => {
    const wahl = h('select', { class: 'zurueck-wahl', 'aria-label': `Hinweis zurückstellen: ${a.titel}`, title: 'Diesen Hinweis für einige Tage ausblenden',
      onchange: (e) => { const t = Number(e.target.value); if (t) zurueck(a, t); } },
    h('option', { value: '' }, 'Später …'), h('option', { value: '7' }, '7 Tage'), h('option', { value: '30' }, '30 Tage'));
    return h('li', { class: 'cockpit-' + a.stufe },
      h('span', { class: 'cockpit-ico ' + a.stufe }, icon(AUFGABE_ICON[a.stufe] || 'fertig', 18)),
      h('div', { class: 'cockpit-text' }, h('b', null, a.titel), a.text ? h('div', { class: 'hint' }, a.text) : null),
      wahl,
      h('button', { class: 'btn small', onclick: () => geh(a.ziel) }, a.knopf + ' →'));
  };
  // Die fünf wichtigsten Hinweise stehen offen da (dringend zuerst), alles Weitere ist eingeklappt und nach Bereich sortiert.
  const rang = { err: 0, warn: 1, info: 2 };
  const sortiert = [...l].sort((x, y) => rang[x.stufe] - rang[y.stufe]);
  const oben = sortiert.slice(0, 5), rest = sortiert.slice(5);
  const teile = [h('ul', { class: 'cockpit-liste' }, oben.map(zeile))];
  if (rest.length) {
    const bereiche = COCKPIT_BEREICHE.map((b) => [b, rest.filter((a) => cockpitBereich(a.ziel) === b[0])]).filter(([, g]) => g.length);
    const mehr = h('details', { class: 'cockpit-bereich', open: !!S.cockpitMehr },
      h('summary', null, h('b', null, anz(rest.length, 'weiterer Hinweis', 'weitere Hinweise'))),
      bereiche.map(([b, g]) => [bereiche.length > 1 ? h('div', { class: 'cockpit-gruppe' }, b[1]) : null, h('ul', { class: 'cockpit-liste' }, g.map(zeile))]));
    mehr.addEventListener('toggle', () => { S.cockpitMehr = mehr.open; });
    teile.push(mehr);
  }
  const zb = S.aufgabenZurueck || [];
  const zbBox = zb.length ? h('details', { class: 'cockpit-zurueck' },
    h('summary', null, `${zb.length} zurückgestellt`),
    h('ul', { class: 'cockpit-liste' }, zb.map((a) => h('li', { class: 'cockpit-' + a.stufe },
      h('div', { class: 'cockpit-text' }, h('b', null, a.titel), h('div', { class: 'hint' }, `Ausgeblendet bis ${isoDatum(a.zurueckBis).toLocaleDateString('de-DE')}`)),
      h('button', { class: 'btn small', onclick: () => zurueck(a, 0) }, 'Wieder anzeigen'))))) : null;
  return h('div', null, ...teile,
    zbBox,
    h('p', { class: 'hint', style: 'margin:8px 0 0' }, h('a', { href: '/api/admin/fristen.ics', download: 'Vereinsfristen.ics', title: 'Mängelfristen, Kündigungstermine und Zahlungsfristen als Kalenderdatei mit Erinnerung am Vortag' }, 'Fristen als Kalenderdatei')));
}

// ------------------------------------------------------------------ Übersicht: Besichtigungen

async function loadDashWarteliste() {
  if (S.dashWartelisteLoading) return;
  S.dashWartelisteLoading = true;
  try { S.dashWarteliste = await api('GET', '/api/admin/warteliste'); } catch (e) { S.dashWarteliste = []; }
  S.dashWartelisteLoading = false;
  render();
}

function besichtigungenKarte(st, istAdmin) {
  if (!istAdmin || !st.wartelisteAnzahl || !modulAn('warteliste')) return null;
  if (S.dashWarteliste == null) { if (!S.dashWartelisteLoading) loadDashWarteliste(); return null; }
  const heute = todayIso();
  const l = S.dashWarteliste.filter((b) => b.besichtigungAm && b.besichtigungAm >= heute && !b.besichtigungErgebnis)
    .sort((a, b) => (a.besichtigungAm + (a.besichtigungUm || '')).localeCompare(b.besichtigungAm + (b.besichtigungUm || ''))).slice(0, 4);
  if (!l.length) return null;
  return h('div', { class: 'card naechste-termine' },
    h('div', { class: 'fs-kopf' }, h('b', null, 'Besichtigungen'),
      h('button', { class: 'btn small', onclick: () => { adminTabWaehlen('warteliste'); render(); } }, 'Zur Warteliste →')),
    h('ul', { class: 'termin-liste' }, l.map((b) => {
      const d = isoDatum(b.besichtigungAm);
      return h('li', { class: 'termin' },
        h('div', { class: 'termin-tag' }, h('b', null, String(d.getDate())), h('span', null, `${WOCHENTAGE[d.getDay()]} · ${MONATE[d.getMonth()].slice(0, 3)}`)),
        h('div', { class: 'termin-text' }, h('b', null, b.name),
          h('div', { class: 'hint' }, [b.besichtigungUm ? b.besichtigungUm + ' Uhr' : '', b.besichtigungGarten ? 'Garten ' + b.besichtigungGarten : '', b.telefon].filter(Boolean).join(' · '))),
        h('span', { class: 'chip termin-art' }, 'Besichtigung'));
    })));
}

// ------------------------------------------------------------------ Start

// Letzte Seite merken: nach dem Neustart des Programms öffnet sich die zuletzt besuchte Seite (nur im Browserspeicher dieses Rechners).
function seiteMerken(st) {
  if (st.gesperrt || st.leer || (st.hasPassword && !st.loggedIn)) return;
  try { localStorage.setItem('km-seite', JSON.stringify({ tab: S.tab, admin: S.tab === 'admin' ? S.adminTab : null })); } catch (e) { /* ohne Speicher einfach nicht merken */ }
}
function seiteWiederherstellen() {
  const st = S.state;
  if (st.gesperrt || st.leer || (st.hasPassword && !st.loggedIn)) return;
  let z; try { z = JSON.parse(localStorage.getItem('km-seite') || 'null'); } catch (e) { z = null; }
  if (!z || typeof z !== 'object') return;
  const eintrag = NAV.flatMap((g) => g.items).flatMap((x) => x.reiter || [x]).find((y) => (z.admin ? y.admin === z.admin : y.tab && y.tab === z.tab));
  if (!eintrag || !navSichtbar(eintrag, st) || z.tab === 'uebersicht') return;
  if (eintrag.admin) adminTabWaehlen(eintrag.admin); else S.tab = eintrag.tab;
}

// »Was hat sich geändert?«: einmal nach einem Update. Die letzte gesehene Version merkt sich der Browser.
const NEUERUNGEN = [
  { version: '1.6.4', punkte: [
    'Lastschrift: Rechnungen, für die um Überweisung gebeten wurde (nach einer Rücklastschrift, nach einer Mahnung oder weil es das Mandat beim Ausstellen noch nicht gab), stehen in der Vorschau getrennt. Eingezogen werden sie nur, wenn du es bestätigst – so kommt das Geld nicht doppelt.',
    'Lastschrift: Liegt der gewählte Tag nach dem auf der Rechnung angekündigten oder hat der Pächter inzwischen ein anderes Konto, weist das Programm darauf hin, damit du vorher Bescheid geben kannst.',
    'Mahnung: Zahlt jemand per Lastschrift, fragt das Programm vor dem Mahnen nach.',
    'Lastschrift: Namen mit Sonderzeichen wie »Yılmaz«, »Nguyễn« oder »René« stehen lesbar in der Bankdatei. Ein schon erfasstes Mandat mit Lücke im Namen berichtigst du unter »Bearbeiten«.',
    'Ratenzahlung: E-Mail, Kalenderdatei, Excel-Liste, Beitragsübersicht und die Seite »Zahlungen« nennen den Betrag der nächsten Rate, nicht nur den ganzen Rest.',
    'Rechnungs-E-Mail: Ist das Zahlungsziel schon vorbei, steht dort »umgehend« statt eines vergangenen Datums.',
    'Beitragsübersicht (PDF): Das Rechnungsdatum steht jetzt lesbar da, vorher war es abgeschnitten.',
  ] },
  { version: '1.6.3', punkte: [
    'Lastschrift: Wer ein Mandat für die Jahresrechnung hat, liest auf Rechnung, Gutschrift und in der E-Mail, wann der Betrag eingezogen wird – statt der Bitte um Überweisung. Vor dem angekündigten Tag zieht das Programm nicht ein. Statt zu mahnen erinnert die Übersicht an den Einzug.',
    'Mahnung bei Ratenzahlung: Gefordert werden nur die überfälligen Raten, die späteren bleiben zu ihren Terminen fällig. Ist noch keine Rate überfällig, wird nicht gemahnt.',
    'Mahnung und Gutschrift gehen an die Anschrift, die jetzt beim Pächter eingetragen ist. Die Rechnung selbst bleibt, wie sie ausgestellt wurde.',
    'Versammlungspaket: Nach dem Jahreswechsel enthält es den Jahresbericht und den Prüfbericht des abgeschlossenen Vorjahres.',
    'Fristen in Jahren (Amtszeit nach einer Wahl, Gültigkeit des Bescheids zur Gemeinnützigkeit) enden vom 29.02. aus am 28.02. statt am 01.03.',
    'Zuwendungsbestätigungen sind am letzten Gültigkeitstag des Bescheids den ganzen Tag möglich, nicht nur bis Mitternacht des Vortags.',
    'Unsinnig große Beträge (Kontostand in der Kassenprüfung, Zeilen im Kontoauszug) führen nicht mehr zu einem internen Fehler.',
    'Die Tabelle »Frühere Amtsinhaber« lässt sich am Handy seitlich schieben und macht die Seite nicht mehr zu breit.',
    'PDFs: Lange Texte (Beschlüsse, Rundschreiben, Protokolle, Befragungen, Haushaltsplan, Übergabeprotokoll, Mängelschreiben, Briefe) gehen auf der nächsten Seite weiter statt über den Rand; lange Grußformeln, Namen und Anschriften passen in ihre Zeile.',
    'Stimmzettel mit vielen Kandidaten: Die Kästchen liegen nicht mehr übereinander. Die Fußzeile steht auch im Querformat auf der Seite.',
    'Preise je m³ oder kWh erscheinen auf Rechnung, Pachtvertrag und Vereinsakte mit bis zu vier Nachkommastellen, wie eingegeben.',
    'SEPA: Neujahr, Karfreitag, Ostermontag, 1. Mai und Weihnachten gelten nicht als Bankarbeitstag. Die IBAN eines schon genutzten Mandats lässt sich nicht mehr ändern (dafür ein neues Mandat anlegen).',
    'Kündigungen über den Jahreswechsel werden richtig als fristgerecht erkannt.',
    'Nach einer Teilzahlung nennen Gutschrift-Schreiben und Rechnungs-E-Mail den noch offenen Rest; mit Ratenplan nennt die E-Mail die nächste Rate. Der Fristenkalender zeigt Mahnungen nur, wenn noch etwas offen ist.',
    'Wiederherstellen einer Sicherung behält die jetzigen Passwörter.',
    'Abgleich zwischen zwei Rechnern: Einsatzstunden werden geprüft und gebucht, Prüfhaken zurückgesetzt.',
    'Handy-Ablesung: Gärten ohne Stromanschluss zeigen kein Stromfeld.',
    'Ein Termin aus dem Papierkorb bringt seine eingetragenen Stunden mit; Beispieldaten überschreiben keine eigenen Einstellungen mehr.',
    'Pflegeplan: Namen mit Umlauten werden nicht mehr abgelehnt. Jahresmeldung: Der Verbandsbeitrag zählt Schlussrechnungen nach einem Pächterwechsel nicht mehr mit.',
    'Der Wartungs-Check hält das Programm nicht mehr an, während er den Datenordner und den USB-Stick prüft.',
    'Belege und Dokumente werden erst gelöscht, wenn das Speichern geklappt hat; das Änderungsprotokoll der Barkasse nennt Beträge vorher und nachher.',
    'Zählerstände: Bei Gärten ohne Strom wird die Eingabe jetzt gespeichert.',
    'Übersicht, Kassenbericht und Kassenprüfung zeigen nach jeder Buchung sofort den neuen Kassenbestand.',
    'Große Anzeige (A+): Menü, Dialoge und »Mehr« bleiben im Fenster, und Gärten lassen sich auf dem Lageplan genau verschieben. Mit »Gut lesbar« verdeckt die zweite Tabellenkopfzeile die erste nicht mehr.',
    'Ein Doppelklick auf »Speichern« legt nichts mehr doppelt an – auch nicht, wenn beim ersten Versuch nur der Beleg oder das Foto gescheitert ist.',
    'Zahlungen: Kommt nach einer Teilzahlung noch Geld, fragt das Programm, ob der Betrag dazukommt oder die neue Summe ist.',
    'Zahlen mit Tausenderpunkt wie »1.234« gelten überall als eintausendzweihundertvierunddreißig, auch beim Import und in der Handy-Ablesung.',
    'Die Suche über alle Rechnungen nimmt wieder mehr als einen Buchstaben an.',
    'Einstellungen, Übersicht und Pächterwechsel arbeiten immer mit dem laufenden Jahr. Eingetippte Preise bleiben stehen, wenn du daneben einen Bereich ein- oder ausschaltest.',
    'Wahl mit nur einem Namen: Die leere zweite Zeile stört nicht mehr, das Feld für Nein-Stimmen erscheint von selbst.',
    'Gartenbegehung: »Zurück« und »Beenden« speichern den angezeigten Garten mit.',
    'Gedruckte Tabellen zeigen gesetzte Haken, z. B. »Geprüft«.',
    'Jahresabrechnung, Kassenbericht und Statistik: Ein Guthaben des Pächters zählt nicht mehr als Forderung, und Teilzahlungen stehen unter »bezahlt«.',
    'Eine schon bezahlte Rechnung lässt sich nicht mehr durch ein Guthaben ersetzen – dafür gibt es die Gutschrift. Die E-Mail zu einer bezahlten Rechnung fordert nicht noch einmal zur Überweisung auf.',
    'Lastschrift: Rechnungen mit Ratenplan werden nicht mehr auf einmal eingezogen. Fällt der Einzugstag am Monatsende auf ein Wochenende, zählt der Einzug trotzdem für den richtigen Monat. Eine Rücklastschrift landet auf der gültigen Rechnung.',
    'Kontoauszug: Zwei gleiche Zahlungen am selben Tag werden beide übernommen; Dateien mit »S« und »H« statt Vorzeichen werden richtig gelesen.',
    'Vorauszahlungen zählen nach einem Pächterwechsel erst ab dem Monat der Übergabe. Ein Tippfehler im Jahr der Übergabe wird gemeldet.',
    'Der Anfangsbestand der Kasse darf im Minus sein. Der Haushaltsplan zeigt auch die sonstigen Einnahmen aus den Rechnungen.',
    'Verträge: Beendete zählen nicht mehr zu den Jahreskosten, und die Vereinsakte nennt das nächste statt des ersten Vertragsendes.',
    'Arbeitseinsatz: Stunden ausgeschiedener Pächter bleiben erhalten, wenn du die Liste noch einmal speicherst.',
    'Einlesen aus Excel oder CSV: Leere Zellen verschieben keine Spalten mehr, unlesbare Beträge werden gemeldet, und eine Titelzeile über der Tabelle stört nicht.',
    'Wird eine Sitzung verlegt, ziehen Protokoll und Beschlüsse mit um. Eigene Texte im Beschlussbuch bleiben beim Speichern des Protokolls stehen.',
    'PDFs: Lange Vereinsnamen, Gartennummern und Zählernummern passen in Titel, Fußzeilen und Tabellen; Beschriftungen auf dem Lageplan bleiben auf dem Blatt.',
    'Bilder mit durchsichtigen Stellen bekommen einen weißen statt schwarzen Hintergrund; gespiegelte Handyfotos stehen richtig herum.',
    'Beispieldaten lassen sich nur laden, wenn wirklich noch nichts eingetragen ist. Beim Entfernen bleibt »Alles nur mit Anmeldung« eingeschaltet.',
    'Der Papierkorb leert sich nach 30 Tagen auch dann, wenn ihn niemand öffnet.',
    'Die Anleitung nennt die Knöpfe so, wie sie im Programm heißen. Online-Demo: Hartes Neuladen und mehrere offene Tabs klappen.',
  ] },
  { version: '1.6.2', punkte: [
    'Sicherheit: gebaut mit Go 1.26.12, das fünf bekannte Lücken beim Datenaustausch und beim Hochladen von Dateien schließt.',
    'Ausgaben und Barkasse schlagen ein Datum im gewählten Jahr vor; liegt das Datum einer Ausgabe in einem anderen Jahr, fragt das Programm nach.',
    'Das Kassenbuch der Barkasse nimmt nur Buchungen seines eigenen Jahres an.',
    'Der Abgleich zwischen zwei Rechnern prüft Termine, Beschlüsse, Mängel und Spenden wie bei der Eingabe von Hand und übernimmt keine Mängel gelöschter Personen.',
    'Korrigiert: Wiederherstellen eines Beschlusses ohne Datum, Kalenderexport mit unlesbaren Terminen und eine sehr kleine ortsübliche Pacht führen nicht mehr zu Fehlern.',
    'Zahlen in den Berichts-PDFs mit Tausenderpunkt und nie als »-0«.',
    'Lässt sich eine Änderung nicht speichern (z. B. USB-Stick abgezogen oder die Daten wurden auf einem anderen Rechner geöffnet), zeigt das Programm wieder den gespeicherten Stand statt einer Änderung, die beim nächsten Start fehlen würde.',
    'Korrigiert: Wird eine Gutschrift zurückgenommen, entfällt ein Ratenplan, der nicht mehr zum Betrag passt.',
    'Mit Ratenplan zeigen Kalenderdatei, Excel-Liste »Zahlungen« und Beitragsübersicht die nächste fällige Rate.',
  ] },
  { version: '1.6.1', punkte: [
    'Zahlungen und Ausgaben stehen jetzt im Änderungsprotokoll: wer wann welchen Betrag eingetragen, geändert oder entfernt hat.',
    'Gelöschte Ausgaben kommen samt Belegen in den Papierkorb und lassen sich 30 Tage lang zurückholen.',
    'Ändert sich nach der Kassenprüfung Betrag, Datum oder Beschreibung einer Ausgabe oder wird ein Beleg entfernt, verschwindet der Prüfhaken.',
    'Eine ersetzte Rechnung nimmt keine neue Zahlung mehr an – die gehört zur aktuellen Rechnung.',
    'Korrigiert: Wird eine bezahlte Rechnung mit höherem Betrag neu ausgestellt, bleibt der Unterschied jetzt offen (bisher galt sie als voll bezahlt).',
    'Korrigiert: Gutschriften werden überall abgezogen – beim Zurücknehmen einer Gutschrift, beim Kontoauszug, bei der Lastschrift, in der Beitragsübersicht, in der Excel-Liste »Zahlungen« und in der Rechnungs-E-Mail.',
    'Das Änderungsprotokoll behält jetzt die letzten 5000 Einträge, außerdem Anfangsbestand, Versorgerwerte und das Ausstellen von Rechnungen.',
    'Falsche Passwörter beim Kassenprüfer-Zugang sperren den Admin nicht mehr aus; Anmelden und Passwort ändern halten das Programm nicht mehr an.',
    'Oben links gibt es einen Zurück-Knopf zur vorherigen Seite; ein Klick auf den Vereinsnamen führt zur Übersicht.',
    'Wurde die Einrichtung einmal gespeichert, verschwindet der Knopf »Programm einrichten« von der Übersicht (in den Einstellungen bleibt der Assistent).',
  ] },
  { version: '1.6', punkte: [
    'Ratenplan, Gutschrift und Zahlung stehen in einem gemeinsamen Dialog.',
    'Mahn-Vorschlag auf der Seite »Zahlungen«: zeigt, wer jetzt eine Erinnerung oder Mahnung bekommen sollte.',
    'Pflegeplan für Gemeinschaftsflächen unter »Anlage«: Hecke, Wege, Spielplatz – mit Erinnerung im Cockpit.',
    'Haushaltsplan: Posten ab 90 % werden gelb, das Cockpit meldet sie.',
    'Geburtstage (nur mit Einverständnis) in der Pächter-Mappe, Erinnerung im Cockpit.',
    'Auf der Seite »Zählerstände« steht jetzt der Wasser-Vergleich mit dem Hauptzähler.',
    'Die Wiederherstellungs-Probe läuft alle 30 Tage von selbst.',
    'Suche findet auch Wörter mit einem Tippfehler (Meyer = Meier).',
    'Über längeren Tabellen steht »Tabelle drucken«.',
    'Bei vielen Hinweisen ist das Cockpit nach Geld, Anlage und Verein sortiert.',
    'In den Einstellungen kannst du die »Letzten Änderungen« ansehen und zurücknehmen.',
    'Nach einem Update prüft sich das Programm selbst (Ergebnis siehst du hier).',
    'Eigene Brieftexte in den Einstellungen – mit »Probebrief ansehen«.',
    'Zählerstand-Zettel zum Einwerfen: drei Zettel je Seite mit Vorjahresstand.',
    'Mehrere Pächter auf einmal ändern: Haken setzen, dann »Auswahl ändern« (Versandart, Umlage).',
    'Fristen aus der Satzung in den Einstellungen: Das Cockpit sagt, bis wann die Einladung zur Versammlung raus muss.',
    'Stehen noch Musterwerte in den Vereinsangaben, fragt das Programm vor dem Ausstellen der Rechnungen nach.',
    'Garten ohne Strom: Haken beim Pächter (unter »Weitere Angaben«) – dann steht kein Strom auf der Rechnung.',
    'Einstellungen aufgeräumt: Preise oben, alles Seltene unter »Weitere Einstellungen« zum Aufklappen.',
    'Pächter-Menü »Mehr«: ein Eintrag »Garten abgeben …« statt drei – mit Kündigung oder sofort.',
    'Übersicht: Jahres-Fahrplan ganz oben mit neuem Schritt »Verschicken«.',
    'Cockpit zeigt die fünf wichtigsten Hinweise, der Rest ist eingeklappt.',
    'Kontoauszug einlesen geht jetzt auch direkt bei Spenden und Vorauszahlungen.',
    'Berichte: »Jahreszahlen« bündelt Jahresbericht, Jahresmeldung, Statistik und Kostenvergleich.',
    'Druck-Knöpfe einheitlich: »Drucken« und – wo sinnvoll – »Als PDF speichern«.',
    'Zählerstände: »Abgelesen am« – das Programm trägt den Tag selbst ein, du kannst ihn ändern.',
    'Übersicht aufgeräumt: Was doppelt da stand, ist weg. Der Fahrplan zeigt, was als Nächstes dran ist.',
    'Zahlungen: Gibt es noch keine Rechnung, siehst du nur den Hinweis – ohne leere Zahlen und Knöpfe.',
    'Kasse: Versorger-Vergleich, Schwund und Jahresverlauf sind eingeklappt – die Seite ist kürzer.',
    'Ruhigeres Bild: kürzerer Beispieldaten-Hinweis, Links in Vereinsfarbe, »Tabelle drucken« nur bei längeren Tabellen.',
    'Zählerstände: Der Wasser-Vergleich ist erst rot, wenn alle Stände da sind – vorher gelb.'] }];
function neuerungenPruefen() {
  const st = S.state;
  if (st.gesperrt || (st.hasPassword && !st.loggedIn)) return;
  let alt = null;
  try { alt = localStorage.getItem('km-version'); localStorage.setItem('km-version', st.version); } catch (e) { return; }
  if (alt == null || alt === st.version || document.querySelector('dialog[open]')) return;
  const neu = NEUERUNGEN.find((n) => n.version === st.version);
  if (!neu) return;
  modal(`Neu in Version ${st.version}`, h('div', null,
    h('p', { class: 'hint' }, 'Das Programm wurde aktualisiert. Das ist neu:'),
    h('ul', null, neu.punkte.map((t) => h('li', null, t))),
    st.selbsttest ? h('div', { class: 'banner ' + (st.selbsttest.ok ? 'info' : 'err'), style: 'margin-top:10px' },
      h('b', null, st.selbsttest.ok ? 'Selbsttest: alles in Ordnung. ' : 'Selbsttest: Es gibt Hinweise. '),
      st.selbsttest.zeilen.filter((z) => z.stufe !== 'ok').map((z) => h('div', null, `${z.titel}: ${z.text}`))) : null),
  [{ label: 'Verstanden', cls: 'primary', value: true }]);
}

(async function start() {
  document.body.append(h('div', { id: 'toasts', role: 'status', 'aria-live': 'polite' }));
  try { await load(); seiteWiederherstellen(); render(); neuerungenPruefen(); } catch (e) {
    document.getElementById('app').replaceChildren(h('div', { class: 'center card' }, h('h2', null, 'Verbindung fehlgeschlagen'), h('p', null, e.message)));
  }
})();
