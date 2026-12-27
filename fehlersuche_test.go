package main

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Tests zu Fehlern aus der Durchsicht des gesamten Codes (Dezember 2026).

// Jedes Jahr hat sein eigenes Kassenbuch: Eine Buchung mit Datum aus einem anderen Jahr wird abgewiesen.
func TestBarkasseNurBuchungenDesJahres(t *testing.T) {
	app, h := newTestApp(t)
	app.st.mu.Lock()
	jahr := app.st.d.Settings.Jahr
	app.st.mu.Unlock()
	u := fmt.Sprintf("/api/admin/barkasse?year=%d", jahr)
	if rec := do(h, "POST", u, map[string]any{"datum": fmt.Sprintf("%d-01-05", jahr+1), "text": "Nachtrag", "betrag": 10}); rec.Code != http.StatusBadRequest {
		t.Errorf("Buchung aus dem Folgejahr angenommen: %d", rec.Code)
	}
	if rec := do(h, "POST", u, map[string]any{"datum": fmt.Sprintf("%d-12-31", jahr), "text": "Silvester", "betrag": 10}); rec.Code != 200 {
		t.Errorf("Buchung im Jahr abgewiesen: %d %s", rec.Code, rec.Body)
	}
}

// Ein jährlicher Stichtag muss in jedem Jahr existieren: der 29.02. ist als Kündigungsregel ungültig.
func TestKuendigungsRegelOhneSchalttag(t *testing.T) {
	if monatTagGueltig("02-29") {
		t.Error("29.02. als jährlicher Stichtag angenommen")
	}
	for _, s := range []string{"11-30", "08-31", "02-28", "12-31"} {
		if !monatTagGueltig(s) {
			t.Errorf("%s abgelehnt", s)
		}
	}
	_, h := newTestApp(t)
	if rec := do(h, "PUT", "/api/admin/kuendigungen/regel", map[string]any{"zum": "02-29", "bis": "08-31"}); rec.Code == 200 {
		t.Errorf("Regel mit 29.02. gespeichert")
	}
}

