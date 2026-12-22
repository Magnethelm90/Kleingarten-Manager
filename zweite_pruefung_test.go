package main

// Fälle aus der zweiten vollständigen Durchsicht: Jeder Test scheiterte mit dem Stand davor.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func testRechnung(id, status string, gesamt float64) *Rechnung {
	return &Rechnung{ID: id, Jahr: 2026, PaechterID: "p1", Nummer: "100-1", Version: 1, Status: status, Result: Result{Gesamt: gesamt, Vollstaendig: true}}
}

// pdfAlsText liest den Text eines PDFs in Lesereihenfolge (Zeilenumbrüche werden zu Leerzeichen).
func pdfAlsText(t *testing.T, pdf []byte) string {
	t.Helper()
	if !pdftotextDa() {
		t.Skip("pdftotext fehlt")
	}
	cmd := exec.Command("pdftotext", "-layout", "-", "-")
	cmd.Stdin = bytes.NewReader(pdf)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(string(out)), " ")
}

func mussOK(t *testing.T, rec *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	return rec
}

// demoApp: Programm mit Beispieldaten.
func demoApp(t *testing.T) (*App, http.Handler) {
	t.Helper()
	a, h := newTestApp(t)
	mussOK(t, do(h, "POST", "/api/admin/beispieldaten", nil))
	return a, h
}

// Die Lastschrift gehörte zur alten Rechnung; sie wurde neu ausgestellt und hat die Zahlung übernommen.
// Kommt das Geld zurück, muss die gültige Rechnung wieder offen sein.
func TestRuecklastschriftNachNeuausstellung(t *testing.T) {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	alt, neu := testRechnung("r1", statusErsetzt, 100), testRechnung("r2", statusGueltig, 100)
	alt.BezahltAm, neu.BezahltAm = "2026-11-02", "2026-11-02"
	st.d.Rechnungen = []*Rechnung{alt, neu}
	st.bucheLastschriftLocked(LastschriftLauf{Art: "rechnungen", Jahr: 2026, Faellig: "2026-11-02"}, LastschriftPosten{RechnungID: "r1", PaechterID: "p1", Betrag: 100}, -1)
	if o := openAmount(neu); o != 100 {
		t.Errorf("offen: %.2f statt 100", o)
	}
}

// Eine bezahlte Rechnung darf beim Neu-Ausstellen kein Guthaben werden (die Zahlung zählte sonst als Auszahlung).
func TestBezahlteRechnungWirdKeinGuthaben(t *testing.T) {
	a, h := demoApp(t)
	jahr := a.st.d.Settings.Jahr
	mussOK(t, do(h, "POST", "/api/invoices/issue", issueReq{}))
	a.st.mu.Lock()
	var r *Rechnung
	for _, x := range a.st.d.Rechnungen {
		if x.Result.Gesamt > 0 {
			r = x
			break
		}
	}
	id, pid := r.ID, r.PaechterID
	r.BezahltAm = "2026-01-20"
	ab := a.st.d.Jahre[yearKey(jahr)].Ablesungen[pid]
	ab.Abschlag = 5000 // jetzt ergäbe sich ein Guthaben
	a.st.d.Jahre[yearKey(jahr)].Ablesungen[pid] = ab
	a.st.mu.Unlock()
	rec := do(h, "POST", "/api/invoices/issue", issueReq{IDs: []string{pid}, Replace: true})
	if !strings.Contains(rec.Body.String(), "als bezahlt vermerkt") {
		t.Errorf("Ersetzen: %d %s", rec.Code, rec.Body.String())
	}
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	if g := a.st.validInvoiceLocked(jahr, pid); g == nil || g.ID != id {
		t.Error("die bezahlte Rechnung wurde ersetzt")
	}
}

