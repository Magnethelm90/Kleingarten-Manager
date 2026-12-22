package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func tagIn(n int) string { return time.Now().AddDate(0, 0, n).Format("2006-01-02") }

// Nach dem Jahreswechsel berichtet die Versammlung über das abgeschlossene Vorjahr, nicht über das laufende.
func TestVersammlungBerichtetUeberVorjahr(t *testing.T) {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	setze := func(laufend int, jahre ...int) {
		st.d.Settings.Jahr = laufend
		st.d.Jahre = map[string]*Jahr{}
		for _, j := range jahre {
			st.d.Jahre[yearKey(j)] = &Jahr{Abgeschlossen: j < laufend}
		}
		st.d.Kassenpruefungen = map[string]Kassenpruefung{}
	}
	pruefe := func(was, datum string, soll int) {
		t.Helper()
		if ist := st.berichtsjahrLocked(Termin{Datum: datum}); ist != soll {
			t.Errorf("%s: %d statt %d", was, ist, soll)
		}
	}
	setze(2026, 2025, 2026)
	pruefe("nach dem Jahreswechsel", "2026-03-14", 2025)
	pruefe("Termin im Folgejahr", "2027-02-01", 2026)
	pruefe("vor dem ersten Jahr", "2024-02-01", 2026)
	pruefe("kaputtes Datum", "", 2026)
	st.d.Kassenpruefungen["2026"] = Kassenpruefung{Ergebnis: "ohne"}
	pruefe("Kasse des laufenden Jahres schon geprüft", "2026-12-20", 2026)
	setze(2025, 2025)
	pruefe("vor dem Jahreswechsel", "2026-03-14", 2025)
	pruefe("erstes Jahr", "2025-06-01", 2025)
}

func TestVersammlungspaketNachJahreswechsel(t *testing.T) {
	a, h := newTestApp(t)
	mussOK(t, do(h, "POST", "/api/admin/paechter", map[string]any{"mitgliedsnr": "1", "name": "Anna Paket", "gartennr": "1", "gartengroesse": 100}))
	alt := a.st.d.Settings.Jahr
	a.st.d.Kassenpruefungen = map[string]Kassenpruefung{yearKey(alt): {Ergebnis: "ohne"}}
	mussOK(t, do(h, "POST", "/api/admin/jahreswechsel", nil))
	v := decode[Termin](t, mussOK(t, do(h, "POST", "/api/admin/termine", map[string]any{"datum": fmt.Sprintf("%d-03-14", alt+1), "titel": "JHV", "art": "Versammlung"})))
	b := mussOK(t, do(h, "GET", "/api/admin/termine/"+v.ID+"/paket", nil)).Body.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 5 { // mit dem Prüfbericht des Vorjahres
		t.Errorf("%d Dateien", len(zr.File))
	}
	gefunden := false
	for _, f := range zr.File {
		if !strings.Contains(strings.ToLower(f.Name), "jahresbericht") {
			continue
		}
		r, _ := f.Open()
		raw, _ := io.ReadAll(r)
		_ = r.Close()
		gefunden = true
		if txt := pdfAlsText(t, raw); !strings.Contains(txt, fmt.Sprintf("Jahresbericht %d", alt)) {
			t.Errorf("Jahresbericht nicht über %d: %.200s", alt, txt)
		}
	}
	if !gefunden {
		t.Error("kein Jahresbericht im Paket")
	}
}

func TestFaelligerBetrag(t *testing.T) {
	r := testRechnung("r1", statusGueltig, 300)
	r.Ratenplan = []Rate{{"2026-03-01", 100}, {"2026-04-01", 100}, {"2026-05-01", 100}}
	pruefe := func(heute string, betrag float64, raten int) {
		t.Helper()
		if b, n := faelligerBetrag(r, heute), ueberfaelligeRaten(r, heute); b != betrag || n != raten {
			t.Errorf("%s: %.2f € in %d Raten statt %.2f in %d", heute, b, n, betrag, raten)
		}
	}
	pruefe("2026-03-01", 0, 0) // am Tag selbst noch nicht überfällig
	pruefe("2026-03-02", 100, 1)
	pruefe("2026-04-02", 200, 2)
	pruefe("2026-06-01", 300, 3)
	b := 130.0
	r.BezahltAm, r.BezahltBetrag = "2026-03-20", &b
	pruefe("2026-03-25", 0, 0)
	pruefe("2026-04-02", 70, 1)
	r.Gutschriften = []Gutschrift{{Betrag: 150}} // offen sind nur noch 20
	pruefe("2026-04-02", 20, 1)
	if r.Ratenplan = nil; faelligerBetrag(r, "2026-01-01") != 20 {
		t.Error("ohne Plan zählt der offene Betrag")
	}
}

