# Projektstand: Kleingarten-Manager

Stand: 28.12.2026 · Version 1.6.4 (veröffentlicht als `v1.6.4`, Stand `main` ad24e91) · Branch `claude/github-improvements-pi59o5`

## Aktuelles Feature / Modul
- Fünf Nachbesserungen an Lastschrift, Mahnung und Ratenplan, Version 1.6.4. Abgeschlossen.
- Davor: vier vom Nutzer freigegebene Änderungen, Release 1.6.3.
- Davor: zweite vollständige Prüfung: Oberfläche (`web/`), alle Go-Dateien, Online-Demo, Skripte, Workflows, Dokumentation und Anleitungstexte. Abgeschlossen (Commits ab `7d0431b`).

## Zuletzt erledigt
- 1.6.4 (`einzug.go`, `sepa.go`, `rechnungen.go`, `ratenplan.go`, `email.go`, `web/zahlungen.js`, `web/verwaltung.js`; Tests in `einzug_test.go`, `sepa_test.go`, zwei Bedienfälle):
  - Lastschrift-Lauf: Rechnungen mit Bitte um Überweisung (Rücklastschrift, Mahnung, Mandat erst nach der Rechnung) nur nach Bestätigung (`ueberweisungErbetenLocked`, `auchUeberweisung`).
  - Hinweis, wenn der Lauf nach dem angekündigten Tag liegt (`Warnungen` in `laufVorschau`).
  - Mahnen trotz Lastschrift nur nach Nachfrage (`trotzLastschrift`).
  - E-Mail, Kalenderdatei und »Zahlungen« nennen den Betrag der nächsten Rate (`naechsteRate`).
  - Bankdatei: Buchstaben wie ı, ş, ł, é werden zum Grundbuchstaben statt zur Lücke (`sepaBuchstaben`).
- Nachprüfung von 1.6.4 (27.12.2026), fünf Fehler belegt und behoben, je mit Test:
  - Lauf erstellte mehr als gezeigt, wenn die Vorschau nach dem Setzen des Hakens nicht geladen wurde: Haken steht jetzt in der Vorschau (`AuchUeberweisung`), der Server prüft die bestätigte Summe (Bedienfall ergänzt).
  - Anderes Mandat oder Konto als auf der Rechnung angekündigt: Hinweis in der Vorschau.
  - Bankdatei: alle lateinischen Buchstaben, auch vietnamesische; Meldung bei nicht lateinischem Kontoinhaber.
  - Rechnungs-E-Mail nannte ein vergangenes Zahlungsziel: jetzt »umgehend«.
  - Beitragsübersicht (PDF) druckte das Rechnungsdatum in Rohform (»2026-12-27T12:42…«, alter Fehler, auch in 1.6.3): behoben. Beide Rundgänge (`pdfWortFehler`, `scripts/oberflaeche-pruefen.cjs`) suchen jetzt nach Rohdaten.
  - Nächste Rate auch in Excel-Liste und Beitragsübersicht (`ratenText`).
  - Tests: `nanDrin` (`nan_test.go`) sucht »NaN« auch in gepackten PDF- und Excel-Dateien; vier Tests hingen an festen Jahreszahlen oder am Monat Juli. Alle Tests liefen mit verstellter Uhr für jeden Monat 2027, Neujahr, 29.02.2028, 2030 und 2036.
- Entscheidungen des Nutzers umgesetzt (Tests in `einzug_test.go`, Bedienfall in `scripts/bedienung-pruefen.cjs`):
  - Versammlungspaket: Bericht über das Jahr vor der Versammlung (`berichtsjahrLocked` in `versammlungspaket.go`).
  - Mahnung bei Ratenplan: nur überfällige Raten (`faelligerBetrag` in `ratenplan.go`, `buildMahnung` in `pdf.go`), auch in Cockpit und Zahlungen.
  - Mahnung und Gutschrift an die aktuelle Anschrift (`mitAktuellerAnschriftLocked` in `einzug.go`).
  - Lastschrift: Rechnung, Gutschrift und E-Mail kündigen den Einzug an (`Einzug` in `einzug.go`, beim Ausstellen festgeschrieben); Lauf nicht vor dem angekündigten Tag; Cockpit »einziehen« statt »mahnen«.
- Neue Prüfhelfer:
  - `scripts/bedienung-pruefen.cjs`: bedient die Oberfläche im Browser (tippen, speichern, Doppelklick, gescheiterter Upload, Jahr- und Größenwechsel).
  - `zweite_pruefung_test.go`, `jahr_vergleich_test.go`, `sicherung_fremd_test.go`, `zahlen_test.go`: Regressionstests, gegen den alten Stand `eb4f247` gegengeprüft.
  - `pdf_rand_test.go`: zusätzlich 120 Zeichen Vereinsname, 20-stellige Gartennummer, Lageplan mit Bild, Objekten und Quellenvermerk.
