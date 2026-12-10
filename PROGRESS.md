# Projektstand: Kleingarten-Manager

Stand: 10.12.2026 · Version 1.6 (Release `v1.6` veröffentlicht, PR #15 gemergt) · Branch `claude/github-improvements-pi59o5`

## Aktuelles Feature / Modul
- Sicherheitsdurchsicht und Prüfspur der Kasse (abgeschlossen, committet und gepusht: `63e442c`).

## Zuletzt erledigt
- Durchsicht auf Fehler und Sicherheitslücken: Routen, Anmeldung, Uploads, Sicherungen, Frontend (kein `innerHTML`). `govulncheck`, `staticcheck`, `vet` und ESLint ohne Befund.
- Zahlungen im Änderungsprotokoll (eingetragen, geändert, entfernt; nur Rechnungsnummer). Ersetzte Rechnungen nehmen keine neue Zahlung an (`rechnungen.go`, `zahlungsText`).
- Ausgaben: Protokoll für Erfassen, Ändern, Löschen, Prüfhaken und Belege. Löschen über den Papierkorb mit »Rückgängig«; die Belege bleiben, bis der Eintrag endgültig entfernt wird. Der Prüfhaken fällt bei inhaltlicher Änderung oder entferntem Beleg weg. Der Abgleich holt gelöschte Ausgaben nicht zurück (`auswertung.go`, `papierkorb.go`, `abgleich.go`, `demo.go`, `web/admin.js`).
- Anmeldung: getrennte Fehlversuchs-Sperren (`fehlversuche`) für Admin und Kassenprüfer. PBKDF2 und Wartezeit laufen nicht mehr unter `a.st.mu`. Ändert sich das Passwort während einer laufenden Anmeldung, wird diese abgewiesen. Abgelaufene Sitzungen werden aufgeräumt (`api.go`).
- Härtungen:
  - `statisch.go` merkt sich keine fehlenden Dateien mehr.
  - `/api/open-folder` öffnet nur vorhandene Jahre.
  - Datumsprüfung in `sitzung.go`.
  - Download-Dateinamen mit Umlauten nach RFC 6266 (`dateiKopf` in `pdfhelfer.go`); alle Content-Disposition-Stellen umgestellt.
- Abgelaufene Papierkorb-Einträge löschen auch ihre Dateien (Belege, Mängelfotos).
- Dokumentation: `SECURITY.md` neu (deutsch, statt GitHub-Vorlage); `NEUERUNGEN`, `FEATURES.md` und `DATENSCHUTZ.md` ergänzt.
- Go-Dateien:
  - neu: `pruefspur_test.go`
  - geändert: `abgleich.go`, `ablesebogen.go`, `ablesung_handy.go`, `api.go`, `api_test.go`, `auswertung.go`, `datenschutz.go`, `demo.go`, `druck.go`, `fristenkalender.go`, `gartenakte.go`, `jahresbericht.go`, `jahresmeldung.go`, `lageplan.go`, `mitgliederliste.go`, `papierkorb.go`, `pdfhelfer.go`, `rechnungen.go`, `sepa.go`, `sitzung.go`, `spendenpaket.go`, `statisch.go`, `termine.go`, `versammlungspaket.go`, `warteliste.go`, `wechsel.go`
- Geprüft:
  - Go: `go vet`, `staticcheck`, `deadcode` (nur `externalURLAllowed`), `govulncheck`
  - Tests: `go test ./...`, `go test -race` (betroffene Tests), Zufallstest (Seed 7)
  - Oberfläche: ESLint; Browsertest »Ausgabe löschen → Rückgängig« ohne Fehler

## Offene Bugs / Fehlgeschlagene Tests
- Keine Compiler-Fehler, keine fehlschlagenden Tests.
- Bewusst belassen: Einige GET-Downloads (Handy-Datei, Versammlungspaket, Spendenpaket, Auskunft) schreiben einen Protokolleintrag. Das ist gewollt: Datenausgaben sollen nachvollziehbar sein.
- Die Cockpit-Warnung »Wasserschwund« öffnet die eingeklappte Karte `kb-schwund` nicht selbst.
- Der Lageplan ist am Handy breiter als der Bildschirm (gewollt). Der Klick-Zufallstest öffnet das Handy-Menü nicht.
- Tags lassen sich aus der Sitzung nicht pushen (403); Releases legt der Nutzer an.

## Nächster Schritt
- Auf Wunsch eine neue Version 1.6.1 mit eigenem `NEUERUNGEN`-Eintrag; die neuen Punkte stehen derzeit unter 1.6.
- Optional: Das Cockpit-Ziel »Schwund« soll `kb-schwund` öffnen (`zielOeffnen()`).
