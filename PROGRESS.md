# Projektstand: Kleingarten-Manager

Stand: 10.12.2026 · Version 1.6.1 im Code (Release `v1.6.1` legt der Nutzer an; `v1.6` veröffentlicht, PR #15 gemergt) · Branch `claude/github-improvements-pi59o5`

## Aktuelles Feature / Modul
- Zweite, gründliche Durchsicht: Geldfehler bei Gutschriften und beim Neu-Ausstellen behoben (abgeschlossen, committet und gepusht).

## Zuletzt erledigt
- Version 1.6.1 vorbereitet: `appVersion` in `api.go`, eigener `NEUERUNGEN`-Block (alle Punkte seit v1.6), `CLAUDE.md`, `ENTWICKLUNG.md`; Dialog »Neu in Version 1.6.1« im Browser geprüft.
- Zweite Durchsicht (10.12.2026), gefundene und behobene Fehler:
  - Neu ausstellen einer bezahlten Rechnung mit höherem Betrag: Die neue Rechnung galt als voll bezahlt, der Unterschied verschwand. Jetzt wird der tatsächlich gezahlte Betrag übernommen (`rechnungen.go`).
  - Rücknahme einer Gutschrift auf einer voll bezahlten Rechnung: Die Zahlung wuchs stillschweigend mit. Jetzt schreibt `zahlungFestschreiben` (`gutschrift.go`) sie vorher fest.
  - Kontoauszug und Lastschrift verglichen mit dem Betrag ohne Gutschriften; eine Überzahlung ging verloren (`kontoauszug.go`, `sepa.go`).
  - Beitragsübersicht (auch als PDF an Pächter), Excel-Liste »Zahlungen« und Rechnungs-E-Mail ignorierten Gutschriften (`beitragskonto.go`, `rechnungen.go`, `email.go`).
  - Papierkorb: Beim Überlauf (über 500 Einträge) bleiben keine Belegdateien mehr liegen; doppeltes Wiederherstellen ist gesperrt (`papierkorb.go`).
  - Protokoll ergänzt um Anfangsbestand, Versorgerwerte und das Ausstellen von Rechnungen; Grenze von 1000 auf 5000 Einträge (`maxAuditLog` in `store.go`, `model.go`, `auswertung.go`).
  - Texte im Papierkorb-Dialog und im README nennen jetzt auch Ausgaben (`web/termine.js`, `web/admin.js`, `README.md`).
- Weitere Prüfung ohne Befund: Verschlüsselte Sicherung (AES-GCM), Excel-Import (Zip-Bomben-Schutz), Kalender, SEPA, Update-Prüfung, Gartenakte, Kassenprüfer-Rechte, Vorauszahlungen, Jahreswechsel, atomares Speichern.
- Go-Dateien dieser Runde: geändert `auswertung.go`, `beitragskonto.go`, `email.go`, `gutschrift.go`, `kontoauszug.go`, `model.go`, `papierkorb.go`, `pruefspur_test.go`, `rechnungen.go`, `sepa.go`, `store.go`.
- Geprüft: `go vet`, `staticcheck`, `govulncheck`, `go test ./...`, Zufallstest (Seeds 7 und 11), `go test -race ./...` (grün, 324 s), ESLint; Browser: alle 26 Menüziele bei 1366 px und 390 px ohne »null«/»NaN«/Fehler, Papierkorb-Dialog und Protokoll am Handy.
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
- Damit der Release `v1.6.1` diese Änderungen enthält, muss sein Tag auf einen Commit zeigen, der sie enthält: Branch nach `main` mergen (PR), dann den Release auf `main` veröffentlichen, oder den Release direkt auf diesen Branch zielen lassen.
- Optional: Das Cockpit-Ziel »Schwund« soll `kb-schwund` öffnen (`zielOeffnen()`).
