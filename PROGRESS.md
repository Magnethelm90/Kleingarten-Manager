# Projektstand: Kleingarten-Manager

Stand: 12.12.2026 · Version 1.6.2 (Release `v1.6.2` veröffentlicht) · Branch `claude/github-improvements-pi59o5`

## Aktuelles Feature / Modul
- Online-Demo im Browser (GitHub Pages): fertig auf dem Branch, lokal getestet; Veröffentlichung braucht PR nach `main` und Pages-Quelle »GitHub Actions«.

## Zuletzt erledigt
- Online-Demo: das echte Programm als WebAssembly mit Beispieldaten im Browser (`start_wasm.go`, `start_desktop.go`, `demo/demo-fs.js`, `demo/sw.js`, `demo/demo-start.js`, `scripts/demo-bauen.sh`, `.github/workflows/pages.yml`, CI baut die Demo mit). `main.go`: `main()` → `desktopMain()`; `api.go`: `programmBeenden`. Projektseite und README verlinken die Demo.
  - Getestet unter `/Kleingarten-Manager/demo/` mit Chromium: 50 Seiten bei 1366 px und 390 px ohne Auffälligkeit, Rechnungen ausstellen, PDF-Vorschau über den Service Worker, Excel-Download, Zahlung buchen, Neuladen setzt zurück, »Beenden« ausgeblendet. Firefox und Safari nicht getestet (nur Chromium vorhanden).
- Release `v1.6.2` veröffentlicht (PR #17, Go 1.26.12 wegen fünf Sicherheitslücken), `.exe` und Mac-Zip angehängt.
- Fehlersuche im gesamten Code (12.12.2026), gefundene und behobene Fehler:
  - Absturz beim Wiederherstellen eines Beschlusses ohne Datum (`beschlussNummerLocked`, `verwaltung.go`), gefunden vom Zufallstest (Seed 108).
  - Abgleich übernahm Termine, Beschlüsse, Mängel und Spenden ungeprüft (Quelle des Absturzes), Mängel auch zu gelöschten Personen. Jetzt `cleanXxx` wie bei der Eingabe; `cleanBeschluss` neu (`abgleich.go`, `verwaltung.go`).
  - Kalenderexport und Einsatzstunden mit kaputten Terminen aus älteren Daten abgesichert (`termine.go`, `einsatz.go`).
  - Barkasse nahm Buchungen aus anderen Jahren an; Ausgaben- und Barkassen-Dialog schlugen immer das heutige Datum vor, auch für ein früheres Jahr. Jetzt `datumImJahr`, Rückfrage bei Ausgaben, Prüfung im Server (`barkasse.go`, `web/zahlungen.js`, `web/admin.js`).
  - Pachtobergrenze: Division durch 0 bei winziger ortsüblicher Pacht, die Seite blieb leer (`pachtgrenze.go`). `writeJSON` meldet nicht darstellbare Antworten jetzt als Fehler (`api.go`).
  - Kündigungsregel nahm den 29.02. als jährlichen Stichtag an (`kuendigung.go`).
  - Zahlen in Berichts-PDFs zeigten »-0« und keinen Tausenderpunkt (`berichte_pdf.go`, `ehrenamt.go`).
- Zweite Runde (12.12.2026):
  - Scheitert das Speichern, blieb die Änderung im Speicher sichtbar (z. B. Pächter umbenannt, obwohl nichts in der Datei stand). Jetzt kehrt `saveLocked` zum zuletzt gespeicherten Stand zurück (`store.go`).
  - Rücknahme einer Gutschrift ließ einen nicht mehr passenden Ratenplan stehen (`gutschrift.go`); Hinweis in der Oberfläche (`web/zahlungen.js`).
  - Kalenderdatei, Excel »Zahlungen« und Beitragsübersicht zeigten trotz Ratenplan das allgemeine Zahlungsziel (`rechnungen.go`, `beitragskonto.go`).
  - Ablauftest über einen Jahreswechsel: alle Leserouten für altes und neues Jahr und leeren Bestand; Browser: 100 Seitenaufrufe (beide Jahre, beide Breiten) ohne Befund.
- Ohne Befund: nilness, errcheck, gosec (nur gewollte Cookie- und Pfad-Hinweise), alle Divisionen, Sperren beim Datenzugriff, Server-Felder bei Änderungen, Pächter-Import, SEPA-Datei, Datenschutz-Löschung, Zahlenfelder im Frontend.
- Go-Dateien: neu `fehlersuche_test.go`; geändert `abgleich.go`, `api.go`, `barkasse.go`, `beitragskonto.go`, `berichte_pdf.go`, `ehrenamt.go`, `einsatz.go`, `gutschrift.go`, `kuendigung.go`, `pachtgrenze.go`, `rechnungen.go`, `store.go`, `termine.go`, `verwaltung.go`.
- Geprüft: `go vet`, `staticcheck`, `go test ./...`, `go test -race ./...`, Zufallstest mit 13 Seeds (je 120 Durchläufe), ESLint; Browser: Ausgaben- und Barkassen-Dialog bei 1366 px und 390 px.
- Davor: v1.6.1 veröffentlicht (PR #16, Squash `b9a9cc1`): Prüfspur der Kasse, Korrekturen bei Gutschriften und Zahlungen, Sicherheitsdurchsicht. Einzelheiten im `git log` und in `FEATURES.md`.

## Offene Bugs / Fehlgeschlagene Tests
- Keine Compiler-Fehler, keine fehlschlagenden Tests.
- Bewusst belassen: Einige GET-Downloads (Handy-Datei, Versammlungspaket, Spendenpaket, Auskunft) schreiben einen Protokolleintrag. Das ist gewollt: Datenausgaben sollen nachvollziehbar sein.
- Die Cockpit-Warnung »Wasserschwund« öffnet die eingeklappte Karte `kb-schwund` nicht selbst.
- Der Lageplan ist am Handy breiter als der Bildschirm (gewollt). Der Klick-Zufallstest öffnet das Handy-Menü nicht.
- Scheitert das Speichern nach dem Schreiben einer Datei (Beleg, Foto, Rechnungs-PDF), bleibt die Datei als Waise im Datenordner liegen (harmlos).
- Tags pushen und Releases bearbeiten ist aus der Sitzung gesperrt (403); Releases und ihren Text legt der Nutzer an.

## Nächster Schritt
- Nutzer: unter Settings → Pages die Quelle auf »GitHub Actions« stellen; dann PR nach `main` (Demo + Workflow), danach baut `pages.yml` Projektseite und Demo.
- Optional: Das Cockpit-Ziel »Schwund« soll `kb-schwund` öffnen (`zielOeffnen()`).
