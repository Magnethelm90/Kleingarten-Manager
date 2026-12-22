# Entwicklung

Für alle, die den Kleingarten-Manager selbst bauen, ändern oder eine neue Version veröffentlichen wollen.
Wer das Programm nur nutzt, braucht nichts davon – die fertigen Dateien gibt es unter
[Releases](https://github.com/Magnethelm90/Kleingarten-Manager/releases/latest).

## Aufbau

- **Go** (Server, Berechnung, PDF, Excel) – ein einziges Programm ohne Datenbank; alle Daten stehen in einer
  JSON-Datei im Datenordner.
- **Oberfläche** in `web/` (HTML, CSS, JavaScript ohne Framework), wird ins Programm eingebettet und in einem eigenen
  Fenster angezeigt (Windows: WebView2, macOS: WebKit, Paket `webview/webview_go`).
- Der eingebaute Webserver lauscht nur auf `127.0.0.1`.
- Die Strichzeichnungen in `web/bilder/` (Garten, Laube, Baum, Zähler, Rechnung, Liste) sind SVG-Dateien; Kopien für
  README und Projektseite liegen in `docs/bilder/`.
- Der 3D-Lageplan (`web/lageplan3d.js`) nutzt three.js 0.170 (MIT-Lizenz), das unverändert unter
  `web/vendor/three/` liegt; nur der Import in `OrbitControls.js` zeigt auf die lokale Datei. Es wird nichts aus
  dem Internet geladen.

## Bauen

Benötigt [Go](https://go.dev/dl/) in der Version aus `go.mod` (derzeit 1.26; ältere Go-Versionen laden die
passende automatisch nach). Das Programmfenster nutzt CGO und braucht deshalb einen C-Compiler. Programme mit
Fenster lassen sich nicht über Betriebssystemgrenzen hinweg bauen: Windows-Builds entstehen unter Windows,
macOS-Builds unter macOS. Unter Linux (zum Entwickeln) öffnet sich das Programm statt im eigenen Fenster im
Standardbrowser.

**Windows** (PowerShell, C-Compiler z. B. über [MSYS2/MinGW](https://www.msys2.org/)):

```
go test ./...
go build -trimpath -ldflags "-s -w -H windowsgui" -o Kleingarten-Manager.exe .
```

`-H windowsgui` unterdrückt das Konsolenfenster. Zum Testen lässt es sich weglassen, dann bleibt ein
Konsolenfenster mit den Log-Ausgaben offen.

**macOS** (der mitgelieferte `clang` baut Apple Silicon und Intel):

```
VERSION=1.6.3
CGO_ENABLED=1 GOARCH=arm64 go build -trimpath -ldflags "-s -w -X main.appVersion=$VERSION" -o Kleingarten-Manager-arm64 .
CGO_ENABLED=1 GOARCH=amd64 CC="clang -arch x86_64" go build -trimpath -ldflags "-s -w -X main.appVersion=$VERSION" -o Kleingarten-Manager-amd64 .
```

Beide Dateien kommen in `Kleingarten-Manager.app/Contents/MacOS/`, ein kleines Startskript wählt per `uname -m`
die passende aus. Wie das Bündel genau aussieht, steht in `.github/workflows/release.yml`.

**Zum Ausprobieren ohne Fenster** (jedes System): `go run . --no-browser --data ./testdaten`, dann im Browser
`http://127.0.0.1:8765/` öffnen. Der Ordner `testdaten` hält eure echten Daten getrennt.

## Prüfungen

Bei jedem Push (alle Branches) und bei jedem Pull Request prüft GitHub Actions:

- Formatierung (`gofmt`), `go vet` und alle Tests (`go test ./...`)
- bekannte Sicherheitslücken in Go und den verwendeten Paketen mit
  [govulncheck](https://go.dev/doc/security/vuln/), dem Prüfprogramm des Go-Teams
- den Bau der Online-Demo und des Windows-Programms (die `.exe` liegt beim jeweiligen Lauf unter »Artifacts«); das
  macOS-Programm wird nur bei Pull Requests und beim Start von Hand gebaut

Lokal reicht meist `go vet ./... && go test ./...`. Für die Eingabeprüfung gibt es zusätzlich Fuzz-Tests, z. B.
`go test -run '^$' -fuzz FuzzTerminKalenderUndAushang -fuzztime 30s`.

Weitere Prüfhelfer:

- `fallen_test.go` liest den eigenen Quelltext und läuft bei jedem `go test` mit. Er meldet Zugriffe auf die
  Vereinsdaten ohne Datensperre (HTTP-Handler und Goroutinen), Verklemmungen (Sperre doppelt genommen), Warten oder
  Passwort-Hashing unter der Sperre, Monats- und Jahresrechnung ohne `monateDazu`, ausgeschnittene Textfelder ohne
  Längenprüfung, PDF-Ausgabe ohne `pdfBytes` und Download-Köpfe ohne `dateiKopf`.
- Zufallstest aller Routen mit Extremwerten (1e300, größte Ganzzahl …):
  `KM_FUZZ=1 KM_FUZZ_N=60 KM_FUZZ_SEED=1 go test -run TestApiZufall` (aus dem Projektordner).
- Oberfläche im Browser (Playwright mit Chromium): `node scripts/oberflaeche-pruefen.cjs` öffnet alle Seiten,
  Reiter und Filter mit Beispieldaten bei 1366 px und 390 px und meldet »null«/»NaN« im Text, JavaScript- und
  Serverfehler sowie zu breite Seiten; `--leer` prüft einen leeren Verein, `--bild ORDNER` speichert Bildschirmfotos.
- Bedienung im Browser: `node scripts/bedienung-pruefen.cjs [Teil des Namens]` tippt, speichert, klickt doppelt, lässt
  Hochladen scheitern, wechselt Jahr und Anzeigegröße und prüft, was danach gespeichert und angezeigt ist (~40 s).
  `KM_PROGRAMM=<Datei>` prüft ein fertig gebautes, z. B. älteres Programm. Jeder neue Fall muss mit dem alten Stand scheitern.

## Online-Demo

Unter [magnethelm90.github.io/Kleingarten-Manager/demo/](https://magnethelm90.github.io/Kleingarten-Manager/demo/)
läuft das echte Programm im Browser, mit einem erfundenen Verein:

- Das Go-Programm wird als WebAssembly gebaut (`GOOS=js GOARCH=wasm`, Einstieg `start_wasm.go`) und lädt beim
  Start die Beispieldaten.
- `demo/demo-fs.js` stellt ein Dateisystem im Arbeitsspeicher bereit; nichts verlässt den Browser, Neuladen
  setzt alles zurück.
- `demo/sw.js` (Service Worker) fängt alle Anfragen an `api/…` ab, auch Vorschau-Rahmen, Bilder und Downloads,
  und reicht sie an das Programm im Tab weiter (`demo/demo-start.js`).
- `scripts/demo-bauen.sh ZIEL` baut alles zusammen. Die Oberfläche aus `web/` bleibt unverändert; nur absolute
  Adressen (`/api/…`, `/bilder/…`) werden relativ, weil die Demo in einem Unterordner liegt.

Der Workflow `.github/workflows/pages.yml` baut Projektseite (`docs/`) und Demo bei jedem Push auf `main` und
veröffentlicht beides. Dafür muss unter *Settings → Pages* die Quelle **GitHub Actions** eingestellt sein.
Lokal ausprobieren: `scripts/demo-bauen.sh _site/demo`, dann `cd _site && python3 -m http.server` und
`http://localhost:8000/demo/` öffnen (Service Worker brauchen `localhost` oder HTTPS).

## Neue Version veröffentlichen

Versionsnummern werden fortlaufend vergeben (1.5, 1.5.1, 1.6, 1.6.1, …); die Update-Prüfung vergleicht sie Stelle für Stelle.

```
git tag v1.6.3
git push origin v1.6.3
```

Alternativ auf der GitHub-Seite unter »Releases« einen neuen Release mit neuem Tag anlegen. In beiden Fällen
baut GitHub `.exe` und `.app` mit dieser Versionsnummer und hängt sie an den Release an. Die Windows-Datei
erscheint sofort nach ihrem Bau, die Mac-Datei kommt dazu, sobald GitHub einen Mac-Rechner frei hat (das kann
dauern). Bleibt ein Bau-Job hängen oder wird abgebrochen, unter »Actions« den Lauf öffnen und »Re-run failed jobs«
wählen; schon angehängte Dateien bleiben. Das Programm zeigt die
Versionsnummer unten an und findet neue Versionen über »Nach Updates suchen«.

## Sicherheit im Detail

- **Nur lokal erreichbar:** Der Server lauscht auf `127.0.0.1`. Gegen Angriffe fremder Webseiten über den Browser
  schützen eine Prüfung von Host und Herkunft (Origin), ein Pflicht-Header bei jeder Änderung, Cookies mit
  `SameSite=Strict` und eine Content-Security-Policy ohne Inline-Skripte.
- **Passwörter:** Admin- und Kassenprüfer-Passwort sind optional (mindestens 8 Zeichen) und werden als
  PBKDF2-SHA256-Hash mit Salt und 600.000 Runden gespeichert. Nach 5 Fehlversuchen wird gesperrt; die Sperrzeit
  verdoppelt sich mit jeder Serie (30 Sekunden bis 15 Minuten).
- **Keine Code-Einschleusung:** Die Oberfläche fügt Daten nie als HTML ein (kein `innerHTML`); Kalenderdateien,
  Excel-Dateien und PDFs maskieren Sonderzeichen.
- **Hochgeladene Dateien** (Belege, Gartenakte, Logo): nur PDF und Fotos, der Inhalt muss zur Endung passen,
  höchstens 12 MB; gespeichert unter selbst vergebenen Namen. Logos werden neu als PNG gespeichert. Pfade aus der
  Datendatei werden vor jedem Zugriff geprüft, damit ein manipulierter Eintrag keine fremden Dateien öffnet oder löscht.
  Bilder werden in einer Sandbox ausgeliefert.
- **Kein Internet:** keine Telemetrie, keine Schlüssel oder Zugangsdaten im Code. Die einzige Verbindung nach außen
  ist »Nach Updates suchen«, und die nur auf Knopfdruck.
- Die Datendatei enthält personenbezogene Daten und gehört nicht in ein Repository (`.gitignore` schließt sie aus).

Sicherheitslücken bitte nicht öffentlich als Issue melden, sondern vertraulich wie in [SECURITY.md](SECURITY.md) beschrieben.