- Behoben (Auswahl; vollständig unter NEUERUNGEN 1.6.3 in `web/start.js`):
  - Oberfläche: Zählerstände bei Gärten ohne Strom, Kassenbestand nach Buchungen, doppeltes Anlegen, große Anzeige, Tausenderpunkt, laufendes Jahr in Einstellungen und Pächterwechsel.
  - Geld: Guthaben und Teilzahlungen in Jahresabrechnung und Statistik, Neu-Ausstellen bezahlter Rechnungen, Lastschrift (Ratenplan, Monat, Rückgabe), Kontoauszug (gleiche Zahlungen, Soll/Haben), Vorauszahlung ab Übergabemonat, Haushalts-Ist.
  - Daten: Import (leere Zellen, Titelzeile, Warnungen), Abgleich, Papierkorb-Aufräumen beim Start, Einsatzstunden Ausgeschiedener, Beispieldaten nur in leere Bestände.
  - PDFs und Bilder: lange Vereinsnamen, Lageplan-Beschriftungen, durchsichtige PNG, gespiegelte Fotos.
  - Online-Demo: hartes Neuladen hing, Ladeanzeige stimmte bei gepackter Auslieferung nicht, zweiter Tab zeigte Daten des anderen (`demo/sw.js`, `demo/demo-start.js`).
  - Release: Mac-App verlangt jetzt macOS 12 (Mindestversion von Go 1.26); PDF-Prüfung wortgenau auch im Release-Lauf.
  - `.gitignore`: weitere Ordner mit Vereinsdaten. Anleitung, README, ENTWICKLUNG an echte Knopfnamen und Abläufe angepasst.
- Go-Dateien:
  - Neu: `einzug.go`, `einzug_test.go`, `jahr_vergleich_test.go`, `sicherung_fremd_test.go`, `zahlen_test.go`, `zweite_pruefung_test.go`.
  - Geändert: `abgleich.go`, `ablesebogen.go`, `ablesung_handy_seite.go`, `abschluss.go`, `aemter.go`, `aufgaben.go`, `aushang.go`, `auswertung.go`, `befragung.go`, `beitragskonto.go`, `datenschutz.go`, `demo.go`, `druck.go`, `ehrenamt.go`, `eichung.go`, `einsatz.go`, `email.go`, `erinnerung.go`, `freiervorschlag.go`, `gartenakte.go`, `gutschrift.go`, `gutschrift_test.go`, `importexport.go`, `inventar.go`, `jahresabrechnung.go`, `jahresbericht.go`, `jahresmeldung.go`, `kassenvorlagen.go`, `kontoauszug.go`, `kontolernen.go`, `lagekarte.go`, `lageplan.go`, `maengel.go`, `maengel_foto.go`, `maengel_liste.go`, `main.go`, `mitgliederliste.go`, `pachtvertrag.go`, `papierkorb.go`, `pdf.go`, `pdf_rand_test.go`, `pruefung.go`, `rechnungen.go`, `saisonliste.go`, `satzungsfristen.go`, `schwund.go`, `sepa.go`, `sepa_pdf.go`, `sitzung.go`, `spenden.go`, `statistik.go`, `store.go`, `suche.go`, `termine.go`, `vereinsakte.go`, `vereinsmappe.go`, `versammlung.go`, `verwaltung.go`, `vorauszahlung.go`, `wahl.go`, `warteliste_brief.go`, `wartungsplan.go`, `wechsel.go`, `xlsx.go`, `zaehlerzettel.go`.
- Zuletzt geprüft und grün: `gofmt`, `go vet` (auch wasm), 388 Tests, Race-Test, staticcheck, deadcode (nur `externalURLAllowed`), govulncheck, ESLint, Zufallstest Seeds 51–53, beide Browser-Skripte, Demo-Bau mit Browser-Test.

## Offene Bugs / Fehlgeschlagene Tests
- Keine Compiler-Fehler, keine fehlschlagenden Tests.
- HawkScan nicht gelaufen: `hawk` ist nicht installiert, kein Docker-Dienst, kein `HAWK_API_KEY`.
- Unverändert:
  - `pdf_woerter_test.go` läuft nur mit `pdftotext`; einzelne Zeichen sind von der Überdeckungsprüfung ausgenommen.
  - Der Lageplan ist am Handy breiter als der Bildschirm (gewollt).
  - Nach gescheitertem Speichern kann eine neu geschriebene Datei als Waise liegen bleiben.
  - Der macOS-Bau läuft nur bei Pull Requests und Releases. Findet GitHub keinen freien Mac-Rechner, bricht der Lauf nach 15 Minuten ohne einen Schritt ab (beim Release 1.6.4 viermal): `gh api -X POST repos/…/actions/runs/<id>/rerun-failed-jobs`.
  - Tags und Releases kann die Sitzung nicht anlegen (403).

## Nächster Schritt
- Kein offener Auftrag. Release `v1.6.4` ist geprüft (Prüfsummen, Version und Commit beider Dateien); auf echtem Windows oder Mac wurde er nicht gestartet.
- Offen bei GitHub: vier Dependabot-Vorschläge für neuere Actions (checkout, setup-go, upload-artifact, download-artifact); GitHub meldet Node 20 als veraltet.