func TestRatenplanNichtPerLastschrift(t *testing.T) {
	a, h := demoApp(t)
	mussOK(t, do(h, "POST", "/api/invoices/issue", issueReq{}))
	a.st.mu.Lock()
	a.st.d.Settings.IBAN = "DE02120300000000202051"
	a.st.d.Sepa.GlaeubigerID = "DE98ZZZ09999999999"
	var r *Rechnung
	for _, x := range a.st.d.Rechnungen {
		if openAmount(x) > 10 && x.Result.Gesamt > 0 {
			r = x
			break
		}
	}
	a.st.d.Mandate = append(a.st.d.Mandate, Mandat{ID: "m1", PaechterID: r.PaechterID, Referenz: "M1", Kontoinhaber: "X", IBAN: "DE02120300000000202051", Unterschrieben: time.Now().Format("2006-01-02"), Rechnungen: true})
	r.Ratenplan = []Rate{{Faellig: "2099-01-01", Betrag: openAmount(r)}}
	a.st.mu.Unlock()
	v := decode[laufVorschau](t, mussOK(t, do(h, "GET", "/api/admin/sepa/vorschau?art=rechnungen&faellig="+naechsterWerktag(5), nil)))
	if len(v.Posten) != 0 || !strings.Contains(strings.Join(v.Hinweise, " "), "Ratenzahlung vereinbart") {
		t.Errorf("Posten %d, Hinweise %v", len(v.Posten), v.Hinweise)
	}
}

func TestMahnungNichtFuerBereinigte(t *testing.T) {
	a, h := newTestApp(t)
	r := testRechnung("r1", statusGueltig, 100)
	r.Bereinigt = true
	a.st.mu.Lock()
	a.st.d.Rechnungen = []*Rechnung{r}
	a.st.mu.Unlock()
	if rec := do(h, "POST", "/api/admin/mahnung", map[string]any{"ids": []string{"r1"}}); rec.Code != 400 {
		t.Errorf("Mahnung ohne Empfänger erzeugt: %d", rec.Code)
	}
}

func TestAnfangsbestandImMinus(t *testing.T) {
	a, h := newTestApp(t)
	mussOK(t, do(h, "PUT", fmt.Sprintf("/api/admin/anfangsbestand?year=%d", a.st.d.Settings.Jahr), map[string]any{"betrag": -120.5}))
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	if j := a.st.d.Jahre[yearKey(a.st.d.Settings.Jahr)]; j.Anfangsbestand == nil || *j.Anfangsbestand != -120.5 {
		t.Errorf("Anfangsbestand: %v", j.Anfangsbestand)
	}
}

func TestGutschriftNachZahlungsziel(t *testing.T) {
	s := defaultSettings()
	r := testRechnung("r1", statusGueltig, 100)
	r.Gutschriften = []Gutschrift{{Datum: "2026-05-01", Betrag: 20, Grund: "Zähler"}}
	pdf, err := buildGutschrift(s, Paechter{Name: "Anna"}, r, 0, nil) // Zahlungsziel 15.02.2026
	if err != nil {
		t.Fatal(err)
	}
	if txt := pdfAlsText(t, pdf); !strings.Contains(txt, "umgehend") || strings.Contains(txt, "bis zum 15.02.2026") {
		t.Error("vergangenes Zahlungsziel genannt")
	}
}

// Bezahlt oder ausgeglichen: Die E-Mail darf nicht noch einmal zur Überweisung auffordern.
func TestRechnungsMailWennBezahlt(t *testing.T) {
	r := testRechnung("r1", statusGueltig, 100)
	r.Settings = defaultSettings()
	r.BezahltAm = "2026-02-01"
	if _, txt := rechnungsMail(r, nil); strings.Contains(txt, r.Settings.IBAN) || !strings.Contains(txt, "bereits ausgeglichen") {
		t.Errorf("Mail zur bezahlten Rechnung:\n%s", txt)
	}
	r.BezahltAm = ""
	if _, txt := rechnungsMail(r, nil); !strings.Contains(txt, r.Settings.IBAN) {
		t.Errorf("Mail zur offenen Rechnung ohne Konto:\n%s", txt)
	}
}