// Eine sehr kleine ortsübliche Pacht darf die Seite »Pachtobergrenze« nicht unbrauchbar machen (Division durch 0).
func TestPachtgrenzeWinzigerWert(t *testing.T) {
	_, h := newTestApp(t)
	if rec := do(h, "PUT", "/api/admin/pachtgrenze", map[string]any{"erwerbsobstbauJeQm": 0.00001}); rec.Code != 200 {
		t.Fatalf("Speichern: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "GET", "/api/admin/pachtgrenze", nil); rec.Code != 200 || len(rec.Body.Bytes()) == 0 {
		t.Errorf("Ansicht: %d %q", rec.Code, rec.Body.String())
	}
}

// Lässt sich eine Antwort nicht als JSON darstellen, gibt es einen Fehler statt einer leeren »200 OK«-Antwort.
func TestWriteJSONNichtDarstellbar(t *testing.T) {
	rec := httptest.NewRecorder()
	writeJSON(rec, 200, map[string]float64{"x": math.Inf(1)})
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "error") {
		t.Errorf("Inf: %d %q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	writeJSON(rec, 201, map[string]string{"a": "<b>"})
	if rec.Code != 201 || rec.Body.String() != "{\"a\":\"\\u003cb\\u003e\"}\n" {
		t.Errorf("normal: %d %q", rec.Code, rec.Body.String())
	}
}

// Zahlen in Berichts-PDFs: nie »-0« und mit Tausenderpunkt, wie überall sonst im Programm.
func TestZahlenOhneMinusNull(t *testing.T) {
	for _, c := range []struct {
		x    float64
		want string
	}{{-0.001, "0 m²"}, {12345, "12.345 m²"}, {-1234.5, "-1.234,5 m²"}, {2.5, "2,5 m²"}} {
		if got := einheitText(c.x, "m²"); got != c.want {
			t.Errorf("einheitText(%v) = %q, erwartet %q", c.x, got, c.want)
		}
	}
	if got := stundenText(-0.004); got != "0" {
		t.Errorf("stundenText(-0.004) = %q", got)
	}
}

// Ein Beschluss ohne Datum (z. B. aus älteren Daten) darf beim Wiederherstellen aus dem Papierkorb nicht abstürzen.
// Gefunden vom Zufallstest (KM_FUZZ_SEED=108).
func TestBeschlussOhneDatumWiederherstellen(t *testing.T) {
	app, h := newTestApp(t)
	app.st.mu.Lock()
	app.st.d.Beschluesse = []Beschluss{{ID: "b1", Titel: "Alt"}, {ID: "b2", Titel: "Auch alt"}}
	app.st.mu.Unlock()
	del := decode[map[string]any](t, do(h, "DELETE", "/api/admin/beschluesse/b1", nil))
	pk, _ := del["papierkorbId"].(string)
	if pk == "" {
		t.Fatalf("kein Papierkorb: %v", del)
	}
	if rec := do(h, "POST", "/api/admin/papierkorb/"+pk+"/wiederherstellen", nil); rec.Code != 200 {
		t.Fatalf("Wiederherstellen: %d %s", rec.Code, rec.Body)
	}
}

// Der Abgleich übernimmt nur, was auch bei der Eingabe von Hand gültig wäre, und keine Mängel gelöschter Personen.
func TestAbgleichPrueftEintraege(t *testing.T) {
	app, h := newTestApp(t)
	d := decode[abgleichDatei](t, do(h, "GET", "/api/admin/abgleich", nil))
	d.Termine = []Termin{{ID: "t-ok", Datum: "2026-05-01", Titel: "Fest"}, {ID: "t-kaputt", Datum: "irgendwann", Titel: "X"}}
	d.Beschluesse = []Beschluss{{ID: "b-ok", Datum: "2026-03-01", Titel: "Zaun"}, {ID: "b-ohne", Titel: "ohne Datum"}}
	d.Maengel = []Mangel{{ID: "m-fremd", Gartennr: "3", PaechterID: "weg", Datum: "2026-04-01", Beschreibung: "Hecke"}}
	v := decode[abgleichErgebnis](t, do(h, "POST", "/api/admin/abgleich?anwenden=1", d))
	if v.Neu != 2 {
		t.Errorf("übernommen: %+v, erwartet 2 (gültiger Termin und Beschluss)", v)
	}
	app.st.mu.Lock()
	defer app.st.mu.Unlock()
	if len(app.st.d.Termine) != 1 || len(app.st.d.Beschluesse) != 1 || len(app.st.d.Maengel) != 0 {
		t.Errorf("Termine %d, Beschlüsse %d, Mängel %d", len(app.st.d.Termine), len(app.st.d.Beschluesse), len(app.st.d.Maengel))
	}
	if len(app.st.d.Beschluesse) == 1 && app.st.d.Beschluesse[0].Nummer == "" {
		t.Error("Beschluss ohne Nummer übernommen")
	}
}

// Termine mit kaputtem Datum oder kaputter Uhrzeit (z. B. aus einem früheren, ungeprüften Abgleich) dürfen weder
// den Kalenderexport noch die Einsatzstunden zum Absturz bringen.
func TestTermineMitKaputtenDaten(t *testing.T) {
	jahr := strconv.Itoa(time.Now().Year()) // ältere Termine lässt die Kalenderdatei weg
	app, h := newTestApp(t)
	app.st.mu.Lock()
	app.st.d.Termine = []Termin{{ID: "k1", Datum: "", Titel: "leer", Von: "9", Bis: "x"}, {ID: "k2", Datum: jahr + "-05-01", Titel: "Einsatz", Art: "Arbeitseinsatz", Von: "abc"}}
	app.st.mu.Unlock()
	rec := do(h, "GET", "/api/termine.ics", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "DTSTART;VALUE=DATE:"+jahr+"0501") || strings.Contains(rec.Body.String(), "leer") {
		t.Errorf("Kalender: %d\n%s", rec.Code, rec.Body.String())
	}
	for _, id := range []string{"k1", "k2"} {
		if rec := do(h, "GET", "/api/admin/termine/"+id+"/stunden", nil); rec.Code >= 500 {
			t.Errorf("Einsatzstunden %s: %d", id, rec.Code)
		}
	}
	if d := terminDauer(Termin{Von: "9", Bis: "x"}); d != 0 {
		t.Errorf("Dauer bei kaputter Uhrzeit: %v", d)
	}
}

// Scheitert das Speichern, zeigt das Programm danach wieder den gespeicherten Stand – nicht eine Änderung, die
// nur im Speicher steht und beim nächsten Start fehlen würde.
func TestFehlgeschlagenesSpeichernWirdZurueckgenommen(t *testing.T) {
	app, h := newTestApp(t)
	p := decode[Paechter](t, do(h, "POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "1", "name": "Anna", "gartengroesse": 300}))
	app.st.mu.Lock()
	app.st.sperrToken, app.st.sperreVerloren = "x", "Die Daten wurden inzwischen auf einem anderen Rechner geöffnet."
	app.st.mu.Unlock()
	p.Name = "Berta"
	if rec := do(h, "PUT", "/api/admin/paechter/"+p.ID, p); rec.Code == 200 {
		t.Fatalf("Änderung trotz verlorener Sperre gespeichert")
	}
	if rec := do(h, "POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "2", "name": "Carl", "gartengroesse": 200}); rec.Code == 200 {
		t.Fatalf("Anlegen trotz verlorener Sperre")
	}
	st := decode[stateResp](t, do(h, "GET", "/api/state", nil))
	if len(st.Paechter) != 1 || st.Paechter[0].Name != "Anna" {
		t.Errorf("nach fehlgeschlagenem Speichern: %+v", st.Paechter)
	}
}

// Ein ganzes Vereinsjahr durchspielen und danach jede Leseroute für das alte und das neue Jahr sowie mit leerem
// Bestand aufrufen: kein Absturz (500), keine leere Antwort, kein NaN/Inf.
func TestLeseroutenNachJahreswechsel(t *testing.T) {
	src, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	routen := regexp.MustCompile(`HandleFunc\("GET (/api/[^"{}]+)",`).FindAllStringSubmatch(string(src), -1)
	app, h := newTestApp(t)
	do(h, "POST", "/api/admin/beispieldaten", map[string]any{})
	app.st.mu.Lock()
	alt := app.st.d.Settings.Jahr
	app.st.mu.Unlock()
	do(h, "POST", fmt.Sprintf("/api/invoices/issue?year=%d", alt), issueReq{})
	st := decode[stateResp](t, do(h, "GET", fmt.Sprintf("/api/state?year=%d", alt), nil))
	for i, e := range st.Archive {
		switch i % 3 {
		case 0:
			do(h, "PUT", "/api/payment/"+e.ID, paymentReq{BezahltAm: fmt.Sprintf("%d-02-01", alt+1)})
		case 1:
			do(h, "POST", "/api/admin/rechnungen/"+e.ID+"/gutschrift", map[string]any{"betrag": 1, "grund": "Test"})
		}
	}
	if rec := do(h, "POST", "/api/admin/jahreswechsel", nil); rec.Code != 200 {
		t.Fatalf("Jahreswechsel: %d %s", rec.Code, rec.Body)
	}
	pruefe := func(stand string, jahre ...int) {
		for _, y := range jahre {
			for _, m := range routen {
				pfad := m[1]
				if strings.Contains(pfad, "check-update") {
					continue
				}
				rec := do(h, "GET", fmt.Sprintf("%s?year=%d&jahr=%d", pfad, y, y), nil)
				body := rec.Body.String()
				switch {
				case rec.Code >= 500:
					t.Errorf("%s, Jahr %d: GET %s -> %d %s", stand, y, pfad, rec.Code, body)
				case rec.Code == 200 && len(body) == 0:
					t.Errorf("%s, Jahr %d: GET %s -> leere Antwort", stand, y, pfad)
				case nanDrin(rec.Body.Bytes()):
					t.Errorf("%s, Jahr %d: GET %s enthält NaN/Inf", stand, y, pfad)
				}
			}
		}
	}
	pruefe("nach Jahreswechsel", alt, alt+1)
	do(h, "DELETE", "/api/admin/beispieldaten", nil)
	app.st.mu.Lock()
	leer := app.st.d.Settings.Jahr
	app.st.mu.Unlock()
	pruefe("leerer Bestand", leer)
}

// Ändert sich der Rechnungsbetrag durch eine Gutschrift (oder ihre Rücknahme), passt der alte Ratenplan nicht mehr.
func TestGutschriftRuecknahmeLoeschtRatenplan(t *testing.T) {
	app, h := newTestApp(t)
	_, x := rechnungMitZahlung(t, app, h)
	do(h, "PUT", "/api/payment/"+x.ID, paymentReq{})
	do(h, "POST", "/api/admin/rechnungen/"+x.ID+"/gutschrift", map[string]any{"betrag": 20, "grund": "Rohrbruch"})
	soll := zuZahlen(x)
	halb := round2(soll / 2)
	if rec := do(h, "PUT", "/api/admin/rechnungen/"+x.ID+"/ratenplan", map[string]any{"raten": []map[string]any{
		{"faellig": "2026-03-01", "betrag": halb}, {"faellig": "2026-04-01", "betrag": round2(soll - halb)}}}); rec.Code != 200 {
		t.Fatalf("Ratenplan: %d %s", rec.Code, rec.Body)
	}
	do(h, "DELETE", "/api/admin/rechnungen/"+x.ID+"/gutschrift", nil)
	if len(x.Ratenplan) != 0 {
		summe := 0.0
		for _, r := range x.Ratenplan {
			summe += r.Betrag
		}
		t.Errorf("Ratenplan über %.2f bleibt, obwohl die Rechnung jetzt %.2f beträgt", summe, zuZahlen(x))
	}
}

// Mit Ratenplan ist die nächste offene Rate fällig, nicht das allgemeine Zahlungsziel – auch im Kalender.
func TestFaelligkeitMitRatenplanImKalender(t *testing.T) {
	app, h := newTestApp(t)
	_, x := rechnungMitZahlung(t, app, h)
	do(h, "PUT", "/api/payment/"+x.ID, paymentReq{})
	soll := zuZahlen(x)
	do(h, "PUT", "/api/admin/rechnungen/"+x.ID+"/ratenplan", map[string]any{"raten": []map[string]any{
		{"faellig": "2026-05-04", "betrag": 10}, {"faellig": "2026-06-01", "betrag": round2(soll - 10)}}})
	body := do(h, "GET", "/api/export-ics?year=2025", nil).Body.String()
	if !strings.Contains(body, "20260504") {
		t.Errorf("Kalender ohne Ratentermin:\n%s", body)
	}
}

// ---------------------------------------------------------------- Durchsicht 13.12.2026

// Fristen in Jahren rechnen vom 29.02. aus bis zum 28.02. (§ 188 Abs. 3 BGB), nicht bis zum 01.03.
func TestJahresfristAmSchalttag(t *testing.T) {
	d := time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)
	if got := monateDazu(d, 12*3).Format("2006-01-02"); got != "2031-02-28" {
		t.Errorf("29.02.2028 + 3 Jahre = %s", got)
	}
	app, h := newTestApp(t)
	app.st.mu.Lock()
	app.st.d.Aemter = []Amt{{ID: "a1", Amt: "Kassenwart/in", Name: "Alt Person", Seit: "2020-03-01"}}
	app.st.mu.Unlock()
	ein := map[string]any{"amt": "Kassenwart/in", "amtId": "a1", "datum": "2028-02-29", "uebernehmen": true, "amtszeit": 3,
		"kandidaten": []map[string]any{{"name": "Neu Person", "stimmen": 12}}, "nein": 0, "enthaltung": 0, "ungueltig": 0}
	if rec := do(h, "POST", "/api/admin/wahl", ein); rec.Code != 200 {
		t.Fatalf("Wahl: %d %s", rec.Code, rec.Body)
	}
	app.st.mu.Lock()
	for _, a := range app.st.d.Aemter {
		if a.Name == "Neu Person" && a.Bis != "2031-02-28" {
			t.Errorf("Amtszeit bis %s, erwartet 2031-02-28", a.Bis)
		}
	}
	app.st.mu.Unlock()
}

// Der Bescheid zur Gemeinnützigkeit gilt bis einschließlich zum Jahrestag (»nicht länger als 5 Jahre zurück«) –
// auch tagsüber, nicht nur um Mitternacht.
func TestBescheidGiltBisZumJahrestag(t *testing.T) {
	g := Gemeinnuetzigkeit{Anschrift: "Am Garten 1", Zweck: "der Kleingärtnerei", Finanzamt: "Musterstadt", Steuernummer: "12/345/67890",
		Bescheid: "freistellung", BescheidDatum: "2022-03-15", Veranlagung: "2019–2021"}
	if err := pruefeGemeinnuetzigkeit(g, time.Date(2027, 3, 15, 15, 30, 0, 0, time.Local)); err != nil {
		t.Errorf("am Jahrestag nachmittags abgelehnt: %v", err)
	}
	if pruefeGemeinnuetzigkeit(g, time.Date(2027, 3, 16, 0, 5, 0, 0, time.Local)) == nil {
		t.Error("am Tag nach dem Jahrestag noch angenommen")
	}
	g.BescheidDatum = "2024-02-29"
	if pruefeGemeinnuetzigkeit(g, time.Date(2029, 3, 1, 9, 0, 0, 0, time.Local)) == nil {
		t.Error("Bescheid vom 29.02.2024 am 01.03.2029 noch angenommen (Frist endet am 28.02.)")
	}
}

// Unsinnig große Beträge dürfen nicht zu »unendlich« werden: Das ließe sich weder speichern noch anzeigen.
func TestRiesigeBetraege(t *testing.T) {
	_, h := newTestApp(t)
	for _, v := range []float64{-1.7e308, 1.7e308, 1e300} {
		if rec := do(h, "PUT", "/api/admin/kassenpruefung?year=2025", map[string]any{"pruefer": "P", "kontostand": v}); rec.Code != http.StatusBadRequest {
			t.Errorf("Kontostand %g: %d %s", v, rec.Code, rec.Body)
		}
	}
	if rec := do(h, "PUT", "/api/admin/kassenpruefung?year=2025", map[string]any{"pruefer": "P", "kontostand": -1234.56}); rec.Code != 200 {
		t.Errorf("negativer Kontostand abgelehnt: %d %s", rec.Code, rec.Body)
	}
	csv := cp1252(`"Auftragskonto";"Buchungstag";"Valutadatum";"Buchungstext";"Verwendungszweck";"Beguenstigter/Zahlungspflichtiger";"Kontonummer/IBAN";"BIC (SWIFT-Code)";"Betrag";"Waehrung";"Info"
"DE001";"03.02.26";"03.02.26";"GUTSCHRIFT";"Rechnung 2025-1-03";"Jürgen Müller";"DE02";"X";"1e300";"EUR";"Umsatz gebucht"
"DE001";"04.02.26";"04.02.26";"GUTSCHRIFT";"Rechnung 2025-1-04";"Anna Beispiel";"DE03";"X";"12,50";"EUR";"Umsatz gebucht"
"DE001";"05.02.26";"05.02.26";"GUTSCHRIFT";"Rechnung 2025-1-05";"Kaputt";"DE04";"X";"1.7e308";"EUR";"Umsatz gebucht"
`)
	b, _, err := parseKontoCSV(csv)
	if err != nil || len(b) != 1 || b[0].Betrag != 12.5 {
		t.Fatalf("Buchungen: %+v %v", b, err)
	}
}

// Abgleich: Einsatzstunden vom anderen Rechner werden gebucht (außer die Stunden kamen schon mit den Zählerständen),
// damit ein späteres Ändern des Einsatzes keine von Hand eingetragenen Stunden zurücknimmt. Zählerstände laufen
// durch dieselbe Prüfung wie die Eingabe, Belege reisen nicht mit, und der Protokolleintrag steht in der Datei.
func TestAbgleichEinsatzstundenUndPruefung(t *testing.T) {
	a, h := newTestApp(t)
	p := decode[Paechter](t, do(h, "POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "1", "name": "Erika", "gartennr": "1", "gartengroesse": 300}))
	q := decode[Paechter](t, do(h, "POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "2", "name": "Hans", "gartennr": "2", "gartengroesse": 300}))
	a.st.mu.Lock()
	jahr := a.st.d.Settings.Jahr
	k := yearKey(jahr)
	a.st.d.Jahre[k].Ablesungen[p.ID] = Ablesung{Stunden: fp(2)} // hier von Hand eingetragen
	a.st.mu.Unlock()
	d := decode[abgleichDatei](t, do(h, "GET", "/api/admin/abgleich", nil))
	d.Termine = []Termin{{ID: "t1", Datum: fmt.Sprintf("%d-05-01", jahr), Titel: "Einsatz", Art: "Arbeitseinsatz"}}
	d.Stunden = []EinsatzStunden{{TerminID: "t1", Jahr: jahr, PaechterID: p.ID, Stunden: 4}, {TerminID: "t1", Jahr: jahr, PaechterID: q.ID, Stunden: 4}}
	d.Jahre[k].Ablesungen[p.ID] = Ablesung{Stunden: fp(4)}
	d.Jahre[k].Ablesungen[q.ID] = Ablesung{Stunden: fp(4), WasserAkt: fp(-5)}
	d.Jahre[k] = abgleichJahr{Ablesungen: d.Jahre[k].Ablesungen, Ausgaben: []Ausgabe{{ID: "x1", Datum: fmt.Sprintf("%d-03-01", jahr), Beschreibung: "Porto", Betrag: 5, Belege: []string{"Belege/fremd.pdf"}, Geprueft: true}}}
	if rec := do(h, "POST", "/api/admin/abgleich?anwenden=1", d); rec.Code != 200 {
		t.Fatalf("Abgleich: %d %s", rec.Code, rec.Body)
	}
	st2, err := openStore(a.st.dir)
	if err != nil {
		t.Fatal(err)
	}
	gefunden := false
	for _, e := range st2.d.AuditLog {
		gefunden = gefunden || strings.Contains(e.Aktion, "Abgleich übernommen")
	}
	if !gefunden {
		t.Error("Protokolleintrag zum Abgleich fehlt in der gespeicherten Datei")
	}
	stunden := func(id string) float64 {
		a.st.mu.Lock()
		defer a.st.mu.Unlock()
		if s := a.st.d.Jahre[k].Ablesungen[id].Stunden; s != nil {
			return *s
		}
		return -1
	}
	if s := stunden(p.ID); s != 6 {
		t.Errorf("Erika: %g Stunden, erwartet 2 von Hand + 4 Einsatz", s)
	}
	if s := stunden(q.ID); s != 4 { // Zählerstände abgelehnt, die Stunden des Einsatzes aber gebucht
		t.Errorf("Hans: %g Stunden, erwartet 4", s)
	}
	a.st.mu.Lock()
	if w := a.st.d.Jahre[k].Ablesungen[q.ID].WasserAkt; w != nil {
		t.Errorf("Hans: negativer Zählerstand übernommen: %g", *w)
	}
	a.st.mu.Unlock()
	// Einsatz hier noch einmal speichern (gleiche Stunden): von Hand eingetragene Stunden bleiben
	if rec := do(h, "PUT", "/api/admin/termine/t1/stunden", map[string]any{"jahr": jahr, "eintraege": []map[string]any{{"paechterId": p.ID, "stunden": 4}}}); rec.Code != 200 {
		t.Fatalf("Einsatz speichern: %d %s", rec.Code, rec.Body)
	}
	if s := stunden(p.ID); s != 6 {
		t.Errorf("Erika nach erneutem Speichern des Einsatzes: %g Stunden, erwartet 6", s)
	}
	a.st.mu.Lock()
	aus := a.st.d.Jahre[k].Ausgaben
	a.st.mu.Unlock()
	if len(aus) != 1 || len(aus[0].Belege) != 0 || aus[0].Geprueft {
		t.Errorf("Ausgabe: %+v", aus)
	}
}

// Handy-Ablesung: Gärten ohne Stromanschluss bekommen kein Stromfeld (die Seite erkennt das am Merkmal ohneStrom).
func TestHandyAblesungOhneStrom(t *testing.T) {
	_, h := newTestApp(t)
	do(h, "POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "1", "name": "Erika", "gartennr": "1", "gartengroesse": 300, "ohneStrom": true})
	rec := do(h, "GET", "/api/admin/ablesung-handy", nil)
	if rec.Code != 200 {
		t.Fatalf("Handy-Datei: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"ohneStrom":true`) || !strings.Contains(rec.Body.String(), "if (!z.ohneStrom)") {
		t.Error("Merkmal ohneStrom fehlt in der Handy-Datei")
	}
}

// Endgültiges Löschen: Auch in Übergabeprotokollen verschwindet die ID der Person, sonst ließe sich das Protokoll
// über die aufbewahrten Rechnungen wieder zuordnen (wie bei der Garten-Historie).
func TestLoeschenEntferntIDausUebergabe(t *testing.T) {
	d := &Data{Paechter: []Paechter{{ID: "p1", Name: "Erika Muster", Mitgliedsnr: "7"}},
		Uebergaben: []Uebergabe{{ID: "u1", AltID: "p1", AltName: "Erika Muster", NeuID: "p2", NeuName: "Hans"}}}
	if !d.entfernePerson("p1") {
		t.Fatal("nichts geändert")
	}
	u := d.Uebergaben[0]
	if u.AltID != "" || u.AltName != geloeschtText || u.NeuID != "p2" || u.NeuName != "Hans" {
		t.Errorf("Übergabe nach dem Löschen: %+v", u)
	}
	if d.entfernePerson("p1") {
		t.Error("zweites Löschen meldet erneut eine Änderung")
	}
}

// Beispieldaten überschreiben keine schon eingetragenen Einstellungen (beim Entfernen kämen sonst nur Standardwerte zurück).
func TestBeispieldatenNichtUeberEigeneEinstellungen(t *testing.T) {
	app, h := newTestApp(t)
	app.st.mu.Lock()
	s := app.st.d.Settings
	app.st.mu.Unlock()
	s.VereinName, s.IBAN = "KGV Eigene Angaben e. V.", ""
	if rec := do(h, "PUT", "/api/admin/settings", s); rec.Code != 200 {
		t.Fatalf("Einstellungen: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/admin/beispieldaten", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("Beispieldaten trotz eigener Einstellungen geladen: %d", rec.Code)
	}
	app.st.mu.Lock()
	defer app.st.mu.Unlock()
	if app.st.d.Settings.VereinName != "KGV Eigene Angaben e. V." || app.st.d.Demo {
		t.Errorf("Einstellungen überschrieben: %q", app.st.d.Settings.VereinName)
	}
}

// Rechnungs-E-Mail: mit Ratenplan die nächste Rate und der offene Rest, nach einer Teilzahlung nur noch der Rest.
func TestRechnungsMailRatenUndTeilzahlung(t *testing.T) {
	r := &Rechnung{Jahr: 2025, Nummer: "100-1", Settings: Settings{VereinName: "KGV", IBAN: "DE00", Zahlungsziel: "2099-02-15"},
		Paechter: Paechter{Name: "Erika"}, Result: Result{Gesamt: 300}}
	_, text := rechnungsMail(r, nil)
	if !strings.Contains(text, "300,00 € bis zum 15.02.2099") {
		t.Errorf("ohne Zahlung: %s", text)
	}
	r.BezahltAm, r.BezahltBetrag = "2026-02-01", fp(100)
	_, text = rechnungsMail(r, nil)
	if !strings.Contains(text, "Rest von 200,00 €") {
		t.Errorf("Teilzahlung: %s", text)
	}
	// Zahlungsziel schon vorbei (z. B. nach einer Rücklastschrift): kein Datum in der Vergangenheit nennen
	r.Settings.Zahlungsziel = "2026-02-15"
	if _, text = rechnungsMail(r, nil); !strings.Contains(text, "den Rest von 200,00 € umgehend auf") || strings.Contains(text, "15.02.2026") {
		t.Errorf("nach dem Zahlungsziel: %s", text)
	}
	r.BezahltAm = ""
	if _, text = rechnungsMail(r, nil); !strings.Contains(text, "den Betrag von 300,00 € umgehend auf") {
		t.Errorf("nach dem Zahlungsziel, unbezahlt: %s", text)
	}
	r.BezahltAm = "2026-02-01"
	r.Ratenplan = []Rate{{Faellig: "2026-03-01", Betrag: 100}, {Faellig: "2026-04-01", Betrag: 200}}
	_, text = rechnungsMail(r, nil)
	if !strings.Contains(text, "Überfällig sind 200,00 € (seit dem 01.04.2026), insgesamt noch offen 200,00 €") {
		t.Errorf("Ratenplan: %s", text)
	}
}

// Fristenkalender: Die Zahlungsfrist einer Mahnung bleibt nach einer Teilzahlung drin, nach voller Zahlung nicht.
func TestFristenkalenderMahnungNachTeilzahlung(t *testing.T) {
	heute := time.Date(2026, 3, 1, 10, 0, 0, 0, time.Local)
	r := &Rechnung{ID: "r1", Nummer: "100-1", Status: statusGueltig, Result: Result{Gesamt: 200},
		BezahltAm: "2026-02-20", BezahltBetrag: fp(50), Mahnungen: []Mahnung{{Stufe: 1, Datum: "2026-02-25", Frist: "2026-03-10"}}}
	s := &Store{d: &Data{Rechnungen: []*Rechnung{r}}}
	if l := s.fristenLocked(heute); len(l) != 1 {
		t.Fatalf("Teilzahlung: %d Einträge, erwartet 1", len(l))
	}
	r.BezahltBetrag = nil // voll bezahlt
	if l := s.fristenLocked(heute); len(l) != 0 {
		t.Fatalf("voll bezahlt: %d Einträge, erwartet 0", len(l))
	}
}

// Gutschrift-Schreiben nach einer Teilzahlung nennt den offenen Rest, nicht den ganzen neuen Rechnungsbetrag.
func TestGutschriftSchreibenNachTeilzahlung(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext fehlt")
	}
	s := defaultSettings()
	rec := &Rechnung{Nummer: "100-1", Settings: s, Paechter: Paechter{Name: "Erika"}, Result: Result{Gesamt: 300},
		BezahltAm: "2026-02-01", BezahltBetrag: fp(100), Gutschriften: []Gutschrift{{Nummer: "GS-100-1-1", Datum: "2026-02-10", Betrag: 50, Grund: "Zähler"}}}
	pdf, err := buildGutschrift(s, rec.Paechter, rec, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	datei := filepath.Join(t.TempDir(), "g.pdf")
	if err := os.WriteFile(datei, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("pdftotext", datei, "-").Output()
	text := strings.Join(strings.Fields(string(out)), " ")
	if !strings.Contains(text, "Rest von 150,00 €") || strings.Contains(text, "neuen Rechnungsbetrag von 250,00 €") {
		t.Errorf("Hinweis im Gutschrift-Schreiben: %s", text)
	}
}

// Import einer exportierten Jahresübersicht: Die berechnete Spalte »Umlage (€)« (bei Schlussrechnung 0 €) wird
// nicht zur abweichenden Umlage.
func TestImportBerechneteUmlage(t *testing.T) {
	st := defaultSettings()
	tab := [][]string{
		{"Mitgliedsnr.", "Name", "Umlage abweichend (€)", "Umlage (€)"},
		{"1", "Erika", "", "0"},
		{"2", "Hans", "20", "20"},
	}
	rows, _, err := parseImport(tab, true, st, nil)
	if err != nil || len(rows) != 2 {
		t.Fatalf("%v %d", err, len(rows))
	}
	if rows[0].Paechter.UmlageAbweichend != nil {
		t.Errorf("Erika: abweichende Umlage %v aus der berechneten Spalte", *rows[0].Paechter.UmlageAbweichend)
	}
	if u := rows[1].Paechter.UmlageAbweichend; u == nil || *u != 20 {
		t.Errorf("Hans: abweichende Umlage fehlt")
	}
	// eigene Liste nur mit »Umlage«: weiterhin als abweichende Umlage gelesen, wenn sie vom Standard abweicht
	rows, _, _ = parseImport([][]string{{"Mitgliedsnr.", "Name", "Umlage"}, {"3", "Ida", "12"}}, false, st, nil)
	if u := rows[0].Paechter.UmlageAbweichend; u == nil || *u != 12 {
		t.Errorf("Ida: abweichende Umlage fehlt")
	}
}

// Erstes Abrechnungsjahr wechseln: gebuchte Einsatzstunden ziehen mit; ein späteres Ändern des Einsatzes zählt nicht doppelt.
func TestStartjahrMitEinsatzstunden(t *testing.T) {
	app, h := newTestApp(t)
	p := decode[Paechter](t, do(h, "POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "1", "name": "Erika", "gartennr": "1", "gartengroesse": 300}))
	app.st.mu.Lock()
	alt := app.st.d.Settings.Jahr
	app.st.d.Termine = []Termin{{ID: "t1", Datum: fmt.Sprintf("%d-05-01", alt), Titel: "Einsatz", Art: "Arbeitseinsatz"}}
	app.st.mu.Unlock()
	if rec := do(h, "PUT", "/api/admin/termine/t1/stunden", map[string]any{"jahr": alt, "eintraege": []map[string]any{{"paechterId": p.ID, "stunden": 4}}}); rec.Code != 200 {
		t.Fatalf("Einsatz: %d %s", rec.Code, rec.Body)
	}
	neu := time.Now().Year()
	if neu == alt {
		neu = alt + 1
	}
	if rec := do(h, "POST", "/api/admin/startjahr", map[string]any{"jahr": neu}); rec.Code != 200 {
		t.Fatalf("Startjahr: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "PUT", "/api/admin/termine/t1/stunden", map[string]any{"jahr": neu, "eintraege": []map[string]any{{"paechterId": p.ID, "stunden": 4}}}); rec.Code != 200 {
		t.Fatalf("Einsatz erneut: %d %s", rec.Code, rec.Body)
	}
	app.st.mu.Lock()
	defer app.st.mu.Unlock()
	if s := app.st.d.Jahre[yearKey(neu)].Ablesungen[p.ID].Stunden; s == nil || *s != 4 {
		wert := -1.0
		if s != nil {
			wert = *s
		}
		t.Errorf("Stunden nach Jahreswechsel im Assistenten und erneutem Speichern: %g, erwartet 4", wert)
	}
}

// Drittelregelung: Eine Schätzung beim früheren Pächter zählt nach dem Wechsel nicht für den neuen.
func TestNutzungNurBeimJetzigenPaechter(t *testing.T) {
	s := &Store{d: &Data{
		Paechter:  []Paechter{{ID: "alt", Gartennr: "7", Geloescht: true}, {ID: "neu", Gartennr: "7", Name: "Neu"}},
		Nutzungen: []Nutzung{{ID: "n1", Gartennr: "7", PaechterID: "alt", Datum: "2025-06-01", Anbau: 10, Erholung: 80, Bebauung: 10}},
	}}
	z := s.nutzungUebersichtLocked()
	if len(z) != 1 || z[0].Letzte != nil || z[0].Unter {
		t.Fatalf("Schätzung des Vorgängers zählt beim neuen Pächter: %+v", z)
	}
	s.d.Nutzungen = append(s.d.Nutzungen, Nutzung{ID: "n2", Gartennr: "7", PaechterID: "neu", Datum: "2026-06-01", Anbau: 20, Erholung: 70, Bebauung: 10})
	if z := s.nutzungUebersichtLocked(); z[0].Letzte == nil || z[0].Letzte.ID != "n2" || !z[0].Unter {
		t.Fatalf("eigene Schätzung fehlt: %+v", z)
	}
}

// Einzelpreise mit mehr als 2 Nachkommastellen (Strom 0,3456 €/kWh, Pacht 0,035 €/m²) werden nicht gerundet gedruckt.
func TestFmtPreis(t *testing.T) {
	for x, want := range map[float64]string{0.3456: "0,3456 €", 0.035: "0,035 €", 2.04: "2,04 €", 0.5: "0,50 €", 3: "3,00 €", 1234.5: "1.234,50 €", 0: "0,00 €"} {
		if got := fmtPreis(x); got != want {
			t.Errorf("fmtPreis(%g) = %q, erwartet %q", x, got, want)
		}
	}
}

// Sicherung zurückspielen: Admin- und Prüfer-Passwort bleiben die heutigen (sonst gälte nach einem Passwortwechsel
// wieder das alte Passwort aus der Sicherung).
func TestWiederherstellenBehaeltPasswoerter(t *testing.T) {
	app, h := newTestApp(t)
	app.st.mu.Lock()
	app.st.d.Admin = AdminAuth{Salt: "00", Hash: "alt", Iter: 1}
	app.st.snapshotBackup("mit-altem-passwort")
	app.st.d.Admin = AdminAuth{Salt: "00", Hash: "neu", Iter: 1}
	app.st.d.PruefAuth = AdminAuth{Salt: "00", Hash: "pruef-neu", Iter: 1}
	app.st.d.AllesGeschuetzt = true
	if err := app.st.saveLocked(); err != nil {
		t.Fatal(err)
	}
	var name string
	for _, n := range app.st.sicherungsNamen() {
		if strings.Contains(n, "mit-altem-passwort") {
			name = n
		}
	}
	app.st.mu.Unlock()
	// angemeldet: Sitzung direkt anlegen (das Passwort hier ist kein echter Hash)
	app.smu.Lock()
	app.sessions["t"] = time.Now().Add(time.Hour)
	app.smu.Unlock()
	if rec := do(h, "POST", "/api/admin/sicherungen/wiederherstellen", map[string]string{"name": name}, &http.Cookie{Name: "ga_session", Value: "t"}); rec.Code != 200 {
		t.Fatalf("wiederherstellen: %d %s", rec.Code, rec.Body)
	}
	app.st.mu.Lock()
	defer app.st.mu.Unlock()
	if app.st.d.Admin.Hash != "neu" || app.st.d.PruefAuth.Hash != "pruef-neu" || !app.st.d.AllesGeschuetzt {
		t.Errorf("nach dem Zurückspielen: Admin %q, Prüfer %q, Schutz %v", app.st.d.Admin.Hash, app.st.d.PruefAuth.Hash, app.st.d.AllesGeschuetzt)
	}
}

// Arbeitseinsatz löschen und aus dem Papierkorb zurückholen: Die Eintragungen kommen mit, erneutes Speichern
// zählt die Stunden nicht doppelt.
func TestEinsatzAusPapierkorbOhneDoppelteStunden(t *testing.T) {
	app, h := newTestApp(t)
	p := decode[Paechter](t, do(h, "POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "1", "name": "Erika", "gartennr": "1", "gartengroesse": 300}))
	app.st.mu.Lock()
	jahr := app.st.d.Settings.Jahr
	app.st.d.Termine = []Termin{{ID: "t1", Datum: fmt.Sprintf("%d-05-01", jahr), Titel: "Einsatz", Art: "Arbeitseinsatz"}}
	app.st.mu.Unlock()
	speichern := func() {
		if rec := do(h, "PUT", "/api/admin/termine/t1/stunden", map[string]any{"jahr": jahr, "eintraege": []map[string]any{{"paechterId": p.ID, "stunden": 4}}}); rec.Code != 200 {
			t.Fatalf("Einsatz: %d %s", rec.Code, rec.Body)
		}
	}
	speichern()
	weg := decode[map[string]any](t, do(h, "DELETE", "/api/admin/termine/t1", nil))
	pk, _ := weg["papierkorbId"].(string)
	if rec := do(h, "POST", "/api/admin/papierkorb/"+pk+"/wiederherstellen", nil); rec.Code != 200 {
		t.Fatalf("wiederherstellen: %d %s", rec.Code, rec.Body)
	}
	speichern()
	app.st.mu.Lock()
	defer app.st.mu.Unlock()
	if s := app.st.d.Jahre[yearKey(jahr)].Ablesungen[p.ID].Stunden; s == nil || *s != 4 {
		wert := -1.0
		if s != nil {
			wert = *s
		}
		t.Errorf("Stunden nach Löschen, Wiederherstellen und erneutem Speichern: %g, erwartet 4", wert)
	}
}

// Der Wartungsplan zählte nach dem Kürzen auf 120 Zeichen die Bytes: Titel mit Umlauten wurden abgelehnt.
func TestWartungsplanTitelMitUmlauten(t *testing.T) {
	_, h := newTestApp(t)
	titel := strings.Repeat("Hecke schneiden, Wege säubern, Zäune prüfen ", 4)
	rec := do(h, "POST", "/api/admin/wartungsplan", map[string]any{"titel": titel, "ort": strings.Repeat("Gemeinschaftsfläche Süd ", 6), "monate": 6})
	if rec.Code != 200 {
		t.Fatalf("abgelehnt: %d %s", rec.Code, rec.Body)
	}
	w := decode[Wartungsaufgabe](t, rec)
	if n := len([]rune(w.Titel)); n != 120 {
		t.Fatalf("Titel hat %d Zeichen statt 120", n)
	}
}

// Die Jahresmeldung zählte den Verbandsbeitrag auch für Schlussrechnungen (Pächterwechsel), die keinen
// Mitgliedsbeitrag enthalten.
func TestJahresmeldungVerbandOhneSchlussrechnung(t *testing.T) {
	app, h := newTestApp(t)
	if rec := do(h, "POST", "/api/admin/beispieldaten", map[string]any{}); rec.Code != 200 {
		t.Fatalf("Beispieldaten: %d", rec.Code)
	}
	verband := func() float64 {
		m := decode[jahresmeldung](t, do(h, "GET", "/api/admin/jahresmeldung", nil))
		for _, z := range m.Zeilen {
			if strings.Contains(z.Angabe, "Territorialverband") {
				return z.Wert
			}
		}
		t.Fatal("Zeile Territorialverband fehlt")
		return 0
	}
	app.st.mu.Lock()
	s := app.st.d.Settings
	var alt Paechter
	for _, p := range aktivePaechter(app.st.d.Paechter) {
		if r := calculate(s, p, app.st.d.Jahre[yearKey(s.Jahr)].Ablesungen[p.ID]); r.Vollstaendig && p.AusgeschiedenAm == "" &&
			app.st.validInvoiceLocked(s.Jahr, p.ID) == nil {
			alt = p
			break
		}
	}
	ab := app.st.d.Jahre[yearKey(s.Jahr)].Ablesungen[alt.ID]
	app.st.mu.Unlock()
	if alt.ID == "" || s.Territorialverband <= 0 {
		t.Skip("keine passenden Beispieldaten")
	}
	vorher := verband()
	rec := do(h, "POST", "/api/admin/paechterwechsel", map[string]any{"altId": alt.ID, "datum": fmt.Sprintf("%d-06-01", s.Jahr),
		"wasserStand": *ab.WasserAkt, "stromStand": ab.StromAkt, "stunden": 0, "neu": map[string]any{"mitgliedsnr": "N-1", "name": "Neu"}})
	if rec.Code != 200 {
		t.Fatalf("Wechsel: %d %s", rec.Code, rec.Body)
	}
	if nachher := verband(); math.Abs(nachher-(vorher-s.Territorialverband)) > 0.001 {
		t.Fatalf("Verbandsbeitrag nach dem Wechsel %v, erwartet %v", nachher, vorher-s.Territorialverband)
	}
}
