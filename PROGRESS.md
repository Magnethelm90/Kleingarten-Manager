# Projektstand: Kleingarten-Manager

Stand: 13.12.2026 · Version 1.6.2 (Release `v1.6.2` veröffentlicht; Änderungen für 1.6.3 vorbereitet, vollständige Durchsicht abgeschlossen) · Branch `claude/github-improvements-pi59o5`

## Aktuelles Feature / Modul
- Vollständige Durchsicht aller Go-Dateien, Plattform- und Demo-Dateien, Skripte und Workflows; Frontend über Fehlerklassen-Suche, ESLint und Browser-Durchlauf. Abgeschlossen (Commits `d0e0c57` … `ed54249`).

## Zuletzt erledigt
- Neue Prüfhelfer:
  - `fallen_test.go`: drei neue Regeln. `TestFalleDatenNachSperre` (Alias-Analyse: Zeiger/Slices/Maps aus den Daten nach `Unlock`), `TestFalleProtokollVorSpeichern` (`audit` vor dem Speichern), `TestFalleListenInEintraegen` (Listen/Maps in Einträgen nur kopieren).
  - `pdf_rand_test.go` (neu): füllt alle Bereiche mit den längsten erlaubten Texten (inkl. Pächterwechsel, SEPA, Rechnungen, Gutschrift, Warteliste, Gemeinnützigkeit, Aushang, Brieftext-Proben) und erzeugt jedes PDF aller GET-Routen. Meldet Text unter der Seite.
  - `pdf_woerter_test.go` (neu): prüft mit `pdftotext -bbox` jedes Wort auf Rand und Überdeckung. Die CI installiert dafür `poppler-utils` (`.github/workflows/ci.yml`).
- Behoben (Auswahl; jeweils mit Regressionstest, der mit altem Code fehlschlägt):
  - PDFs:
    - Lange Texte laufen über `fliesstext` auf die nächste Seite (Beschlussbuch, Rundschreiben, Protokoll, Befragung, Vereinsmappe, Haushaltsplan, Übergabeprotokoll, Mängelschreiben, Warteliste-Briefe).
    - Gruß und Unterschrift brechen um; einzeilige Felder nutzen `passendKlein`.
    - Fußzeile im Querformat liegt auf der Seite.
    - Stimmzettel: Kästchen überlappten ab sieben Zeilen.
    - Einheitspreise werden über `fmtPreis` mit bis zu vier Nachkommastellen gedruckt.
  - Daten und Sperre:
    - Mahnung, ICS, Mängel, Ämter, Kündigung, SEPA, Inventar, Gutschrift und Rundschreiben ändern Listen und Maps nur noch per Copy-on-write.
    - Der Wartungs-Check liest den Datenordner ohne Sperre.
    - `audit` steht vor dem Speichern; Dateien werden erst nach erfolgreichem Speichern gelöscht.
  - Fachliches:
    - Kündigungsfrist über den Jahreswechsel.
    - Gutschrift- und E-Mail-Texte nach Teilzahlung oder Ratenplan.
    - Fristenkalender nur mit offenem Betrag.
    - Abgleich bucht Einsatzstunden und prüft sie.
    - Handy-Ablesung ohne Stromfeld.
    - Termin aus dem Papierkorb kommt mit seinen Stunden zurück.
    - Beispieldaten überschreiben keine eigenen Einstellungen.
    - Startjahr übernimmt Einsatzstunden.
    - Nutzungsschätzung zählt nur den jetzigen Pächter.
    - Wiederherstellen behält die Passwörter.
    - SEPA: TARGET2-Feiertage; IBAN eines genutzten Mandats ist gesperrt; Lastschrift- und Kontoauszug-Buchungen stehen im Protokoll.
    - Jahresmeldung: Verbandsbeitrag ohne Schlussrechnungen.
    - Pflegeplan: Titel mit Umlauten (`len` hatte Bytes gezählt).
    - Import: berechnete Umlage-Spalte.
    - Windows: feste MIME-Typen.
    - Suche nach Bereichen.
    - Demo: `recover` deckt auch `NewRequest` ab.