// Bei Ratenzahlung wird nur gemahnt, was schon fällig war.
func TestMahnungNurFaelligeRaten(t *testing.T) {
	a, h := demoApp(t)
	mussOK(t, do(h, "POST", "/api/invoices/issue", issueReq{}))
	var r *Rechnung
	for _, x := range a.st.d.Rechnungen {
		if x.Status == statusGueltig && x.Result.Gesamt > 100 && openAmount(x) == x.Result.Gesamt {
			r = x
			break
		}
	}
	if r == nil {
		t.Fatal("keine offene Rechnung")
	}
	rest := round2(r.Result.Gesamt - 50)
	r.Ratenplan = []Rate{{tagIn(5), 50}, {tagIn(40), rest}}
	rec := do(h, "POST", "/api/admin/mahnung", map[string]any{"ids": []string{r.ID}, "frist": tagIn(14), "vermerken": true})
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "Ratenplan") || len(r.Mahnungen) != 0 {
		t.Errorf("gemahnt, obwohl keine Rate überfällig ist: %d", rec.Code)
	}
	r.Ratenplan[0].Faellig = tagIn(-5)
	pdf := mussOK(t, do(h, "POST", "/api/admin/mahnung", map[string]any{"ids": []string{r.ID}, "frist": tagIn(14)})).Body.Bytes()
	txt := pdfAlsText(t, pdf)
	for _, soll := range []string{"Überfälliger Betrag: 50,00", "Bitte den überfälligen Betrag von 50,00", "weiteren Raten über zusammen " + fmtEUR(rest)} {
		if !strings.Contains(txt, soll) {
			t.Errorf("%q fehlt: %s", soll, txt)
		}
	}
	if strings.Contains(txt, "offenen Betrag von") {
		t.Error("fordert den ganzen Rest")
	}
}

// Mahnung und Gutschrift gehen an die heutige Anschrift, die Rechnung bleibt wie ausgestellt.
func TestBriefeAnAktuelleAnschrift(t *testing.T) {
	a, h := demoApp(t)
	mussOK(t, do(h, "POST", "/api/invoices/issue", issueReq{}))
	var r *Rechnung
	for _, x := range a.st.d.Rechnungen {
		if x.Status == statusGueltig && x.Result.Gesamt > 100 && openAmount(x) > 50 {
			r = x
			break
		}
	}
	mussOK(t, do(h, "POST", "/api/admin/rechnungen/"+r.ID+"/gutschrift", map[string]any{"betrag": 5, "grund": "Test", "datum": tagIn(0)}))
	for i := range a.st.d.Paechter {
		if p := &a.st.d.Paechter[i]; p.ID == r.PaechterID {
			p.Strasse, p.PLZOrt, p.Mitgliedsnr = "Umzugsallee 7", "54321 Neustadt", "999-neu"
		}
	}
	alt := r.Paechter.Strasse
	mahnung := pdfAlsText(t, mussOK(t, do(h, "POST", "/api/admin/mahnung", map[string]any{"ids": []string{r.ID}, "frist": tagIn(14)})).Body.Bytes())
	gutschrift := pdfAlsText(t, mussOK(t, do(h, "GET", "/api/admin/rechnungen/"+r.ID+"/gutschrift", nil)).Body.Bytes())
	for was, txt := range map[string]string{"Mahnung": mahnung, "Gutschrift": gutschrift} {
		if !strings.Contains(txt, "Umzugsallee 7") || !strings.Contains(txt, "54321 Neustadt") || strings.Contains(txt, alt) {
			t.Errorf("%s nicht an die neue Anschrift: %s", was, txt)
		}
		if !strings.Contains(txt, r.Nummer) || strings.Contains(txt, "999-neu") {
			t.Errorf("%s: Rechnungsnummer verändert", was)
		}
	}
	rechnung := pdfAlsText(t, mussOK(t, do(h, "GET", "/api/archive/"+r.ID+".pdf", nil)).Body.Bytes())
	if !strings.Contains(rechnung, alt) || strings.Contains(rechnung, "Umzugsallee") {
		t.Error("die Rechnung selbst darf sich nicht ändern")
	}
	// keine Anschrift mehr gespeichert: die alte bleibt
	for i := range a.st.d.Paechter {
		if p := &a.st.d.Paechter[i]; p.ID == r.PaechterID {
			p.Strasse, p.PLZOrt = "", ""
		}
	}
	if p := a.st.mitAktuellerAnschriftLocked(r); p.Strasse != alt {
		t.Errorf("Anschrift verloren: %q", p.Strasse)
	}
}

