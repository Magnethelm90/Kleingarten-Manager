# Projektstand: Kleingarten-Manager

Stand: 22.12.2026 · Version 1.6.2 (Release `v1.6.2` veröffentlicht; Änderungen für 1.6.3 vorbereitet) · Branch `claude/github-improvements-pi59o5`

## Aktuelles Feature / Modul
- Zweite vollständige Prüfung: Oberfläche (`web/`), alle Go-Dateien, Online-Demo, Skripte, Workflows, Dokumentation und Anleitungstexte. Abgeschlossen (Commits ab `7d0431b`).

## Zuletzt erledigt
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
  - Neu: `jahr_vergleich_test.go`, `sicherung_fremd_test.go`, `zahlen_test.go`, `zweite_pruefung_test.go`.
  - Geändert: `abgleich.go`, `ablesebogen.go`, `ablesung_handy_seite.go`, `abschluss.go`, `aemter.go`, `aufgaben.go`, `aushang.go`, `auswertung.go`, `befragung.go`, `beitragskonto.go`, `datenschutz.go`, `demo.go`, `druck.go`, `ehrenamt.go`, `eichung.go`, `einsatz.go`, `email.go`, `erinnerung.go`, `freiervorschlag.go`, `gartenakte.go`, `gutschrift.go`, `gutschrift_test.go`, `importexport.go`, `inventar.go`, `jahresabrechnung.go`, `jahresbericht.go`, `jahresmeldung.go`, `kassenvorlagen.go`, `kontoauszug.go`, `kontolernen.go`, `lagekarte.go`, `lageplan.go`, `maengel.go`, `maengel_foto.go`, `maengel_liste.go`, `main.go`, `mitgliederliste.go`, `pachtvertrag.go`, `papierkorb.go`, `pdf.go`, `pdf_rand_test.go`, `pruefung.go`, `rechnungen.go`, `saisonliste.go`, `satzungsfristen.go`, `schwund.go`, `sepa.go`, `sepa_pdf.go`, `sitzung.go`, `spenden.go`, `statistik.go`, `store.go`, `suche.go`, `termine.go`, `vereinsakte.go`, `vereinsmappe.go`, `versammlung.go`, `verwaltung.go`, `vorauszahlung.go`, `wahl.go`, `warteliste_brief.go`, `wartungsplan.go`, `wechsel.go`, `xlsx.go`, `zaehlerzettel.go`.
- Zuletzt geprüft und grün: `gofmt`, `go vet` (auch wasm), 372 Tests, Race-Test, staticcheck, deadcode (nur `externalURLAllowed`), govulncheck, ESLint, Zufallstest Seeds 21–24, beide Browser-Skripte, Demo-Bau mit Browser-Test.

## Offene Bugs / Fehlgeschlagene Tests
- Keine Compiler-Fehler, keine fehlschlagenden Tests.
- HawkScan nicht gelaufen: `hawk` ist nicht installiert, kein Docker-Dienst, kein `HAWK_API_KEY`.
- Fragen an den Nutzer (bewusst nicht geändert):
  - Versammlungspaket nach dem Jahreswechsel: abgeschlossenes Vorjahr statt `Settings.Jahr`?
  - Mahnung bei Ratenplan: nur überfällige Raten statt des ganzen Rests?
  - Mahnung und Gutschrift an die aktuelle statt an die eingefrorene Anschrift?
  - Rechnung und E-Mail bei Lastschriftmandat für Rechnungen: »wird eingezogen« statt »bitte überweisen«?
- Unverändert:
  - `pdf_woerter_test.go` läuft nur mit `pdftotext`; einzelne Zeichen sind von der Überdeckungsprüfung ausgenommen.
  - Der Lageplan ist am Handy breiter als der Bildschirm (gewollt).
  - Nach gescheitertem Speichern kann eine neu geschriebene Datei als Waise liegen bleiben.
  - Der macOS-Bau läuft nur bei Pull Requests und Releases; er ließ sich hier nicht prüfen.
  - Tags und Releases kann die Sitzung nicht anlegen (403).

## Nächster Schritt
- Den Nutzer die vier Fragen entscheiden lassen.
- Auf Wunsch: Version 1.6.3 (`appVersion` in `api.go`) und Release; der `NEUERUNGEN`-Eintrag liegt bereit.