- Go-Dateien:
  - Neu: `pdf_rand_test.go`, `pdf_woerter_test.go`.
  - Geändert: `abgleich.go`, `ablesebogen.go`, `ablesung_handy.go`, `ablesung_handy_seite.go`, `aemter.go`, `aufnahmeantrag.go`, `auswertung.go`, `barkasse.go`, `befragung.go`, `berichte_pdf.go`, `datenschutz.go`, `demo.go`, `druck.go`, `email.go`, `fallen_test.go`, `fehlersuche_test.go`, `fristenkalender.go`, `gartenakte.go`, `gutschrift.go`, `importexport.go`, `inventar.go`, `jahresmeldung.go`, `kontoauszug.go`, `kuendigung.go`, `lagekarte.go`, `maengel.go`, `maengel_liste.go`, `model.go`, `neuverein.go`, `nutzung.go`, `pachtgrenze.go`, `pachtvertrag.go`, `papierkorb.go`, `pdf.go`, `pdfhelfer.go`, `pruefung.go`, `rechnungen.go`, `rundschreiben.go`, `sepa.go`, `sepa_pdf.go`, `sepa_test.go`, `sicherung.go`, `sitzung.go`, `start_wasm.go`, `statisch.go`, `stundenkonto.go`, `suche.go`, `termine.go`, `vereinsakte.go`, `vereinsmappe.go`, `versammlung.go`, `verwaltung.go`, `verwaltung_test.go`, `wahl.go`, `wahl_test.go`, `warteliste_brief.go`, `wartung.go`, `wartungsplan.go`, `wechsel.go`, `zaehlerzettel.go`, `zuwendung.go`.
- Weitere Dateien: `web/start.js` (NEUERUNGEN 1.6.3), `web/verwaltung.js` (Bankfeiertage, Kündigungsfrist), `FEATURES.md`, `CLAUDE.md` (neue Fallen), `DATENSCHUTZ.md`, `.github/workflows/ci.yml`.
- Zuletzt geprüft und grün:
  - `gofmt`, `go vet` (auch wasm), `go test ./...` (~55 s), `go test -race ./...`.
  - staticcheck (ohne Befund), deadcode (nur `externalURLAllowed`), govulncheck.
  - ESLint über `web/*.js`, Zufallstest Seeds 1–10, Demo-Bau.
  - Browser-Durchlauf mit und ohne Beispieldaten.

## Offene Bugs / Fehlgeschlagene Tests
- Keine Compiler-Fehler, keine fehlschlagenden Tests.
- Fragen an den Nutzer (bewusst nicht geändert):
  - Das Versammlungspaket nimmt `Settings.Jahr` für Jahresbericht und Kassenprüfung. Bei einer Versammlung im März nach dem Jahreswechsel ist vermutlich das abgeschlossene Vorjahr gemeint.
  - Mahnung bei Ratenplan: Sie fordert den ganzen offenen Rest (auch im GiroCode), obwohl nur eine Rate fällig war.
  - Mahnung und Gutschrift gehen an die eingefrorene Anschrift der Rechnung, nicht an eine neue Anschrift.
- `pdf_woerter_test.go` läuft nur mit `pdftotext` (sonst nur die einfache Prüfung). Einzelne Zeichen (Lageplan-Symbole) sind von der Überdeckungsprüfung ausgenommen.
- Unverändert:
  - Die Cockpit-Warnung »Wasserschwund« öffnet `kb-schwund` nicht.
  - Der Lageplan ist am Handy breiter als der Bildschirm (gewollt).
  - Nach gescheitertem Speichern kann eine neu geschriebene Datei als Waise liegen bleiben.
  - Tags und Releases kann die Sitzung nicht anlegen (403).

## Nächster Schritt
- Den Nutzer zu den drei Fragen oben entscheiden lassen.
- Auf Wunsch des Nutzers: Version 1.6.3 (`appVersion` in `api.go`) und Release; der `NEUERUNGEN`-Eintrag liegt bereit.
- Nach dem nächsten CI-Lauf prüfen, ob die Installation von poppler-utils klappt und die PDF-Prüfung in der CI wortgenau läuft.