// Mit gültigem Mandat kündigt die Rechnung den Einzug an, statt um eine Überweisung zu bitten.
func TestRechnungMitLastschrift(t *testing.T) {
	a, h := demoApp(t)
	a.st.d.Sepa.GlaeubigerID = "DE98ZZZ09999999999"
	a.st.d.Settings.IBAN = "DE89370400440532013000"
	jahr := a.st.d.Settings.Jahr
	a.st.d.Mandate = nil
	n := 0
	var mit string
	for _, p := range a.st.d.Paechter {
		if res := calculate(a.st.d.Settings, p, a.st.d.Jahre[yearKey(jahr)].Ablesungen[p.ID]); res.Vollstaendig && res.Gesamt > 50 && !p.Geloescht && p.AusgeschiedenAm == "" && a.st.validInvoiceLocked(jahr, p.ID) == nil {
			if n++; n == 1 {
				mit = p.ID
				a.st.d.Mandate = []Mandat{{ID: "m1", PaechterID: p.ID, Referenz: "M-7", Kontoinhaber: p.Name, IBAN: "DE02120300000000202051", Unterschrieben: tagIn(-10), Rechnungen: true}}
			}
		}
	}
	if n < 2 {
		t.Fatalf("nur %d passende Pächter", n)
	}
	vorschau := pdfAlsText(t, mussOK(t, do(h, "GET", fmt.Sprintf("/api/invoice/%s.pdf?year=%d", mit, jahr), nil)).Body.Bytes())
	mussOK(t, do(h, "POST", "/api/invoices/issue", issueReq{}))
	r := a.st.validInvoiceLocked(jahr, mit)
	if r == nil || r.Einzug == nil || r.Einzug.Konto != "2051" || r.Einzug.Am == "" {
		t.Fatalf("kein Einzug vermerkt: %+v", r)
	}
	archiv := pdfAlsText(t, mussOK(t, do(h, "GET", "/api/archive/"+r.ID+".pdf", nil)).Body.Bytes())
	for was, txt := range map[string]string{"Vorschau": vorschau, "Rechnung": archiv} {
		for _, soll := range []string{"wird am " + germanDate(r.Einzug.Am) + " per SEPA-Lastschrift", "IBAN endet auf 2051", "M-7", "DE98ZZZ09999999999", "Bitte überweisen Sie nichts"} {
			if !strings.Contains(txt, soll) {
				t.Errorf("%s: %q fehlt", was, soll)
			}
		}
		if strings.Contains(txt, "zu überweisen") || strings.Contains(txt, "(*)") || strings.Contains(txt, "DE02120300000000202051") {
			t.Errorf("%s bittet noch um Überweisung oder nennt die ganze IBAN", was)
		}
	}
	// alle anderen überweisen wie bisher
	for _, x := range a.st.d.Rechnungen {
		if x.PaechterID != mit && x.Einzug != nil {
			t.Errorf("Einzug ohne Mandat: %s", x.Nummer)
		}
	}
	// E-Mail
	heute := time.Now()
	if _, mail := rechnungsMail(r, a.st.rechnungsEinzugLocked(r, heute)); !strings.Contains(mail, "Bitte überweisen Sie nichts.") || strings.Contains(mail, "DE89") {
		t.Errorf("E-Mail: %s", mail)
	}
	geaendert := func() bool {
		v, _ := a.st.viewLocked(jahr)
		issued, _ := a.st.archiveViewLocked(v)
		return issued[mit].Geaendert
	}
	if geaendert() {
		t.Error("frisch ausgestellte Rechnung gilt als geändert")
	}
	// Ratenplan geht vor
	r.Ratenplan = []Rate{{tagIn(5), r.Result.Gesamt}}
	if a.st.rechnungsEinzugLocked(r, heute) != nil {
		t.Error("Einzug trotz Ratenplan")
	}
	r.Ratenplan = nil
	// überfällig: einziehen statt mahnen
	r.Settings.Zahlungsziel = tagIn(-3)
	auf := fmt.Sprint(a.st.aufgabenLocked(heute))
	if !strings.Contains(auf, "1 Rechnung per Lastschrift einziehen") {
		t.Errorf("Cockpit: %s", auf)
	}
	if e := a.st.rechnungsEinzugLocked(r, heute); e == nil || e.Am != "" || !strings.HasPrefix(e.satz(), "in den nächsten Wochen") {
		t.Errorf("vergangener Tag genannt: %+v", e)
	}
	// Lastschrift zurückgegangen: ab jetzt überweisen, die Rechnung selbst bleibt richtig
	a.st.d.Lastschriften = []LastschriftLauf{{ID: "l1", Posten: []LastschriftPosten{{RechnungID: r.ID, Zurueck: tagIn(0)}}}}
	if a.st.rechnungsEinzugLocked(r, heute) != nil {
		t.Error("Einzug nach Rücklastschrift")
	}
	if _, mail := rechnungsMail(r, nil); !strings.Contains(mail, "Einzug per Lastschrift entfällt") || !strings.Contains(mail, "IBAN") {
		t.Errorf("E-Mail nach Rücklastschrift: %s", mail)
	}
	// Mandat widerrufen: Rechnung muss neu ausgestellt werden
	r.Settings.Zahlungsziel = a.st.d.Settings.Zahlungsziel
	a.st.d.Mandate[0].Widerrufen = tagIn(0)
	if !geaendert() {
		t.Error("Rechnung kündigt einen Einzug an, den es nicht mehr gibt")
	}
}

