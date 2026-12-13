# Projektstand: Kleingarten-Manager

Stand: 13.12.2026 · Version 1.6.2 (Release `v1.6.2` veröffentlicht; Änderungen für 1.6.3 vorbereitet) · Branch `claude/github-improvements-pi59o5`

## Aktuelles Feature / Modul
- Fehlersuche im gesamten Projekt mit neuen, dauerhaften Prüfhelfern (Commit `14f006a`).

## Zuletzt erledigt
- Neue Prüfhelfer:
  - `fallen_test.go` (läuft bei jedem `go test`): liest den Quelltext mit go/ast + go/types und meldet Datenzugriff ohne `a.st.mu` (Handler, Goroutinen, auch Handler-Fabriken mit Funktionsliteral), Verklemmung (Sperre unter Sperre), `time.Sleep`/PBKDF2 unter Sperre, `AddDate` mit Monaten/Jahren, Feld-Textausschnitte ohne `len`/`…gueltig`/`parse…`, PDF ohne `pdfBytes`, `Content-Disposition` ohne `dateiKopf`. Mit absichtlich eingebauten Fehlern geprüft: alle Regeln schlagen an.
  - `apifuzz_test.go`: Zufallstest auch mit 1e300, ±1.7e308, 5e-324, MaxInt64/MinInt64.
  - `scripts/oberflaeche-pruefen.cjs`: Playwright-Durchlauf aller Seiten, Reiter und Filter (35 Seiten je Breite mit Beispieldaten, 25 mit `--leer`), Vorjahr, 1366/390 px; meldet null/NaN/undefined/Infinity, JS-/Konsolenfehler, HTTP 400/5xx, zu breite Seiten; `--bild` für Fotos.
- Gefundene und behobene Fehler:
  - `handleZaehlerMail` las Brieftexte ohne Datensperre (`erinnerung.go`).
  - Kassenprüfung: Kontostand ±1.7e308 → `round2` unendlich → »Interner Fehler« (Zufallstest, Seed 1); jetzt `validNum(math.Abs(x))` (`pruefung.go`).
  - Kontoauszug-CSV: riesige Beträge wurden übernommen (bis »unendlich«); jetzt übersprungen (`kontoauszug.go`).
  - Jahresfristen vom 29.02. endeten am 01.03.: Amtszeit nach Wahl (`wahl.go`), Bescheid zur Gemeinnützigkeit (`aufgaben.go`, `spenden.go`, `vereinsakte.go`), Warteliste (`warteliste.go`); alle über `monateDazu(t, 12*n)`.
  - Bescheid zur Gemeinnützigkeit galt am Jahrestag nur bis Mitternacht des Vortags (Vergleich mit Uhrzeit); jetzt tagesgenau (`spenden.go`).
  - »Frühere Amtsinhaber« machte die Seite am Handy 495 px breit; Tabelle jetzt in `tablewrap` (`web/verwaltung.js`).
  - Übrige `AddDate`-Stellen auf `monateDazu` bzw. `time.Date(…, m+1, 0)` umgestellt, damit `fallen_test.go` ohne Ausnahmen auskommt (`sepa.go`, `terminserie.go`, `vereinsmappe.go`, `brieftexte.go`, `planer_hinweise.go`, `demo.go`).
- Regressionstests: `TestJahresfristAmSchalttag`, `TestBescheidGiltBisZumJahrestag`, `TestRiesigeBetraege` (`fehlersuche_test.go`); schlagen mit altem Code fehl.
- `NEUERUNGEN` mit Eintrag `1.6.3` (erscheint erst bei Versionswechsel), `FEATURES.md`, `ENTWICKLUNG.md` (Prüfhelfer), `CLAUDE.md` (Helfer, `monateDazu` für Jahre, tagesgenaue Fristen, `validNum`).
- Go-Dateien: neu `fallen_test.go`; geändert `apifuzz_test.go`, `aufgaben.go`, `brieftexte.go`, `demo.go`, `erinnerung.go`, `fehlersuche_test.go`, `kontoauszug.go`, `planer_hinweise.go`, `pruefung.go`, `sepa.go`, `spenden.go`, `terminserie.go`, `vereinsakte.go`, `vereinsmappe.go`, `wahl.go`, `warteliste.go`. Außerdem `web/start.js`, `web/verwaltung.js`, `scripts/oberflaeche-pruefen.cjs` (neu).
- Geprüft und ohne Befund: `gofmt`, `go vet` (auch wasm), `go test ./...`, `go test -race ./...`, staticcheck (auch wasm: nur erwartete Desktop-Funktionen ungenutzt), deadcode (nur `externalURLAllowed`), govulncheck, errcheck/nilness/shadow (nur gewollte Fälle), ESLint 9 über `web/*.js`, 3D-Lageplan, Demo-Skripte, Handy-Ableseseite und den neuen Helfer; Zufallstest Seeds 1–10 (60 bzw. 150 Runden); Demo-Bau; Browser-Durchlauf mit und ohne Beispieldaten.
- Davor (12.12.2026): Online-Demo veröffentlicht (PR #18), v1.6.2 und zwei Runden Fehlersuche – Einzelheiten im `git log`.

## Offene Bugs / Fehlgeschlagene Tests
- Keine Compiler-Fehler, keine fehlschlagenden Tests.
- Bewusst belassen: Einige GET-Downloads (Handy-Datei, Versammlungspaket, Spendenpaket, Auskunft) schreiben einen Protokolleintrag. Das ist gewollt: Datenausgaben sollen nachvollziehbar sein.
- Die Cockpit-Warnung »Wasserschwund« öffnet die eingeklappte Karte `kb-schwund` nicht selbst.
- Der Lageplan ist am Handy breiter als der Bildschirm (gewollt). Der Klick-Zufallstest öffnet das Handy-Menü nicht.
- Scheitert das Speichern nach dem Schreiben einer Datei (Beleg, Foto, Rechnungs-PDF), bleibt die Datei als Waise im Datenordner liegen (harmlos).
- `fallen_test.go` prüft die Typen über den Quellimporter: Er braucht die Go-Module (wie `go test` ohnehin) und prüft immer den Linux-Stand der Dateien (Windows/macOS/wasm-Dateien nicht).
- Sieben Animationen in `web/style.css` nutzen `both` (Erfolgs-Toast, Einführungsfolien); dort gewollt, weil der Endzustand (ausgeblendet) bleiben soll.
- Tags pushen und Releases bearbeiten ist aus der Sitzung gesperrt (403); Releases und ihren Text legt der Nutzer an.

## Nächster Schritt
- Auf Wunsch des Nutzers: Version 1.6.3 (`appVersion` in `api.go`) und Release; `NEUERUNGEN`-Eintrag liegt bereit.
- Beim nächsten Push auf `main` prüfen, dass nur noch der Workflow »Projektseite und Online-Demo« veröffentlicht (sonst Pages-Quelle von »Branch« auf »GitHub Actions« stellen).
- Optional: Das Cockpit-Ziel »Schwund« soll `kb-schwund` öffnen (`zielOeffnen()`).