// Zwei gleiche Zahlungen am selben Tag sind zwei Zahlungen; »S« hinter dem Betrag ist eine Abbuchung.
func TestKontoauszugGleicheUndSoll(t *testing.T) {
	csv := "Buchungstag;Name;Verwendungszweck;Betrag;Soll/Haben\n01.03.2026;Anna;Garten 1;20,00;H\n01.03.2026;Anna;Garten 1;20,00;H\n02.03.2026;Stadtwerke;Strom;99,00;S\n"
	l, _, err := parseKontoCSV([]byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	pruefsummen := map[string]bool{}
	for _, b := range l {
		pruefsummen[b.Fingerprint] = true
		if b.Name == "Stadtwerke" && b.Betrag > 0 {
			t.Errorf("Abbuchung als Eingang gelesen: %+v", b)
		}
	}
	if n := len(pruefsummen); n != len(l) {
		t.Errorf("%d Buchungen, aber %d verschiedene", len(l), n)
	}
}

func TestSchlussrechnungNachZahlungsziel(t *testing.T) {
	s := defaultSettings() // Zahlungsziel 15.02.2026
	jetzt := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	if neu := schlussSettings(s, Ablesung{Schluss: "2026-08-20"}, jetzt); neu.Zahlungsziel <= "2026-09-01" {
		t.Errorf("schon beim Ausstellen überfällig: %s", neu.Zahlungsziel)
	}
}

func TestMitgliedsnummerImZweck(t *testing.T) {
	for zweck, soll := range map[string]string{"Mitglied12 Rechnung": "12", "Mitgliedsnr12": "12", "Mitglieds-Nr. 0012": "12", "MITGLIEDSNUMMER: 345": "345", "Garten 5": ""} {
		if got := mitgliedsnrAusZweck(zweck); got != soll {
			t.Errorf("%q: %q statt %q", zweck, got, soll)
		}
	}
}

func TestWechselUndVergabeMitTippfehler(t *testing.T) {
	_, h := newTestApp(t)
	req := wechselReqFuer(wechselAnlegen(t, h))
	req["neu"].(map[string]any)["mitgliedsnr"] = "7a"
	req["datum"] = "2205-06-15"
	if rec := do(h, "POST", "/api/admin/paechterwechsel", req); rec.Code != 400 {
		t.Errorf("Übergabe im Jahr 2205 angenommen: %d", rec.Code)
	}
	// »a1« ist derselbe Garten wie »A1«
	mussOK(t, do(h, "POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "50", "name": "Anna", "gartennr": "A1", "gartengroesse": 100}))
	b := decode[Bewerber](t, do(h, "POST", "/api/admin/warteliste", map[string]any{"name": "Neu", "seit": "2024-01-10"}))
	rec := do(h, "POST", "/api/admin/warteliste/"+b.ID+"/vergeben", map[string]any{"gartennr": "a1", "mitgliedsnr": "51", "gartengroesse": 100})
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "ist an Anna verpachtet") {
		t.Errorf("belegter Garten: %d %s", rec.Code, rec.Body.String())
	}
}

// Haushalt: Die Einnahmen aus Rechnungen müssen zusammen den berechneten Betrag ergeben.
func TestHaushaltEinnahmenVollstaendig(t *testing.T) {
	a, _ := demoApp(t)
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	jahr := a.st.d.Settings.Jahr
	ein, _, _ := a.st.haushaltIstLocked(jahr)
	v, _ := a.st.viewLocked(jahr)
	k := a.st.kassenberichtLocked(v)
	summe := 0.0
	for _, x := range ein {
		summe += x
	}
	if soll := k.Summen.Gesamt + k.Abschlag + k.Spenden; round2(summe-soll) != 0 {
		t.Errorf("Einnahmen %.2f statt %.2f: %v", summe, soll, ein)
	}
}

func TestBeendeteVertraege(t *testing.T) {
	a, h := newTestApp(t)
	jahr := time.Now().Year()
	a.st.mu.Lock()
	a.st.d.Vertraege = []Vertrag{
		{ID: "1", Bezeichnung: "Altvertrag", Beginn: "2015-01-01", Ende: "2016-12-31", Kosten: 100, Turnus: "jährlich"},
		{ID: "2", Bezeichnung: "Haftpflicht", Beginn: "2015-01-01", Ende: "2016-12-31", Verlaengert: 12, FristMonate: 3, Kosten: 50, Turnus: "jährlich"},
	}
	d := a.st.uebergabeLocked(time.Now())
	a.st.mu.Unlock()
	res := decode[struct {
		Summe float64 `json:"jaehrlich"`
	}](t, do(h, "GET", "/api/admin/vertraege", nil))
	if res.Summe != 50 {
		t.Errorf("Jahreskosten %.2f statt 50", res.Summe)
	}
	if len(d.Vertraege) != 1 || d.Vertraege[0][0] != "Haftpflicht" || !strings.Contains(d.Vertraege[0][1], fmt.Sprint(jahr)) {
		t.Errorf("Vereinsakte: %v", d.Vertraege)
	}
}

func TestImportUmlageUndLeseWarnungen(t *testing.T) {
	st := defaultSettings()
	tab := [][]string{{"Mitgliedsnr", "Name", "Umlage"}, {"1", "Anna", "20"}, {"2", "Bernd", ""}, {"3", "Carl", "zwanzig"}, {"4", "Dora", "35"}}
	rows, _, err := parseImport(tab, false, st, nil)
	if err != nil || len(rows) != 4 {
		t.Fatalf("%v, %d Zeilen", err, len(rows))
	}
	hatUmlage := func(r ImportRow) bool {
		return slices.ContainsFunc(r.Felder, func(f string) bool { return strings.Contains(f, "Umlage") })
	}
	if !hatUmlage(rows[0]) || hatUmlage(rows[1]) || hatUmlage(rows[2]) || !hatUmlage(rows[3]) {
		t.Errorf("Felder: %v | %v | %v | %v", rows[0].Felder, rows[1].Felder, rows[2].Felder, rows[3].Felder)
	}
	if !strings.Contains(strings.Join(rows[2].Warnungen, " "), "Umlage") {
		t.Errorf("unlesbare Umlage nicht gemeldet: %v", rows[2].Warnungen)
	}
}

func TestCSVMitTitelzeile(t *testing.T) {
	l, err := parseCSV([]byte("Pächterliste, Stand 1.3., für den Vorstand\n\nMitgliedsnr;Name;Garten\n1;Anna;5\n"))
	if err != nil {
		t.Fatal(err)
	}
	if last := l[len(l)-1]; len(last) != 3 || last[1] != "Anna" {
		t.Errorf("falsches Trennzeichen: %q", last)
	}
}

func TestSpendeUndTermineImAbgleich(t *testing.T) {
	a, _ := newTestApp(t)
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	a.st.d.Termine = []Termin{{ID: "x", Datum: "2026-08-01", Titel: "Fest", Art: "Fest"}}
	jahr := a.st.d.Settings.Jahr
	in := abgleichDatei{Termine: []Termin{{ID: "y", Datum: "2026-02-01", Titel: "Sitzung", Art: "Vorstand"}},
		Spenden: []Spende{{ID: "s1", Datum: fmt.Sprintf("%d-03-01", jahr), Jahr: jahr, Betrag: 50, Name: fristAbgelaufenText, Bereinigt: true}}}
	a.st.abgleichLocked(in, true)
	if len(a.st.d.Termine) != 2 || a.st.d.Termine[0].ID != "y" {
		t.Errorf("Termine nicht nach Datum sortiert: %+v", a.st.d.Termine)
	}
	if len(a.st.d.Spenden) != 0 {
		t.Errorf("bereinigte Spende übernommen: %+v", a.st.d.Spenden)
	}
}

// Wer inzwischen ausgeschieden ist, steht nicht in der Stundenliste; seine Stunden dürfen beim Speichern nicht verschwinden.
func TestEinsatzstundenAusgeschiedener(t *testing.T) {
	a, h := demoApp(t)
	st := decode[stateResp](t, do(h, "GET", "/api/state", nil))
	var einsatz string
	for _, x := range st.Termine {
		if x.Art == "Arbeitseinsatz" {
			einsatz = x.ID
			break
		}
	}
	p1, p2, jahr := st.Paechter[0].ID, st.Paechter[1].ID, st.CurrentYear
	pfad := "/api/admin/termine/" + einsatz + "/stunden"
	mussOK(t, do(h, "PUT", pfad, map[string]any{"jahr": jahr, "eintraege": []map[string]any{{"paechterId": p1, "stunden": 4}, {"paechterId": p2, "stunden": 4}}}))
	a.st.mu.Lock()
	vorher := *a.st.d.Jahre[yearKey(jahr)].Ablesungen[p1].Stunden
	a.st.d.Paechter[0].AusgeschiedenAm = "2026-01-01"
	a.st.mu.Unlock()
	mussOK(t, do(h, "PUT", pfad, map[string]any{"jahr": jahr, "eintraege": []map[string]any{{"paechterId": p2, "stunden": 5}}}))
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	if s := *a.st.d.Jahre[yearKey(jahr)].Ablesungen[p1].Stunden; s != vorher || len(a.st.d.Einsatzstunden) != 2 {
		t.Errorf("Stunden %v statt %v, %d Einträge", s, vorher, len(a.st.d.Einsatzstunden))
	}
}

// Durchsichtige Stellen eines PNG wurden im JPEG schwarz.
func TestDurchsichtigesBildWirdWeiss(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	img.Set(5, 5, color.NRGBA{200, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	hell := func(was string, x image.Image) {
		if r, _, _, _ := x.At(100, 100).RGBA(); r>>8 < 250 {
			t.Errorf("%s: durchsichtig wurde Helligkeit %d", was, r>>8)
		}
	}
	foto, err := fotoVerarbeiten(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	f, err := jpeg.Decode(bytes.NewReader(foto))
	if err != nil {
		t.Fatal(err)
	}
	hell("Mängelfoto", f)
	karte, _ := verkleinern(img, 1000)
	hell("Lageplan", karte)
}

func TestSitzungVerlegtUndBeschlusstext(t *testing.T) {
	a, h := newTestApp(t)
	tm := decode[Termin](t, mussOK(t, do(h, "POST", "/api/admin/termine", map[string]any{"datum": "2026-03-10", "titel": "Vorstandssitzung", "art": "Vorstand"})))
	prot := map[string]any{"gremium": "Vorstand", "punkte": []map[string]any{{"titel": "Mäher", "beschluss": map[string]any{"titel": "Mäher kaufen", "ja": 3}}}}
	mussOK(t, do(h, "PUT", "/api/admin/termine/"+tm.ID+"/protokoll", prot))
	a.st.mu.Lock()
	b := a.st.d.Beschluesse[0]
	b.Text = "Bis 400 €."
	a.st.d.Beschluesse[0] = b
	prot2 := a.st.d.Sitzungen[tm.ID]
	a.st.mu.Unlock()
	mussOK(t, do(h, "PUT", "/api/admin/termine/"+tm.ID+"/protokoll", prot2))
	tm.Datum = "2027-01-12"
	mussOK(t, do(h, "PUT", "/api/admin/termine/"+tm.ID, tm))
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	if len(a.st.d.Beschluesse) != 1 {
		t.Fatalf("%d Beschlüsse", len(a.st.d.Beschluesse))
	}
	if b := a.st.d.Beschluesse[0]; b.Text != "Bis 400 €." || b.Datum != "2027-01-12" || !strings.Contains(b.Nummer, "2027") {
		t.Errorf("Beschluss: %+v", b)
	}
	if d := a.st.d.Sitzungen[tm.ID].Datum; d != "2027-01-12" {
		t.Errorf("Protokoll vom %s", d)
	}
}

func TestEichfristOhneStrom(t *testing.T) {
	a, _ := newTestApp(t)
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	a.st.d.Paechter = []Paechter{{ID: "1", Name: "Anna", Gartennr: "1", StromzaehlerNr: "S1", StromEichjahr: 2000, OhneStrom: true}}
	if l := a.st.eichungLocked(2026); len(l) != 0 {
		t.Errorf("Stromzähler ohne Stromanschluss: %+v", l)
	}
}

func TestAngebotOhneAltenBesichtigungstermin(t *testing.T) {
	b := Bewerber{Name: "Emma", BesichtigungAm: "2026-04-01", BesichtigungUm: "17:30", BesichtigungGarten: "11"}
	for _, f := range []struct {
		garten, datum string
		soll          bool
	}{{"11", "2026-03-20", true}, {"11", "2026-05-01", false}, {"12", "2026-03-20", false}} {
		pdf, err := buildWartelistenBrief(defaultSettings(), b, "angebot", f.garten, f.datum)
		if err != nil {
			t.Fatal(err)
		}
		if da := strings.Contains(pdfAlsText(t, pdf), "17:30"); da != f.soll {
			t.Errorf("Garten %s am %s: Termin genannt = %v", f.garten, f.datum, da)
		}
	}
}

func TestWahlMehrereKandidatenOhneNein(t *testing.T) {
	_, h := newTestApp(t)
	res := decode[struct {
		Ok        bool   `json:"ok"`
		Protokoll string `json:"protokoll"`
	}](t, mussOK(t, do(h, "POST", "/api/admin/wahl", map[string]any{"amt": "Vorsitz", "datum": "2026-03-01", "gremium": "Mitgliederversammlung",
		"kandidaten": []map[string]any{{"name": "Anna", "stimmen": 10}, {"name": "Bernd", "stimmen": 8}}, "nein": 30, "absolut": true})))
	if !res.Ok {
		t.Errorf("Nein-Stimmen trotz mehrerer Kandidaten: %s", res.Protokoll)
	}
}

// Ein Guthaben des Pächters ist keine Einnahme: Es zählt in der Jahresabrechnung negativ. Teilzahlungen zählen als bezahlt.
func TestJahresabrechnungGuthabenUndTeilzahlung(t *testing.T) {
	a, h := demoApp(t)
	mussOK(t, do(h, "POST", "/api/invoices/issue", issueReq{}))
	a.st.mu.Lock()
	jahr := a.st.d.Settings.Jahr
	guthaben, teil := a.st.d.Rechnungen[0], a.st.d.Rechnungen[1]
	guthaben.Result.Gesamt, teil.Result.Gesamt = -30, 100
	bezahlt := 60.0
	teil.BezahltAm, teil.BezahltBetrag = "2026-02-01", &bezahlt
	a.st.d.Rechnungen = []*Rechnung{guthaben, teil}
	a.st.mu.Unlock()
	pdf, _, err := a.jahresabrechnungPDF(httptest.NewRequest("GET", fmt.Sprintf("/?year=%d", jahr), nil))
	if err != nil {
		t.Fatal(err)
	}
	txt := pdfAlsText(t, pdf)
	for _, s := range []string{"70,00", "60,00", "10,00", "teilweise", "auszuzahlen"} {
		if !strings.Contains(txt, s) {
			t.Errorf("»%s« fehlt: %s", s, txt)
		}
	}
	if strings.Contains(txt, "130,00") {
		t.Errorf("Guthaben als Forderung gezählt: %s", txt)
	}
}

func TestStatistikOhneGuthaben(t *testing.T) {
	a, _ := newTestApp(t)
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	bezahlt := testRechnung("a", statusGueltig, 100)
	bezahlt.BezahltAm = "2026-02-01"
	a.st.d.Rechnungen = []*Rechnung{bezahlt, testRechnung("b", statusGueltig, -20)}
	if z := a.st.statistikLocked().Zahlung; len(z) != 1 || z[0].Anzahl != 1 || z[0].Quote != 100 {
		t.Errorf("Zahlungsmoral: %+v", z)
	}
}

// Beispieldaten überschreiben Vereinsinfo, Gemeinnützigkeit und Leitungen: nur in wirklich leere Bestände laden.
func TestBeispieldatenUeberschreibenNichts(t *testing.T) {
	for was, setze := range map[string]func(d *Data){
		"Vereinsinfo":       func(d *Data) { d.Vereinsinfo.Ansprechpartner = "Erika" },
		"Gemeinnützigkeit":  func(d *Data) { d.Gemeinnuetzigkeit.Zweck = "der Kleingärtnerei" },
		"Leitungen":         func(d *Data) { d.LageKarte.Leitungen = []LageLinie{{Art: "wasser"}} },
		"Kassenbuchvorlage": func(d *Data) { d.KassenVorlagen = []KassenVorlage{{ID: "1", Beschreibung: "Porto"}} },
		"Barkasse": func(d *Data) {
			d.Jahre[yearKey(d.Settings.Jahr)].Barkasse = []Barbuchung{{ID: "1", Text: "Kaffee", Betrag: -5}}
		},
	} {
		a, h := newTestApp(t)
		a.st.mu.Lock()
		setze(a.st.d)
		a.st.mu.Unlock()
		if rec := do(h, "POST", "/api/admin/beispieldaten", nil); rec.Code != 400 {
			t.Errorf("%s: Beispieldaten trotzdem geladen (%d)", was, rec.Code)
		}
	}
}

func TestBeispieldatenEntfernenBehaeltSchutz(t *testing.T) {
	a, h := demoApp(t)
	mussOK(t, doMultipart(h, "/api/admin/lageplan/bild", "plan.png", testBild(t, 400, 300, false)))
	do(h, "POST", "/api/admin/password", map[string]string{"new": "geheim123"})
	c := do(h, "POST", "/api/admin/login", map[string]string{"password": "geheim123"}).Result().Cookies()[0]
	a.st.mu.Lock()
	a.st.d.AllesGeschuetzt = true
	bild := filepath.Join(a.st.dir, karteOrdner, a.st.d.LageKarte.Bild)
	a.st.mu.Unlock()
	mussOK(t, do(h, "DELETE", "/api/admin/beispieldaten", nil, c))
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	if !a.st.d.AllesGeschuetzt {
		t.Error("»Alles nur mit Anmeldung« ging verloren")
	}
	if _, err := os.Stat(bild); !os.IsNotExist(err) {
		t.Errorf("Lageplan-Bild blieb liegen: %v", err)
	}
}

func TestWartungsplanLetzteNichtAusEingabe(t *testing.T) {
	_, h := newTestApp(t)
	w := decode[Wartungsaufgabe](t, mussOK(t, do(h, "POST", "/api/admin/wartungsplan", map[string]any{"titel": "Hecke", "monate": 6, "letzte": "2020-01-01"})))
	if w.Letzte != "" {
		t.Errorf("Letzte aus der Eingabe übernommen: %s", w.Letzte)
	}
}

// Der Papierkorb kürzt sich nicht mehr beim Löschen (die Dateien wären bei einem Speicherfehler schon weg), sondern beim Aufräumen.
func TestPapierkorbKuerztBeimAufraeumen(t *testing.T) {
	a, _ := newTestApp(t)
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	heute := time.Now().Format("2006-01-02")
	for i := 0; i < papierkorbMax+3; i++ {
		a.st.d.Papierkorb = append(a.st.d.Papierkorb, PapierkorbEintrag{ID: fmt.Sprint(i), Art: "termin", GeloeschtAm: heute, Daten: json.RawMessage("{}")})
	}
	a.st.papierkorbAufraeumenLocked(time.Now())
	if n := len(a.st.d.Papierkorb); n != papierkorbMax || a.st.d.Papierkorb[0].ID != "3" {
		t.Errorf("%d Einträge, erster %s", n, a.st.d.Papierkorb[0].ID)
	}
}

// Andere Programme schreiben Zellen ohne Adresse und lassen leere Zeilen weg.
func TestXLSXLeereZellenUndZeilen(t *testing.T) {
	raw, err := writeXLSX("T", []float64{10}, [][]xCell{{{"x", stNormal}}})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	zelle := func(s string) string { return `<c t="inlineStr"><is><t>` + s + `</t></is></c>` }
	blatt := `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1">` + zelle("Mitgliedsnr") + zelle("Name") + zelle("Garten") +
		`</row><row r="3">` + zelle("1") + `<c/>` + zelle("5") + `</row></sheetData></worksheet>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(f.Name, "worksheets/") {
			_, _ = w.Write([]byte(blatt))
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(w, r)
		_ = r.Close()
	}
	_ = zw.Close()
	l, err := readXLSX(buf.Bytes(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 3 || len(l[2]) != 3 || l[2][0] != "1" || l[2][2] != "5" {
		t.Errorf("%q", l)
	}
}

func TestVorauszahlungGehoertZumSollMonat(t *testing.T) {
	a, _ := newTestApp(t)
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	a.st.d.Sepa.Faelligkeitstag = 28
	// 28.02.2026 ist ein Samstag: eingezogen wird am Montag, 02.03. – für Februar
	a.st.d.Lastschriften = []LastschriftLauf{{Art: "vorauszahlung", Faellig: "2026-03-02"}}
	feb, mar := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if !a.st.vorauszahlungEingezogenLocked(feb) || a.st.vorauszahlungEingezogenLocked(mar) {
		t.Error("Lauf vom 02.03. gehört zum Februar und darf den März nicht sperren")
	}
}

func TestGutschriftGrundBeiLoeschung(t *testing.T) {
	r := testRechnung("r1", statusGueltig, 100)
	r.Gutschriften = []Gutschrift{{Datum: "2026-05-01", Betrag: 20, Grund: "Anna war krank"}}
	d := &Data{Rechnungen: []*Rechnung{r}}
	d.entfernePerson("p1")
	if r.Gutschriften[0].Grund != geloeschtText {
		t.Errorf("Grund nach der Löschung: %q", r.Gutschriften[0].Grund)
	}
}

// Eine Rechnung über 0 € ist kein Guthaben, das »überwiesen« wird.
func TestRechnungUeberNull(t *testing.T) {
	s, p, a := rechnungFixture()
	a.Abschlag += calculate(s, p, a).Gesamt // genau vorausbezahlt
	r := calculate(s, p, a)
	if r.Gesamt != 0 {
		t.Fatalf("Gesamt %.2f statt 0", r.Gesamt)
	}
	pdf, err := buildInvoice(s, p, a, r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if txt := pdfAlsText(t, pdf); !strings.Contains(txt, "Rechnung ist ausgeglichen") {
		t.Errorf("Hinweis »ausgeglichen« fehlt: %s", txt)
	}
}

// Auch abgelaufene Spenden und Lastschrift-Läufe zählen zu den Unterlagen, die bereinigt werden können.
func TestDatenschutzInfoZaehltSpendenUndLaeufe(t *testing.T) {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	vor := st.datenschutzInfoLocked(2040).FaelligJahre
	st.d.Spenden = []Spende{{ID: "a", Datum: "2026-05-01"}, {ID: "b", Datum: "2026-05-01", BestaetigtAm: "2030-01-01"}}
	st.d.Lastschriften = []LastschriftLauf{{ID: "l", Faellig: "2026-05-04"}}
	if n := st.datenschutzInfoLocked(2040).FaelligJahre - vor; n != 2 {
		t.Errorf("%d statt 2", n)
	}
}

// Die Auskunft über Mitglied 5-20 darf keine Protokollzeilen von Mitglied 15-20 enthalten.
func TestAuskunftNurEigeneMitgliedsnummer(t *testing.T) {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st.d.Paechter = []Paechter{{ID: "p1", Mitgliedsnr: "5-20", Name: "Erika Muster"}}
	st.d.AuditLog = []AuditEntry{{Aktion: "Pächter 15-20 Meier geändert"}, {Aktion: "Pächter 5-20 (alter Name) geändert"}}
	a, ok := st.auskunftLocked("p1")
	if !ok || len(a.Protokoll) != 1 || !strings.Contains(a.Protokoll[0].Aktion, " 5-20 ") {
		t.Errorf("%v", a.Protokoll)
	}
}

// Wer den Garten im Juli übernommen hat, schuldet keine Raten für Januar bis Juni.
func TestVorauszahlungAbUebergabe(t *testing.T) {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	j := st.d.Settings.Jahr
	st.d.Paechter = []Paechter{{ID: "p1", Gartennr: "1", Name: "Erika Muster"}}
	st.d.VorauszahlungSoll = map[string]float64{"p1": 20}
	st.d.GartenHistorie = []GartenEintrag{{Gartennr: "1", PaechterID: "p1", Seit: fmt.Sprintf("%d-07-01", j), Vergeben: true}}
	z := st.vzAnsichtLocked(j, time.Date(j, 12, 31, 12, 0, 0, 0, time.Local)).Zeilen[0]
	if z.Faellig != 120 || z.Monate[5] != -1 || z.Monate[6] != 0 {
		t.Errorf("fällig %.2f, Monate %v", z.Faellig, z.Monate)
	}
}

// Eine Spende aus einem abgeschlossenen Jahr lässt sich berichtigen und bleibt in ihrem Kassenbericht.
func TestSpendeImAbgeschlossenenJahr(t *testing.T) {
	a, h := newTestApp(t)
	j := a.st.d.Settings.Jahr
	sp := map[string]any{"datum": fmt.Sprintf("%d-03-01", j), "jahr": j, "betrag": 50, "name": "Erika Muster", "strasse": "Weg 1", "plzOrt": "12345 Ort"}
	mussOK(t, do(h, "POST", "/api/admin/spenden", sp))
	id := a.st.d.Spenden[0].ID
	mussOK(t, do(h, "POST", "/api/admin/jahreswechsel", nil))
	sp["strasse"] = "Weg 2"
	mussOK(t, do(h, "PUT", "/api/admin/spenden/"+id, sp))
	if x := a.st.d.Spenden[0]; x.Jahr != j || x.Strasse != "Weg 2" {
		t.Errorf("%+v", x)
	}
	mussOK(t, do(h, "POST", "/api/admin/spenden", sp))
	if x := a.st.d.Spenden[1]; x.Jahr != j+1 {
		t.Errorf("neue Spende im abgeschlossenen Jahr %d gebucht", x.Jahr)
	}
}