// Die längsten erlaubten Texte passen auch in die neuen Sätze.
func TestEinzugUndRatenmahnungLangeTexte(t *testing.T) {
	if !pdftotextDa() {
		t.Skip("pdftotext fehlt")
	}
	s, p, ab := rechnungFixture()
	s.VereinName, p.Name, p.Strasse, p.PLZOrt = langerText(120), langerText(100), langerText(100), langerText(100)
	e := &Einzug{Referenz: strings.Repeat("W", 35), GlaeubigerID: "DE98ZZZ09999999999", Konto: "2051", Am: "2027-02-15"}
	r := testRechnung("r1", statusGueltig, 300)
	r.Settings, r.Paechter = s, p
	r.Ratenplan = []Rate{{tagIn(-60), 100}, {tagIn(-30), 100}, {tagIn(30), 100}}
	b := 10.0
	r.BezahltAm, r.BezahltBetrag = tagIn(-50), &b
	r.Gutschriften = []Gutschrift{{Nummer: "G-1", Betrag: 5, Datum: tagIn(-1), Grund: langerText(300)}}
	for was, bau := range map[string]func() ([]byte, error){
		"Rechnung":   func() ([]byte, error) { return buildInvoice(s, p, ab, calculate(s, p, ab), e) },
		"Mahnung":    func() ([]byte, error) { return buildMahnung(s, p, r, 3, tagIn(14)) },
		"Gutschrift": func() ([]byte, error) { return buildGutschrift(s, p, r, 0, e) },
	} {
		pdf, err := bau()
		if err != nil {
			t.Errorf("%s: %v", was, err)
			continue
		}
		if f, err := pdfWortFehler(pdf); err != nil || len(f) > 0 {
			t.Errorf("%s: %v %v", was, f, err)
		}
	}
}
